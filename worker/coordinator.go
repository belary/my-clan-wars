package worker

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/services"
)

// Use the Redis clock only for scheduling. Due times stay in MySQL.
const beginRound = `
if redis.call('GET',KEYS[1]) ~= ARGV[1] then return nil end
local stamp=redis.call('TIME')
local now=stamp[1]*1000+math.floor(stamp[2]/1000)
local p=redis.call('HMGET',KEYS[2],'next_at','world','city','completed')
if not p[4] or p[4]=='' then return {now,0,'0','0'} end
return {now,tonumber(p[1]) or 0,p[2] or '0',p[3] or '0'}`

type cityCoordinator struct {
	onResult  func(error)
	store     *scanLeaseStore
	interval  time.Duration
	scanner   *services.Scanner
	uncertain bool
	degraded  bool
}

func (c *cityCoordinator) run(ctx context.Context) {
	for ctx.Err() == nil {
		wait, err := c.round(ctx)
		if c.onResult != nil {
			c.onResult(err)
		}
		report(err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (c *cityCoordinator) round(ctx context.Context) (time.Duration, error) {
	ctx = services.WorkContext(ctx)
	wait := c.interval
	s := c.store
	started := false
	cycle := time.Now()
	err := s.withLease(ctx, func(l *scanLease) error {
		start := time.Now()
		values, err := redis.Int64s(s.client.do(ctx, "EVAL", beginRound, 2, s.key, s.progress, l.token))
		if err == redis.ErrNil {
			return errLeaseLost
		}
		if err != nil || len(values) != 4 {
			return errLeaseUnavailable
		}
		now, next := values[0], values[1]
		if next > now && next-now <= (30*time.Second).Milliseconds() {
			wait = time.Duration(next-now) * time.Millisecond
			s.client.count("redis_scan_wait")
			return nil
		}
		l.mu.Lock()
		l.nextAt = now + c.interval.Milliseconds()
		l.mu.Unlock()
		admit := func() error {
			if services.IntakeStopped(ctx) {
				return context.Canceled
			}
			if !l.canDispatch() {
				return errLeaseLost
			}
			return nil
		}
		if err := admit(); err != nil {
			return err
		}
		var after services.QueueID
		if !c.uncertain && values[2] > 0 && values[3] > 0 {
			after = services.QueueID{World: values[2], City: values[3]}
		}
		started = true
		nextDelay := c.interval
		for page := 1; ; page++ {
			if err := admit(); err != nil {
				return err
			}
			s.client.count("redis_scan_started")
			cursor, wake, err := c.scanner.CityPageWithWake(ctx, after, admit)
			if err != nil {
				return err
			}
			if err := admit(); err != nil {
				return err
			}
			// First try at the next known UTC second rather than a full
			// interval after an already late round. Never delay the normal
			// schedule. Only the relative delay is mapped to Redis time.
			if !wake.IsZero() {
				nextDelay = min(nextDelay, max(time.Millisecond, wake.Sub(start)+5*time.Millisecond))
				l.mu.Lock()
				l.nextAt = now + nextDelay.Milliseconds()
				l.mu.Unlock()
			}
			s.client.count("redis_scan_precommit")
			if err := l.complete(ctx, cursor); err != nil {
				return err
			}
			s.client.count("redis_scan_completed")
			c.uncertain = false
			// Only a confirmed full page may feed the next read. No wraparound
			// or local fallback after an ambiguous receipt.
			if !c.scanner.Continue(start, page, cursor) || !l.hasTime(250*time.Millisecond) {
				break
			}
			after = cursor
		}
		wait = max(time.Millisecond, nextDelay-time.Since(start))
		return nil
	})
	if ctx.Err() != nil {
		return wait, ctx.Err()
	}
	if errors.Is(err, errLeaseLost) {
		c.uncertain = true
		return wait, err
	}
	if errors.Is(err, errLeaseUnavailable) {
		c.uncertain = true
		if !c.degraded {
			c.degraded = true
			s.client.count("redis_scan_degraded")
			slog.Warn("scan coordination unavailable; continuing with local cursor")
		}
		// Never dispatch a second page if the first page or its receipt was uncertain.
		if started {
			return wait, err
		}
		select {
		case <-ctx.Done():
			return wait, ctx.Err()
		case <-time.After(rand.N(min(c.interval/4, 250*time.Millisecond))):
		}
		s.client.count("redis_scan_fallback")
		err = c.scanner.Cities(ctx)
		return max(c.interval/2, c.interval-time.Since(cycle)), err
	}
	if c.degraded && err == nil {
		c.degraded = false
		s.client.count("redis_scan_recovered")
		slog.Info("scan coordination recovered")
	}
	return wait, err
}
