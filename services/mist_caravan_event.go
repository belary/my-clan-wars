package services

import (
	"context"
	"database/sql"
	"encoding/json"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
	"time"
)

func completeCaravanArrival(ctx context.Context, tx *sql.Tx, world int64, e event, src, dst citystate.State, now time.Time) error {
	var raw []byte
	var arrival, returnAt time.Time
	var status int
	err := tx.QueryRowContext(ctx, `SELECT status,cargo,arrival_at,return_at FROM mist_caravan
 WHERE world_id=? AND id=? AND source_city_id=? AND target_city_id=? FOR UPDATE`, world, e.Subject, e.Peer, e.City).Scan(&status, &raw, &arrival, &returnAt)
	if err != nil {
		return err
	}
	if status != 0 || !arrival.Equal(e.Due) || !returnAt.After(arrival) || e.Priority != 40 {
		return ErrConflict
	}
	var goods models.Goods
	if err := json.Unmarshal(raw, &goods); err != nil {
		return err
	}
	stored, err := dst.Economy.At(e.Due)
	if err != nil {
		return err
	}
	result, err := returnMistLoot(dst.Economy, e.Due, goods)
	if err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, world, e.City, 2, e.ID, 1, 1, dst.Economy.Balance, stored.Balance, e.Due); err != nil {
		return err
	}
	if err = models.MistLedger(ctx, tx, world, e.City, 2, e.ID, 2, 8, stored.Balance, result.Stock.Balance, e.Due); err != nil {
		return err
	}
	received, err := json.Marshal(result.Received)
	if err != nil {
		return err
	}
	overflow, err := json.Marshal(result.Overflow)
	if err != nil {
		return err
	}
	if err := siegeWriteOne(ctx, tx, `UPDATE mist_caravan t JOIN city c ON c.id=t.target_city_id AND c.world_id=t.world_id
 SET t.status=1,t.receiver_member_id=c.world_player_id,t.receiver_occupation=c.occupation_report_id,t.received=?,t.overflow=?
 WHERE t.id=? AND t.world_id=? AND t.status=0`, received, overflow, e.Subject, world); err != nil {
		return err
	}
	if err := finishCaravanEvent(ctx, tx, e, now); err != nil {
		return err
	}
	if err := queueCaravanEvent(ctx, tx, world, e.Peer, 0, e.Subject, caravanReturnEvent, 30, returnAt); err != nil {
		return err
	}
	dst.Economy = result.Stock
	if err := dst.Save(ctx, tx, e.City, false); err != nil {
		return err
	}
	return src.Save(ctx, tx, e.Peer, false)
}

func completeCaravanReturn(ctx context.Context, tx *sql.Tx, worldID int64, w world, e event, now time.Time) error {
	if e.SubjectType != caravanSubject || e.Peer != 0 || e.Priority != 30 {
		return ErrConflict
	}
	if err := siegeWriteOne(ctx, tx, `UPDATE mist_caravan SET status=2 WHERE world_id=? AND id=?
 AND source_city_id=? AND return_at=? AND status=1`, worldID, e.Subject, e.City, e.Due); err != nil {
		return err
	}
	if err := finishCaravanEvent(ctx, tx, e, now); err != nil {
		return err
	}
	return w.State.Save(ctx, tx, e.City, false)
}

func finishCaravanEvent(ctx context.Context, tx *sql.Tx, e event, now time.Time) error {
	return siegeWriteOne(ctx, tx, `UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error=''
 WHERE id=? AND status=0`, now, e.ID)
}
