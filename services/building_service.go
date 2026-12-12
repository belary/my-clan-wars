package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"my-clan-wars/models"
	"strings"
	"time"
)

type Effects struct {
	Rates     map[string]int64 `json:"rates"`
	Warehouse *int64           `json:"warehouse_capacity,omitempty"`
	Granary   *int64           `json:"granary_capacity,omitempty"`
	Crystal   *int64           `json:"crystal_capacity,omitempty"`
}

func decode(raw []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing JSON")
	}
	return nil
}
func costConfig(raw []byte) (models.Values, error) {
	var cost models.Values
	var keys map[string]json.RawMessage
	if err := decode(raw, &cost); err != nil {
		return cost, err
	}
	if err := json.Unmarshal(raw, &keys); err != nil {
		return cost, err
	}
	if len(keys) != 5 {
		return cost, fmt.Errorf("cost must contain all five resources")
	}
	for _, v := range cost.Array() {
		if v < 0 {
			return cost, fmt.Errorf("negative cost")
		}
	}
	return cost, nil
}
func applyEffects(r models.Resources, raw []byte) (models.Resources, error) {
	var e Effects
	if err := decode(raw, &e); err != nil {
		return r, err
	}
	rates := r.Rate.Array()
	for key, value := range e.Rates {
		if value < 0 {
			return r, fmt.Errorf("negative rate")
		}
		i := -1
		for n, k := range []string{"wood", "stone", "iron", "food", "crystal"} {
			if key == k {
				i = n
			}
		}
		if i < 0 {
			return r, fmt.Errorf("unknown rate %s", key)
		}
		rates[i] = value
	}
	for _, pair := range []struct {
		next *int64
		old  *int64
	}{{e.Warehouse, &r.Warehouse}, {e.Granary, &r.Granary}, {e.Crystal, &r.CrystalCap}} {
		if pair.next != nil {
			if *pair.next < *pair.old {
				return r, fmt.Errorf("capacity must not decrease")
			}
			*pair.old = *pair.next
		}
	}
	r.Rate = models.ValuesFrom(rates)
	return r, nil
}

type buildPlan struct {
	buildingID int64
	level      int
	cost       []byte
	start      time.Time
	seconds    int64
	pay        func(int64) error
}

func prepareLegacy(ctx context.Context, tx *sql.Tx, w world, now time.Time, worldID, cityID, buildingID, faction int64) (buildPlan, error) {
	var level, max int
	var buildingType int64
	var cfgFaction sql.NullInt64
	var requirements []byte
	err := tx.QueryRowContext(ctx, `SELECT cb.level,b.max_level,b.id,b.faction_id,b.requirements FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id WHERE cb.id=? AND cb.city_id=? AND b.ruleset_id=?`, buildingID, cityID, w.Ruleset).Scan(&level, &max, &buildingType, &cfgFaction, &requirements)
	if errors.Is(err, sql.ErrNoRows) {
		return buildPlan{}, ErrInvalid
	}
	if err != nil {
		return buildPlan{}, err
	}
	if level >= max || (cfgFaction.Valid && cfgFaction.Int64 != faction) {
		return buildPlan{}, ErrInvalid
	}
	var pending int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM game_order WHERE building_id=? AND status=0", buildingID).Scan(&pending); err != nil {
		return buildPlan{}, err
	}
	if pending > 0 {
		return buildPlan{}, ErrPending
	}
	var req map[string]int
	if err = decode(requirements, &req); err != nil {
		return buildPlan{}, err
	}
	for code, needed := range req {
		if needed < 1 {
			return buildPlan{}, fmt.Errorf("invalid prerequisite")
		}
		var actual int
		err = tx.QueryRowContext(ctx, `SELECT cb.level FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id WHERE cb.city_id=? AND b.code=? AND b.ruleset_id=?`, cityID, code, w.Ruleset).Scan(&actual)
		if errors.Is(err, sql.ErrNoRows) {
			return buildPlan{}, ErrInvalid
		}
		if err != nil {
			return buildPlan{}, err
		}
		if actual < needed {
			return buildPlan{}, ErrInvalid
		}
	}
	var costRaw, effects []byte
	var seconds int64
	if err = tx.QueryRowContext(ctx, "SELECT cost,duration_seconds,effects FROM cfg_building_level WHERE building_type_id=? AND level=?", buildingType, level+1).Scan(&costRaw, &seconds, &effects); err != nil {
		return buildPlan{}, err
	}
	cost, err := costConfig(costRaw)
	if err != nil {
		return buildPlan{}, err
	}
	if seconds <= 0 {
		return buildPlan{}, ErrInvalid
	}
	r, err := models.LoadResources(ctx, tx, cityID)
	if err != nil {
		return buildPlan{}, err
	}
	settled, err := r.At(now)
	if err != nil {
		return buildPlan{}, err
	}
	if _, err = applyEffects(settled, effects); err != nil {
		return buildPlan{}, err
	}
	balances, costs := settled.Balance.Array(), cost.Array()
	for i := range balances {
		if balances[i] < costs[i] {
			return buildPlan{}, ErrFunds
		}
		balances[i] -= costs[i]
	}
	var tail sql.NullTime
	if err = tx.QueryRowContext(ctx, "SELECT MAX(finish_at) FROM game_order WHERE city_id=? AND queue_type=1 AND status=0", cityID).Scan(&tail); err != nil {
		return buildPlan{}, err
	}
	start := now
	if tail.Valid && tail.Time.After(start) {
		start = tail.Time
	}

	return buildPlan{buildingID, level, costRaw, start, seconds, func(commandID int64) error {
		if err = models.Ledger(ctx, tx, worldID, cityID, 1, commandID, 1, 1, r.Balance, settled.Balance, now); err != nil {
			return err
		}
		after := settled
		after.Balance = models.ValuesFrom(balances)
		if err = models.Ledger(ctx, tx, worldID, cityID, 1, commandID, 2, 2, settled.Balance, after.Balance, now); err != nil {
			return err
		}
		if err = models.SaveResources(ctx, tx, cityID, after); err != nil {
			return err
		}
		return nil
	}}, nil
}

