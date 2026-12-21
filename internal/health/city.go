package health

import (
	"context"
	"database/sql"
	"my-clan-wars/internal/citycache"
	"my-clan-wars/settings"
	"sync/atomic"
	"time"
)

type citySample struct {
	start, end, utc time.Time
	failures        uint64
}

// CityClock is only for the isolated, fixed-primary fast path. The drift
// allowance bounds database and host clock movement over one second.
type CityClock struct {
	latest atomic.Pointer[citySample]
	State  *State
	Drift  time.Duration
}

func (c *CityClock) Sample(ctx context.Context, db *sql.DB, b citycache.Binding) bool {
	ctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	var s citySample
	var g citycache.Guard
	var ro, super, n, max int
	s.failures = c.State.probeFailures.Load()
	s.start = c.State.Clock.LocalNow()
	err := db.QueryRowContext(ctx, "SELECT UTC_TIMESTAMP(6),@@global.read_only,@@global.super_read_only,(SELECT COUNT(*) FROM schema_migration),(SELECT MAX(version) FROM schema_migration),"+citycache.Columns+" FROM game_world w WHERE w.id=?", b.World).Scan(append([]any{&s.utc, &ro, &super, &n, &max}, g.Dest()...)...)
	s.end = c.State.Clock.LocalNow()
	if err != nil || ro != 0 || super != 0 || max != settings.SchemaVersion || n != max || !g.Matches(b) || c.State.Clock.Check(s.start, s.utc, s.end) != nil {
		c.latest.Store(nil)
		return false
	}
	c.latest.Store(&s)
	return true
}

func (c *CityClock) Run(ctx context.Context, db *sql.DB, b citycache.Binding) {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	defer c.latest.Store(nil)
	for {
		c.Sample(ctx, db, b)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Both checks around the Redis command must use this very same sample.
// UTC may have been sampled at any instant from start to end.
func (c *CityClock) Window(expires int64) (time.Time, func() bool) {
	s := c.latest.Load()
	check := func(now time.Time) (time.Time, bool) {
		if s == nil || s != c.latest.Load() || s.failures != c.State.probeFailures.Load() || c.Drift <= 0 || c.State.Draining.Load() || c.State.ScanFailed.Load() {
			return time.Time{}, false
		}
		n, _, blocked := c.State.Clock.Snapshot()
		age := now.Sub(s.start)
		if blocked || n.State != "ok" || age > time.Second || now.Before(s.end) || (now.UTC().Sub(s.start.UTC())-age).Abs() > c.Drift {
			return time.Time{}, false
		}
		lo := s.utc.Add(now.Sub(s.end) - c.Drift)
		hi := s.utc.Add(age + c.Drift)
		return lo.UTC().Truncate(time.Second), lo.Unix() == hi.Unix() && hi.Unix() < expires && now.Unix() < expires
	}
	at, ok := check(c.State.Clock.LocalNow())
	if !ok {
		return time.Time{}, nil
	}
	return at, func() bool { end, ok := check(c.State.Clock.LocalNow()); return ok && end.Equal(at) }
}
