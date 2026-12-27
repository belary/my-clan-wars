package services

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var ErrClock = errors.New("clock unavailable")

// Runtime roles sample UTC on the same connection after acquiring scope locks.
// Offline simulations without a validator retain their injected timeline.
func (s *GameService) businessTime(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	a := s.Now()
	if s.CheckUTC == nil {
		return a.UTC(), nil
	}
	var db time.Time
	var game time.Time
	var err error
	if s.PlayWorld != 0 {
		err = tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6),"+playInstant+" FROM dev_play_clock WHERE world_id=?", s.PlayWorld).Scan(&db, &game)
	} else {
		err = tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&db)
	}
	if err != nil {
		return time.Time{}, errors.Join(ErrClock, err)
	}
	if s.CheckUTC(a, db, s.Now()) != nil {
		return time.Time{}, ErrClock
	}
	if s.PlayWorld != 0 {
		return game.UTC(), nil
	}
	return db.UTC(), nil
}

func (s *GameService) commitAt(ctx context.Context, tx *sql.Tx, start time.Time) error {
	return s.commitAtTimed(ctx, tx, start, nil)
}

func (s *GameService) commitAtTimed(ctx context.Context, tx *sql.Tx, start time.Time, timer *marchTimer) error {
	timer.step("clock_check")
	if s.CheckUTC != nil {
		end, err := s.businessTime(ctx, tx)
		if err != nil || end.Before(start) {
			tx.Rollback()
			if err != nil {
				return err
			}
			return ErrClock
		}
	}
	if err := checkActorCommit(ctx, tx); err != nil {
		tx.Rollback()
		return err
	}
	timer.step("commit")
	err := tx.Commit()
	if err != nil {
		timer.stop("commit_unknown")
	} else {
		timer.stop("committed")
	}
	return err
}
