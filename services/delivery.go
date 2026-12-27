package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Wake is a hint. The database supplies the due time, type and all effects.
type Wake struct {
	World int64 `json:"world_id,string"`
	City  int64 `json:"city_id,string"`
	Event int64 `json:"event_id,string"`
}

func (w Wake) Key() string { return fmt.Sprintf("%d:%d", w.World, w.City) }

func (s *GameService) HandleWake(ctx context.Context, w Wake) error {
	if w.World <= 0 || w.City <= 0 || w.Event <= 0 {
		return ErrInvalid
	}
	for n := 0; n < s.MaxCatchup; n++ {
		more, err := s.processHead(ctx, w.World, w.City, w.Event, "consumer")
		if err != nil || !more {
			return err
		}
	}
	return ErrBacklog
}

// AdvanceWakeQueue is bounded compensation after a valid wake has already
// been acknowledged. The message is no longer responsible for this work.
// Each event still runs its own locked, ordered transaction.
func (s *GameService) AdvanceWakeQueue(ctx context.Context, w Wake) error {
	if w.World <= 0 || w.City <= 0 {
		return ErrInvalid
	}
	visit := new(scanVisit)
	ctx = context.WithValue(ctx, scanVisitKey{}, visit)
	for range min(8, s.MaxCatchup) {
		if IntakeStopped(ctx) {
			return ctx.Err()
		}
		more, err := s.processHead(ctx, w.World, w.City, 0, "consumer")
		if errors.Is(err, ErrBlocked) || errors.Is(err, ErrActorBusy) {
			return nil
		}
		if err != nil || !more {
			return err
		}
	}
	return nil
}

type Publish func(context.Context, Wake, time.Time) error

// world_event doubles as a transactional outbox. SKIP LOCKED is safe only
// here: send order never determines the order of business effects.
func (s *GameService) PublishOne(ctx context.Context, send Publish) (bool, error) {
	if IntakeStopped(ctx) {
		return false, context.Canceled
	}
	if s.Ready != nil {
		if err := s.Ready(ctx); err != nil {
			return false, err
		}
	}
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var w Wake
	var due time.Time
	var attempt uint64
	err = tx.QueryRowContext(ctx, `SELECT world_id,city_id,id,due_at,publish_attempts FROM world_event
 WHERE status=0 AND publish_after<=UTC_TIMESTAMP(3) AND city_id>0
 ORDER BY publish_after,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&w.World, &w.City, &w.Event, &due, &attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return false, err
	}
	attempt++
	_, err = tx.ExecContext(ctx, `UPDATE world_event SET publish_attempts=?,publish_after=UTC_TIMESTAMP(3)+INTERVAL 30 SECOND WHERE id=?`, attempt, w.Event)
	if err != nil {
		return false, err
	}
	if err = s.commitAt(ctx, tx, now); err != nil {
		return false, err
	}

	s.count("publish_claim")
	if attempt > 1 {
		s.count("publish_retry")
	}
	// Never hold a database lock over a broker round trip. Reclaim an expired
	// lease even if the sender crashed just after a successful send.
	call, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	started := time.Now()
	sendErr := send(call, w, due)
	if s.Observer != nil {
		s.Observer.Duration("publish_send", time.Since(started))
	}
	if sendErr != nil {
		s.count("publish_failed")
		delay := 1 << min(attempt, 5)
		_, err = s.DB.ExecContext(ctx, `UPDATE world_event SET publish_after=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(3))
   WHERE id=? AND publish_attempts=? AND status=0`, delay, w.Event, attempt)
		return true, errors.Join(sendErr, err)
	}
	s.count("publish_confirmed")
	result, err := s.DB.ExecContext(ctx, `UPDATE world_event SET publish_after=NULL,published_at=UTC_TIMESTAMP(3) WHERE id=? AND publish_attempts=?`, w.Event, attempt)
	if err == nil {
		if rows, e := result.RowsAffected(); e == nil {
			if rows == 0 {
				s.count("publish_stale_receipt")
			} else {
				s.count("publish_receipt")
			}
		}
	} else {
		s.count("publish_receipt_failed")
	}
	return true, err
}
