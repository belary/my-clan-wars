//go:build hc03

package services

import (
	"context"
	"hash/fnv"
	"time"
)

type yieldKey struct{}

// Private to a single sequential command. No sharing between HTTP retries.
type yieldState struct {
	world, city, id int64
	seed            uint64
	base, spent     time.Duration
	waits           int
	record          *HCRecord
	onWait          func()
}

func WithHCYield(ctx context.Context, ms int, key string, r *HCRecord) context.Context {
	if ms != 5 && ms != 20 {
		panic("unexpected HO03 delay")
	}
	h := fnv.New64a()
	h.Write([]byte(key))
	return context.WithValue(ctx, yieldKey{}, &yieldState{base: time.Duration(ms) * time.Millisecond, seed: h.Sum64(), record: r})
}

func noteDuplicate(ctx context.Context, world int64, e event, source string) {
	if q, _ := ctx.Value(yieldKey{}).(*yieldState); q != nil && source == "catchup" {
		q.world, q.city, q.id = world, e.City, e.ID
	}
}

func (q *yieldState) delay(id int64) time.Duration {
	x := q.seed ^ (uint64(id) * 0x9e3779b97f4a7c15)
	return q.base * time.Duration(80+(x^(x>>32))%41) / 100
}

// Called only after rollback. A completed hint consumes one catchup iteration,
// never authorizes a command and never advances the queue itself.
func (s *GameService) yieldCompleted(ctx context.Context, world, city int64, e event, now time.Time) (bool, error) {
	q, _ := ctx.Value(yieldKey{}).(*yieldState)
	if q == nil {
		return false, nil
	}
	last := q.id
	q.id = 0
	if last == 0 || last == e.ID || q.world != world || q.city != city || e.City != city || city <= 0 || e.Global || e.Type != 3 || e.Status != 0 || e.Due.After(now) || e.Retry.Valid || q.waits >= 4 {
		return false, nil
	}
	d := q.delay(e.ID)
	if d > 80*time.Millisecond-q.spent {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if end, ok := ctx.Deadline(); ok && time.Until(end) <= d {
		return false, nil
	}
	q.waits++
	q.record.Point("yield_delay_us", d.Microseconds())
	if q.onWait != nil {
		q.onWait()
	}
	start := time.Now()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-timer.C:
	}
	elapsed := time.Since(start)
	q.spent += max(d, elapsed)
	q.record.Duration("yield_wait", elapsed)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	var status int
	err := s.DB.QueryRowContext(ctx, "SELECT status FROM world_event WHERE world_id=? AND id=? AND city_id=? AND peer_city_id=? AND event_type=3 AND subject_id=?", world, e.ID, city, e.Peer, e.Subject).Scan(&status)
	if err != nil {
		return false, err
	}
	if status == 1 {
		q.record.Count("yield_done")
		return true, nil
	}
	q.record.Count("yield_active")
	return false, nil
}
