package worker

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/config"
	"my-clan-wars/services"
)

const scanLeaseTTL = 2 * time.Second
const maxLeaseRenewals = 2

var (
	errLeaseUnavailable = errors.New("Redis lease outcome unknown")
	errLeaseLost        = errors.New("Redis lease no longer held")
)

type scanLeaseStore struct {
	client   *redisClient
	key      string
	progress string
	ttl      time.Duration
}

func newScanLeaseStore(client *redisClient, cfg config.Config) (*scanLeaseStore, error) {
	prefix, err := cfg.Redis.ScanPrefix(cfg.DSN)
	if err != nil {
		return nil, err
	}
	return &scanLeaseStore{client: client, key: prefix + "{mist}:owner", progress: prefix + "{mist}:progress", ttl: scanLeaseTTL}, nil
}

type scanLease struct {
	store    *scanLeaseStore
	token    string
	mu       sync.Mutex
	until    time.Time
	limit    time.Time
	renewals int
	nextAt   int64
}

// A nil lease without an error means contention: skip this turn. Never retry
// a timed-out SET: its token might already be live on the server.
func (s *scanLeaseStore) acquire(ctx context.Context) (*scanLease, error) {
	token := rand.Text()
	until := time.Now().Add(s.ttl)
	reply, err := redis.String(s.client.do(ctx, "SET", s.key, token, "NX", "PX", s.ttl.Milliseconds()))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, redis.ErrNil) {
		s.client.count("redis_lease_busy")
		return nil, nil
	}
	if err != nil || reply != "OK" {
		s.client.count("redis_lease_unknown")
		return nil, errLeaseUnavailable
	}
	if !time.Now().Before(until) {
		return nil, errLeaseLost
	}
	s.client.count("redis_lease_acquired")
	return &scanLease{store: s, token: token, until: until, limit: until.Add(maxLeaseRenewals * s.ttl / 2)}, nil
}

// Redis checks ownership even if the caller stopped running after checking
// its local deadline. Keep IDs as decimal strings (Lua numbers lose precision).
const updateLease = `
if redis.call('GET',KEYS[1]) ~= ARGV[1] then return 0 end
local op = ARGV[2]
if op == 'release' then return redis.call('DEL',KEYS[1]) end
if op == 'renew' then return redis.call('PEXPIRE',KEYS[1],ARGV[3]) end
if op ~= 'save' and op ~= 'complete' then return redis.error_reply('unknown lease operation') end
local done = ''
if op == 'complete' then done = ARGV[1] end
redis.call('HSET',KEYS[2],'world',ARGV[4],'city',ARGV[5],'completed',done,'next_at',ARGV[6])
redis.call('EXPIRE',KEYS[2],300)
return 1`

func (s *scanLeaseStore) compareAndApply(ctx context.Context, token, op string, ttl time.Duration, cursor services.QueueID, nextAt int64) error {
	ok, err := redis.Bool(s.client.do(ctx, "EVAL", updateLease, 2, s.key, s.progress, token, op, ttl.Milliseconds(), cursor.World, cursor.City, nextAt))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		s.client.count("redis_lease_unknown")
		return errLeaseUnavailable
	}
	if !ok {
		s.client.count("redis_lease_lost")
		return errLeaseLost
	}
	return nil
}

// Check before dispatching each transaction. A running transaction keeps its
// original context; only further admissions stop when the lease expires.
func (l *scanLease) canDispatch() bool {
	return l.hasTime(0)
}
func (l *scanLease) hasTime(reserve time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return time.Now().Add(reserve).Before(l.until)
}

func (l *scanLease) mutate(ctx context.Context, op string, cursor services.QueueID) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if !now.Before(l.until) {
		return errLeaseLost
	}
	ttl := min(l.store.ttl, l.limit.Sub(now)).Truncate(time.Millisecond)
	if op == "renew" && (l.renewals >= maxLeaseRenewals || ttl <= 0) {
		l.until = time.Time{}
		return errLeaseLost
	}
	err := l.store.compareAndApply(ctx, l.token, op, ttl, cursor, l.nextAt)
	if err != nil || op == "release" {
		l.until = time.Time{}
		return err
	}
	if !time.Now().Before(l.until) {
		return errLeaseLost
	}
	if op == "renew" {
		l.renewals++
		l.until = now.Add(ttl)
	}
	return nil
}

func (l *scanLease) renew(ctx context.Context) error {
	return l.mutate(ctx, "renew", services.QueueID{})
}

func (l *scanLease) save(ctx context.Context, cursor services.QueueID) error {
	return l.mutate(ctx, "save", cursor)
}

func (l *scanLease) complete(ctx context.Context, cursor services.QueueID) error {
	return l.mutate(ctx, "complete", cursor)
}

func (l *scanLease) release(ctx context.Context) error {
	return l.mutate(ctx, "release", services.QueueID{})
}

// A busy range is a successful skip. Only the caller decides whether an
// unavailable store warrants a local scan. Do not cancel in-flight work.
func (s *scanLeaseStore) withLease(ctx context.Context, work func(*scanLease) error) error {
	l, err := s.acquire(ctx)
	if err != nil || l == nil {
		return err
	}
	done := make(chan struct{})
	renewed := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(s.ttl / 2)
		defer ticker.Stop()
		for range maxLeaseRenewals {
			select {
			case <-done:
				renewed <- nil
				return
			case <-ctx.Done():
				renewed <- ctx.Err()
				return
			case <-ticker.C:
				if err := l.renew(ctx); err != nil {
					renewed <- err
					return
				}
			}
		}
		renewed <- nil
	}()
	workErr := work(l)
	close(done)
	if renewErr := <-renewed; renewErr != nil {
		return errors.Join(workErr, renewErr)
	}
	return errors.Join(workErr, l.release(ctx))
}
