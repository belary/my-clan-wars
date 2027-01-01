package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

type MarchCommand struct {
	MarchSelection
	Target           int64
	Request, Version string
}

type MarchReceipt struct {
	City      int64        `json:"city_id,string"`
	MarchID   int64        `json:"march_id,string"`
	Code      string       `json:"troop_code"`
	Departure time.Time    `json:"departure_at"`
	Revision  int64        `json:"read_rev,string"`
	Preview   MarchPreview `json:"terms"`
}

// Camps always use the single-city arrival route. Their attack mode is
// carried in the terms snapshot, even when the DB type stays 5.
func (q MarchPreview) marchType() int {
	switch {
	case q.Scout:
		return scoutMarchType
	case q.Mode == modeGather:
		return gatherMarchType
	case q.TargetType == "camp":
		return campMarchType
	case q.Mode == modeRaid:
		return raidMarchType
	default:
		return 1
	}
}

func (t MarchTarget) receipt(ctx context.Context, tx *sql.Tx, key buildKey, out *MarchReceipt) (bool, error) {
	// Read authority, intake and the original receipt in one consistent
	// statement. Closed new requests need neither city lock. An open result
	// is only a hint: marchAttempt still rechecks under the shared world lock.
	var member int64
	var enabled bool
	var request sql.NullInt64
	var kind sql.NullInt64
	var hash sql.NullString
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT wp.id,w.march_enabled,q.id,q.command_type,q.payload_hash,q.result
 FROM city c `+cityRelations+`
 LEFT JOIN command_request q ON q.world_id=w.id AND q.world_player_id=wp.id AND q.request_id=?`+cityOwnerFilter,
		key.id, t.City, t.World, t.Player).Scan(&member, &enabled, &request, &kind, &hash, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrForbidden
	}
	if err != nil {
		return false, err
	}
	if !request.Valid {
		// A result lookup has no payload hash and must still return "not found".
		if key.hash != "" && !enabled {
			return false, ErrMarchDisabled
		}
		return false, nil
	}
	if kind.Int64 != 4 || key.hash != "" && key.hash != hash.String {
		return false, ErrConflict
	}
	var saved MarchReceipt
	if err = decode(raw, &saved); err != nil {
		return false, err
	}
	if saved.City != t.City {
		return false, ErrConflict
	}
	var matches bool
	var targetCity any = saved.Preview.Target
	if saved.Preview.TargetType == "camp" || saved.Preview.TargetType == "resource" {
		targetCity = nil
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM army_march m
  JOIN map_tile tile ON tile.id=m.target_tile_id AND tile.world_id=m.world_id AND tile.x=? AND tile.y=?
 WHERE m.id=? AND m.command_request_id=? AND m.world_id=? AND m.world_player_id=? AND m.source_city_id=?
 AND m.target_city_id <=> ? AND m.march_type=? AND m.departure_at=? AND m.arrival_at=?
 AND COALESCE(m.terms_snapshot->>'$.mode','')=?
 AND COALESCE(m.terms_snapshot->>'$.gather.code','')=?
 AND IF(m.terms_snapshot->>'$.formula'='mist-battle-v3',
 IF(JSON_LENGTH(m.terms_snapshot->'$.troops')=1,m.terms_snapshot->>'$.troops[0].troop_code',''),
 COALESCE(m.terms_snapshot->>'$.troop_code',''))=? AND COALESCE(m.terms_snapshot->>'$.camp.code','')=?)`,
		saved.Preview.X, saved.Preview.Y, saved.MarchID, request.Int64, t.World, member, t.City, targetCity, saved.Preview.marchType(), saved.Departure,
		saved.Preview.Arrival, storedMarchMode(saved.Preview.Mode), saved.Preview.ResourceCode, saved.Code, saved.Preview.CampCode).Scan(&matches)
	if err != nil {
		return false, err
	}
	if !matches || saved.Revision < 2 || saved.Preview.Seconds <= 0 || !saved.Departure.Before(saved.Preview.Arrival) {
		return false, fmt.Errorf("invalid stored march receipt")
	}
	if saved.Preview.Formula == mistBattleWeightedVersion {
		var terms marchSnapshot
		if err := tx.QueryRowContext(ctx, "SELECT terms_snapshot FROM army_march WHERE id=?", saved.MarchID).Scan(&raw); err != nil {
			return false, err
		}
		if err := decode(raw, &terms); err != nil {
			return false, err
		}
		if err := verifyWeightedReceipt(ctx, tx, saved, terms); err != nil {
			return false, err
		}
	} else {
		var quantity int64
		if err := tx.QueryRowContext(ctx, "SELECT initial_quantity FROM march_troop WHERE march_id=?", saved.MarchID).Scan(&quantity); err != nil {
			return false, err
		}
		if quantity != saved.Preview.Quantity || len(saved.Preview.Troops) != 0 {
			return false, fmt.Errorf("invalid stored march quantity")
		}
	}

	*out = saved
	return true, nil
}