func (s *GameService) Upgrade(ctx context.Context, worldID, playerID, cityID, buildingID int64, requestID string) (models.Order, error) {
	raw, _ := json.Marshal(struct {
		Type                  string
		World, City, Building int64
	}{"upgrade", worldID, cityID, buildingID})

	return s.submitBuild(ctx, worldID, playerID, cityID, buildingID, requestID, raw, nil)
}

func (s *GameService) Build(ctx context.Context, worldID, playerID, cityID int64, site SiteCommand, requestID string) (models.Order, error) {
	raw, err := json.Marshal(struct {
		Type        string
		World, City int64
		Site        SiteCommand
	}{"build", worldID, cityID, site})
	if err != nil {
		return models.Order{}, err
	}
	return s.submitBuild(ctx, worldID, playerID, cityID, 0, requestID, raw, &site)
}

func (s *GameService) submitBuild(ctx context.Context, worldID, playerID, cityID, legacyID int64, requestID string, raw []byte, site *SiteCommand) (models.Order, error) {
	var out models.Order
	if len(requestID) < 1 || len(requestID) > 64 || strings.TrimSpace(requestID) != requestID {
		return out, ErrInvalid
	}
	for _, b := range []byte(requestID) {
		if b < 33 || b > 126 {
			return out, ErrInvalid
		}
	}
	digest := sha256.Sum256(raw)
	hash := hex.EncodeToString(digest[:])
	replay := func(tx *sql.Tx) (bool, error) {
		wp, _, err := authorize(ctx, tx, worldID, playerID, cityID)
		if err != nil {
			return false, err
		}
		var old string
		var result []byte
		err = tx.QueryRowContext(ctx, "SELECT payload_hash,result FROM command_request WHERE world_id=? AND world_player_id=? AND request_id=?", worldID, wp, requestID).Scan(&old, &result)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if old != hash {
			return false, ErrConflict
		}
		return true, json.Unmarshal(result, &out)
	}
	var scope int64
	if site != nil {
		if cityID <= 0 {
			return out, ErrInvalid
		}
		scope = cityID
	}
	err := s.mutate(ctx, worldID, scope, replay, func(tx *sql.Tx, w world, now time.Time) error {
		wp, faction, err := authorize(ctx, tx, worldID, playerID, cityID)
		if err != nil {
			return err
		}

		var plan buildPlan
		switch {
		case w.Code == MistRuleset && site != nil:
			plan, err = prepareMist(ctx, tx, w, now, worldID, cityID, faction, *site)
		case w.Code == "dev-economy-v1" && site == nil:
			plan, err = prepareLegacy(ctx, tx, w, now, worldID, cityID, legacyID, faction)
		default:
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		buildingID, level, costRaw, start, seconds := plan.buildingID, plan.level, plan.cost, plan.start, plan.seconds
		finish := start.Add(time.Duration(seconds) * time.Second)
		if finish.Year() > 9999 {
			return ErrInvalid
		}
		cmd, err := tx.ExecContext(ctx, `INSERT INTO command_request(world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result) VALUES(?,?,?,1,?,?,'{}')`, worldID, wp, requestID, hash, now)
		if err != nil {
			return err
		}
		commandID, err := cmd.LastInsertId()
		if err != nil {
			return err
		}
		kind := 1
		if level > 0 {
			kind = 2
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO game_order(world_id,city_id,queue_type,order_type,building_id,expected_level,target_level,cost_snapshot,start_at,finish_at) VALUES(?,?,1,?,?,?,?,?,?,?)`, worldID, cityID, kind, buildingID, level, level+1, costRaw, start, finish)
		if err != nil {
			return err
		}
		orderID, err := result.LastInsertId()
		if err != nil {
			return err
		}
		if scope != 0 {
			_, err = tx.ExecContext(ctx, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority,publish_after) VALUES(?,?,1,1,?,?,10,UTC_TIMESTAMP(3))`, worldID, scope, orderID, finish)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO world_event(world_id,event_type,subject_type,subject_id,due_at,priority) VALUES(?,1,1,?,?,10)`, worldID, orderID, finish)
		}
		if err != nil {
			return err
		}
		if err = plan.pay(commandID); err != nil {
			return err
		}
		out = models.Order{ID: orderID, BuildingID: buildingID, TargetLevel: level + 1, StartAt: start, FinishAt: finish}
		payload, err := json.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE command_request SET result=? WHERE id=?", payload, commandID)
		return err
	})
	return out, err
}
