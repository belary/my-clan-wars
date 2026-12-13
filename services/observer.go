package services

import (
	"context"
	"database/sql"
	"time"
)

// Observer is optional. Set it before starting workers. Callbacks must be
// concurrency safe and must never wait for another connection or change state.
type Observer interface {
	Count(metric string)
	Duration(metric string, d time.Duration)
	// Called after closing the result set, before returning the connection.
	// Queue IDs are for detecting repeated discoveries, never metric labels.
	Scanned(ctx context.Context, conn *sql.Conn, queues []QueueID)
}

type QueueID struct{ World, City int64 }

func (s *GameService) count(name string) {
	if s.Observer != nil {
		s.Observer.Count(name)
	}
}

func (s *GameService) timedLock(ctx context.Context, tx *sql.Tx, id, city int64) (world, error) {
	if s.Observer == nil {
		return lockScope(ctx, tx, id, city)
	}
	start := time.Now()
	w, err := lockScope(ctx, tx, id, city)
	// Includes query execution and network latency. Not InnoDB row wait time.
	s.Observer.Duration("lock_queries", time.Since(start))
	return w, err
}