func (s *GameService) MarchResult(ctx context.Context, t MarchTarget, request string) (MarchReceipt, error) {
	var out MarchReceipt
	if t.World <= 0 || t.City <= 0 || t.Player <= 0 || !validRequestID(request) {
		return out, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	found, err := t.receipt(ctx, tx, buildKey{id: request}, &out)
	if err == nil && !found {
		err = ErrMarchReceipt
	}
	return out, err
}

func (s *GameService) March(ctx context.Context, t MarchTarget, cmd MarchCommand) (MarchReceipt, error) {
	if t.World <= 0 || t.City <= 0 || t.Player <= 0 || (cmd.singleCity() && cmd.Target != 0 || !cmd.singleCity() && (cmd.Target <= 0 || cmd.Target == t.City)) ||
		!cmd.MarchSelection.normalize() || !validRequestID(cmd.Request) || !validRequestID(cmd.Version) {
		return MarchReceipt{}, ErrInvalid
	}
	key, err := commandKey(cmd.Request, struct {
		Type    string
		Target  MarchTarget
		Command MarchCommand
	}{"march", t, cmd})
	if err != nil {
		return MarchReceipt{}, err
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	for n := 0; n <= s.MaxCatchup; n++ {
		out, due, err := s.marchAttempt(ctx, t, cmd, key)
		if errors.Is(err, errCommandRace) {
			err = s.readWinner(ctx, func(tx *sql.Tx) (bool, error) { return t.receipt(ctx, tx, key, &out) })
			return out, err
		}
		if err != nil || due.ID == 0 {
			return out, err
		}
		if due.Global {
			return MarchReceipt{}, ErrBlocked
		}
		if n == s.MaxCatchup {
			break
		}
		if _, err = s.processHead(ctx, t.World, due.City, 0, "march"); err != nil {
			return MarchReceipt{}, err
		}
	}
	return MarchReceipt{}, ErrBacklog
}

func (s *GameService) marchAttempt(ctx context.Context, t MarchTarget, cmd MarchCommand, key buildKey) (MarchReceipt, event, error) {
	var out MarchReceipt
	turn, err := s.enterCities(ctx, t.World, t.City, cmd.Target)
	if err != nil {
		return out, event{}, err
	}
	defer turn.finish(false)
	defer s.releaseActorTickets(ctx, turn)
	ctx = s.fencedContext(ctx, turn)
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return out, event{}, err
	}
	defer tx.Rollback()
	if found, err := t.receipt(ctx, tx, key, &out); found || err != nil {
		return out, event{}, err
	}
	var w world
	var source, target citystate.State
	if cmd.singleCity() {
		w, err = lockScope(ctx, tx, t.World, t.City)
		source = w.State
	} else {
		w, source, target, err = lockMistPair(ctx, tx, t.World, t.City, cmd.Target)
	}
	if err != nil {
		return out, event{}, err
	}
	// A concurrent request can have committed while we waited for the locks.
	if found, err := t.receipt(ctx, tx, key, &out); found || err != nil {
		return out, event{}, err
	}
	if source.Player != t.Player || target.Player == t.Player {
		return out, event{}, ErrForbidden
	}
	if _, err = loadMarchWorld(ctx, tx, t); err != nil {
		return out, event{}, err
	}
	cities := []int64{t.City}
	if !cmd.singleCity() {
		dest, _, err := loadMarchCity(ctx, tx, t.World, 0, cmd.X, cmd.Y)
		if err != nil || dest.ID != cmd.Target || !dest.Active || dest.Rule != w.Ruleset {
			if err != nil && !errors.Is(err, ErrMarchTarget) {
				return out, event{}, err
			}
			return out, event{}, ErrQuoteChanged
		}
		cities = append(cities, cmd.Target)
	}
	ref, err := s.businessTime(ctx, tx)
	if err != nil {
		return out, event{}, err
	}
	at := ref.Truncate(time.Second)
	w.Through = sql.NullTime{Time: source.Economy.SettledAt, Valid: true}
	if err = w.commandAt(at); err != nil {
		return out, event{}, err
	}
	if !cmd.singleCity() && at.Before(target.Economy.SettledAt) {
		return out, event{}, ErrTime
	}
	var due event
	for _, city := range cities {
		h, e := head(ctx, tx, t.World, city, w.Code)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return out, event{}, e
		}
		if e == nil && !h.Due.After(at) && (due.ID == 0 || earlierEvent(h, due)) {
			due = h
		}
	}
	if due.ID != 0 {
		return out, due, nil
	}
	p, err := makeMarchPlan(ctx, tx, t, w, source, cmd.MarchSelection, at)
	if err != nil {
		return out, event{}, err
	}
	if p.preview.Version != cmd.Version || p.preview.Target != cmd.Target {
		return out, event{}, ErrQuoteChanged
	}
	if cmd.Plan != 0 {
		planned, err := operationWaveForMarch(ctx, tx, t.World, source.Member, cmd.Target, p.snapshot.TargetOccupation, cmd.MarchSelection, at, true)
		if err != nil {
			return out, event{}, err
		}
		p.preview.PlannedArrival = &planned
	}
	out, err = persistMistMarch(ctx, tx, t, key, source, target, p, at)
	if err != nil {
		return MarchReceipt{}, event{}, err
	}
	if cmd.Plan != 0 {
		err = siegeWriteOne(ctx, tx, `UPDATE mist_operation_wave SET march_id=? WHERE plan_id=? AND world_player_id=? AND march_id IS NULL`, out.MarchID, cmd.Plan, source.Member)
		if err != nil {
			return MarchReceipt{}, event{}, err
		}
	}
	if err = s.commitCities(ctx, tx, ref, w, t.World, cities...); err != nil {
		if !errors.Is(err, ErrClock) {
			err = errors.Join(ErrMarchUnknown, err)
		}
		return MarchReceipt{}, event{}, err
	}
	s.count("march_committed")
	return out, event{}, nil
}

