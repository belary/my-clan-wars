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

func (s *GameService) Upgrade(ctx context.Context, worldID, playerID, cityID, buildingID int64, requestID string) (models.Order, error) {
	var out models.Order
	if len(requestID) < 1 || len(requestID) > 64 || strings.TrimSpace(requestID) != requestID {
		return out, ErrInvalid
	}
	for _, b := range []byte(requestID) {
		if b < 33 || b > 126 {
			return out, ErrInvalid
		}
	}
	raw, _ := json.Marshal(struct {
		Type                  string
		World, City, Building int64
	}{"upgrade", worldID, cityID, buildingID})
	digest := sha256.Sum256(raw)
	hash := hex.EncodeToString(digest[:])
	replay := func(tx *sql.Tx) (bool, error) {
		wp, _, err := authorize(ctx, tx, worldID, playerID, cityID)
		if err != nil {
			return false, err
		}
		var old string
		var result []byte
		err = tx.QueryRowContext(ctx, "SELECT payload_hash,result FROM command_request WHERE world_player_id=? AND request_id=?", wp, requestID).Scan(&old, &result)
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
	err := s.mutate(ctx, worldID, replay, func(tx *sql.Tx, w world, now time.Time) error {
		wp, faction, err := authorize(ctx, tx, worldID, playerID, cityID)
		if err != nil {
			return err
		}
		var level, max int
		var buildingType int64
		var cfgFaction sql.NullInt64
		var requirements []byte
		err = tx.QueryRowContext(ctx, `SELECT cb.level,b.max_level,b.id,b.faction_id,b.requirements FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id WHERE cb.id=? AND cb.city_id=? AND b.ruleset_id=?`, buildingID, cityID, w.Ruleset).Scan(&level, &max, &buildingType, &cfgFaction, &requirements)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		if level >= max || (cfgFaction.Valid && cfgFaction.Int64 != faction) {
			return ErrInvalid
		}
		var pending int
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM game_order WHERE building_id=? AND status=0", buildingID).Scan(&pending); err != nil {
			return err
		}
		if pending > 0 {
			return ErrPending
		}
		var req map[string]int
		if err = decode(requirements, &req); err != nil {
			return err
		}
		for code, needed := range req {
			if needed < 1 {
				return fmt.Errorf("invalid prerequisite")
			}
			var actual int
			err = tx.QueryRowContext(ctx, `SELECT cb.level FROM city_building cb JOIN cfg_building b ON b.id=cb.building_type_id WHERE cb.city_id=? AND b.code=? AND b.ruleset_id=?`, cityID, code, w.Ruleset).Scan(&actual)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrInvalid
			}
			if err != nil {
				return err
			}
			if actual < needed {
				return ErrInvalid
			}
		}
		var costRaw, effects []byte
		var seconds int64
		if err = tx.QueryRowContext(ctx, "SELECT cost,duration_seconds,effects FROM cfg_building_level WHERE building_type_id=? AND level=?", buildingType, level+1).Scan(&costRaw, &seconds, &effects); err != nil {
			return err
		}
		cost, err := costConfig(costRaw)
		if err != nil {
			return err
		}
		if seconds <= 0 {
			return ErrInvalid
		}
		r, err := models.LoadResources(ctx, tx, cityID)
		if err != nil {
			return err
		}
		settled, err := r.At(now)
		if err != nil {
			return err
		}
		if _, err = applyEffects(settled, effects); err != nil {
			return err
		}
		balances, costs := settled.Balance.Array(), cost.Array()
		for i := range balances {
			if balances[i] < costs[i] {
				return ErrFunds
			}
			balances[i] -= costs[i]
		}
		var tail sql.NullTime
		if err = tx.QueryRowContext(ctx, "SELECT MAX(finish_at) FROM game_order WHERE city_id=? AND queue_type=1 AND status=0", cityID).Scan(&tail); err != nil {
			return err
		}
		start := now
		if tail.Valid && tail.Time.After(start) {
			start = tail.Time
		}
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
		if _, err = tx.ExecContext(ctx, `INSERT INTO world_event(world_id,event_type,subject_type,subject_id,due_at,priority) VALUES(?,1,1,?,?,10)`, worldID, orderID, finish); err != nil {
			return err
		}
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
