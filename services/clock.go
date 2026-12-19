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
	err := tx.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6)").Scan(&db)
	if err != nil {
		return time.Time{}, errors.Join(ErrClock, err)
	}
	if s.CheckUTC(a, db, s.Now()) != nil {
		return time.Time{}, ErrClock
	}
	return db.UTC(), nil
}

func (s *GameService) commitAt(ctx context.Context, tx *sql.Tx, start time.Time) error {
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
	return tx.Commit()
}