func persistMistMarch(ctx context.Context, tx *sql.Tx, t MarchTarget, key buildKey,
	source, target citystate.State, p marchPlan, at time.Time,
) (MarchReceipt, error) {
	var out MarchReceipt
	command, err := tx.ExecContext(ctx, `INSERT INTO command_request
 (world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result) VALUES(?,?,?,4,?,?,'{}')`,
		t.World, source.Member, key.id, key.hash, at)
	if err != nil {
		return out, commandInsertError(err)
	}
	request, err := command.LastInsertId()
	if err != nil {
		return out, err
	}
	snapshot, err := json.Marshal(p.snapshot)
	if err != nil {
		return out, err
	}
	q := p.preview
	var targetCity any = q.Target
	arrivalType := 3
	arrivalCity, arrivalPeer := q.Target, t.City
	if q.TargetType == "camp" || q.TargetType == "resource" {
		targetCity = nil
		arrivalType = campArrivalEvent
		arrivalCity, arrivalPeer = t.City, 0
	}
	row, err := tx.ExecContext(ctx, `INSERT INTO army_march
 (world_id,world_player_id,source_city_id,target_city_id,target_tile_id,march_type,march_slot,departure_at,arrival_at,command_request_id,terms_snapshot)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, t.World, source.Member, t.City, targetCity, p.tile, q.marchType(), p.slot, at, q.Arrival, request, snapshot)
	if err != nil {
		return out, err
	}
	marchID, err := row.LastInsertId()
	if err != nil {
		return out, err
	}
	lines := q.Troops
	if len(lines) == 0 {
		lines = []marchTroopQuote{{p.snapshot.Troop, MarchTroopSelection{p.snapshot.Code, q.Quantity}, q.Remaining}}
	}
	source.Garrison = slices.Clone(source.Garrison)
	for _, line := range lines {
		if _, err = tx.ExecContext(ctx, `INSERT INTO march_troop(march_id,troop_type_id,initial_quantity,quantity)
 VALUES(?,?,?,?)`, marchID, line.Troop, line.Quantity, line.Quantity); err != nil {
			return out, err
		}
		var removed sql.Result
		if line.Remaining == 0 {
			removed, err = tx.ExecContext(ctx, "DELETE FROM city_troop WHERE city_id=? AND troop_type_id=? AND quantity=?", t.City, line.Troop, line.Quantity)
		} else {
			removed, err = tx.ExecContext(ctx, "UPDATE city_troop SET quantity=? WHERE city_id=? AND troop_type_id=? AND quantity=?", line.Remaining, t.City, line.Troop, line.Remaining+line.Quantity)
		}
		if err != nil {
			return out, err
		}
		if n, err := removed.RowsAffected(); err != nil || n != 1 {
			return out, errors.Join(fmt.Errorf("marching garrison changed"), err)
		}
		for i, g := range source.Garrison {
			if g.Troop == line.Troop {
				if line.Remaining == 0 {
					source.Garrison = slices.Delete(source.Garrison, i, i+1)
				} else {
					source.Garrison[i].Quantity = line.Remaining
				}
				break
			}
		}
	}

	if _, err = tx.ExecContext(ctx, `INSERT INTO world_event(world_id,city_id,peer_city_id,event_type,subject_type,subject_id,due_at,priority,publish_after)
 VALUES(?,?,?,?,2,?,?,40,UTC_TIMESTAMP(3))`, t.World, arrivalCity, arrivalPeer, arrivalType, marchID, q.Arrival); err != nil {
		return out, err
	}
	settled, err := source.Economy.At(at)
	if err != nil {
		return out, err
	}
	if err = models.MistLedger(ctx, tx, t.World, t.City, 1, request, 1, 1, source.Economy.Balance, settled.Balance, at); err != nil {
		return out, err
	}
	source.Economy = settled
	active := models.ActiveMarch{Scout: q.Scout, ID: marchID, Troop: p.snapshot.Troop, Code: p.snapshot.Code, Quantity: q.Quantity, Upkeep: p.snapshot.Upkeep, Due: q.Arrival}
	if len(p.snapshot.Troops) != 0 {
		for _, g := range p.snapshot.Troops {
			active.Troops = append(active.Troops, models.GarrisonTroop{Troop: g.Troop, Code: g.Code, Quantity: g.Quantity, Upkeep: g.Upkeep})
		}
	}
	source.March = models.Marches(append(source.March.All(), active))

	if err = source.Save(ctx, tx, t.City, false); err != nil {
		return out, err
	}
	if q.Target != 0 {
		if err = target.Save(ctx, tx, q.Target, false); err != nil {
			return out, err
		}
	}
	code := p.snapshot.Code
	if len(q.Troops) == 1 {
		code = q.Troops[0].Code
	}
	out = MarchReceipt{t.City, marchID, code, at, source.Revision + 1, q}
	raw, err := json.Marshal(out)
	if err != nil {
		return MarchReceipt{}, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE command_request SET result=? WHERE id=?", raw, request)
	return out, err
}
