package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"my-clan-wars/internal/citycache"
	"my-clan-wars/models"
)

const (
	settlementArrivalEvent = 7
	settlementReturnEvent  = 8
	settlementSubject      = 4
)

type settlementHead struct{ ID int64 }

func (*settlementHead) Error() string { return "founding requires the exclusive world lock" }

func lockSettlementScope(ctx context.Context, tx *sql.Tx, worldID, city int64) (world, error) {
	w, err := lockWorld(ctx, tx, worldID, false)
	if err != nil {
		return w, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT "+citycache.Columns+" FROM game_world w WHERE w.id=?", worldID).Scan(w.Guard.Dest()...); err != nil {
		return w, err
	}
	w.State, err = lockMistCity(ctx, tx, w, worldID, city)
	w.Through = sql.NullTime{Time: w.State.Economy.SettledAt, Valid: true}
	return w, err
}

func queueSettlementEvent(ctx context.Context, tx *sql.Tx, world, city, id int64, kind, priority int, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority,publish_after)
 VALUES(?,?,?,?,?,?,?,UTC_TIMESTAMP(3))`, world, city, kind, settlementSubject, id, at, priority)
	return err
}

func completeSettlement(ctx context.Context, tx *sql.Tx, worldID int64, w world, e event, now time.Time) (int64, error) {
	if w.Code != MistRuleset || e.City <= 0 || e.SubjectType != settlementSubject || e.Peer != 0 || e.Due.After(now) {
		return 0, fmt.Errorf("invalid settlement event")
	}
	var trip SettlementExpedition
	var tile int64
	var validTile bool
	var raw []byte
	var departure time.Time
	err := tx.QueryRowContext(ctx, `SELECT s.tile_id,t.x,t.y,t.can_found_city AND t.resource_bonus->>'$.kind'='meadow',
 s.departed_at,s.arrival_at,s.return_at,s.status,s.cargo
 FROM mist_settlement s JOIN map_tile t ON t.id=s.tile_id AND t.world_id=s.world_id
 JOIN city c ON c.id=s.city_id AND c.world_id=s.world_id AND c.world_player_id=s.world_player_id AND c.is_capital
 WHERE s.id=? AND s.world_id=? AND s.city_id=? AND s.world_player_id=?`, e.Subject, worldID, e.City, w.State.Member).
		Scan(&tile, &trip.X, &trip.Y, &validTile, &departure, &trip.Arrival, &trip.Return, &trip.Status, &raw)
	if err != nil {
		return 0, err
	}
	var cargo models.Goods
	if err = json.Unmarshal(raw, &cargo); err != nil {
		return 0, err
	}
	if cargo != settlementSupplies() || !trip.Return.Equal(trip.Arrival.Add(trip.Arrival.Sub(departure))) {
		return 0, fmt.Errorf("invalid settlement terms")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", now, e.ID); err != nil {
		return 0, err
	}
	var newCity int64
	switch e.Type {
	case settlementArrivalEvent:
		if trip.Status != 0 || e.Priority != 40 || !e.Due.Equal(trip.Arrival) {
			return 0, fmt.Errorf("invalid settlement arrival")
		}
		newCity, err = arriveSettlement(ctx, tx, worldID, w, e, tile, validTile, trip, cargo)
		if err == nil {
			err = w.State.Save(ctx, tx, e.City, false)
		}
	case settlementReturnEvent:
		if trip.Status != 1 || e.Priority != 30 || !e.Due.Equal(trip.Return) {
			return 0, fmt.Errorf("invalid settlement return")
		}
		err = creditSettlementReturn(ctx, tx, worldID, w, e, cargo)
	default:
		return 0, fmt.Errorf("unknown settlement event")
	}
	if err != nil {
		return 0, err
	}
	return newCity, nil
}

func arriveSettlement(ctx context.Context, tx *sql.Tx, worldID int64, w world, e event, tile int64, validTile bool, trip SettlementExpedition, cargo models.Goods) (int64, error) {
	season, slot, err := nextStrategicSlot(ctx, tx, worldID)
	if err != nil {
		return 0, err
	}
	var earlier bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mist_settlement s JOIN world_event ev
 ON ev.subject_id=s.id AND ev.world_id=s.world_id AND ev.city_id=s.city_id AND ev.subject_type=4 AND ev.event_type=7
 WHERE s.world_id=? AND (? OR s.tile_id=?) AND s.status=0 AND ev.status IN (0,2)
 AND (ev.due_at,ev.priority,ev.id)<(?,?,?))`, worldID, season, tile, e.Due, e.Priority, e.ID).Scan(&earlier)
	if err != nil {
		return 0, err
	}
	if earlier {
		return 0, ErrBacklog
	}
	var blocked bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM city WHERE tile_id=? OR
 (world_id=? AND world_player_id=? AND NOT is_capital)) OR NOT EXISTS(
 SELECT 1 FROM city c JOIN world_player wp ON wp.id=c.world_player_id AND wp.world_id=c.world_id
 JOIN player p ON p.id=wp.player_id WHERE c.id=? AND c.status=1 AND wp.status=1 AND p.status=1
 AND wp.ruleset_id=?)`, tile, worldID, w.State.Member, e.City, w.Ruleset).Scan(&blocked)
	if err != nil {
		return 0, err
	}
	cutoff := requireSeasonArrival(ctx, tx, worldID, e.Due)
	if cutoff != nil && !errors.Is(cutoff, ErrSeasonClosed) {
		return 0, cutoff
	}
	if blocked || !validTile || season && slot == 0 || cutoff != nil {
		if _, err = tx.ExecContext(ctx, "UPDATE mist_settlement SET status=1 WHERE id=?", e.Subject); err != nil {
			return 0, err
		}
		return 0, queueSettlementEvent(ctx, tx, worldID, e.City, e.Subject, settlementReturnEvent, 30, trip.Return)
	}
	row, err := tx.ExecContext(ctx, "INSERT INTO city(world_id,world_player_id,tile_id,name,is_capital) VALUES(?,?,?,?,0)",
		worldID, w.State.Member, tile, fmt.Sprintf("分城（%d，%d）", trip.X, trip.Y))
	if err != nil {
		return 0, err
	}
	newCity, err := row.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err = initMistCityWithGoods(ctx, tx, worldID, w.Ruleset, newCity, cargo, e.Due); err != nil {
		return 0, err
	}
	if season {
		beneficiary, err := strategicBeneficiary(ctx, tx, worldID, w.State.Member)
		if err != nil {
			return 0, err
		}
		if err := siegeWriteOne(ctx, tx, `UPDATE mist_strategic_city SET city_id=?,settled_at=?,beneficiary_alliance_id=?
 WHERE world_id=? AND slot=? AND city_id IS NULL`, newCity, e.Due, beneficiary, worldID, slot); err != nil {
			return 0, err
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE mist_settlement SET status=2,new_city_id=? WHERE id=?", newCity, e.Subject)
	return newCity, err
}

func creditSettlementReturn(ctx context.Context, tx *sql.Tx, worldID int64, w world, e event, cargo models.Goods) error {
	stock := w.State.Economy
	settled, err := stock.At(e.Due)
	if err != nil {
		return err
	}
	credited, err := returnMistLoot(stock, e.Due, cargo)
	if err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, worldID, e.City, 2, e.ID, 1, 1, stock.Balance, settled.Balance, e.Due); err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, worldID, e.City, 2, e.ID, 2, 4, settled.Balance, credited.Stock.Balance, e.Due); err != nil {
		return err
	}
	w.State.Economy = credited.Stock
	if err = w.State.Save(ctx, tx, e.City, false); err != nil {
		return err
	}
	raw, err := json.Marshal(SettlementReturn{Received: credited.Received, Overflow: credited.Overflow})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE mist_settlement SET status=3,return_result=? WHERE id=?", raw, e.Subject)
	return err
}
