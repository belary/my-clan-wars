package worker

import (
	"crypto/rand"
	"errors"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

func testLeaseStore(t *testing.T, addr, scope string) *scanLeaseStore {
	t.Helper()
	cfg := config.Config{Redis: config.RedisConfig{Enabled: true, Addr: addr, Environment: "test"}, DSN: "root@tcp(127.0.0.1:13316)/slg_test_" + scope}
	c := newRedisClient(cfg.Redis)
	t.Cleanup(func() { c.pool.Close() })
	s, err := newScanLeaseStore(c, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustAcquire(t *testing.T, s *scanLeaseStore) *scanLease {
	t.Helper()
	l, err := s.acquire(t.Context())
	if err != nil || l == nil {
		t.Fatalf("expected lease: %v", err)
	}
	return l
}

func TestLeaseAcquire(t *testing.T) {
	addr, scope := testdb.RedisAddr(t), rand.Text()
	var wg sync.WaitGroup
	start := make(chan struct{})
	var results [12]*scanLease
	for i := range results {
		s := testLeaseStore(t, addr, scope)
		wg.Go(func() {
			<-start
			l, err := s.acquire(t.Context())
			if err != nil {
				t.Error(err)
			}
			results[i] = l
		})
	}
	close(start)
	wg.Wait()
	winners := slices.DeleteFunc(results[:], func(l *scanLease) bool { return l == nil })
	if len(winners) != 1 {
		t.Fatalf("winners=%d", len(winners))
	}
	w := winners[0]
	s := w.store
	ttl, err := redis.Int64(s.client.do(t.Context(), "PTTL", s.key))
	if err != nil || ttl <= 0 || ttl > s.ttl.Milliseconds() {
		t.Fatal("invalid TTL", ttl, err)
	}
	t.Logf("winners=1 busy=11 TTL=%dms", ttl)
	if err := w.release(t.Context()); err != nil {
		t.Fatal(err)
	}
	if next := mustAcquire(t, s); next.token == w.token || next.token == "" {
		t.Fatal("owner token reused")
	}
}

func checkProgress(t *testing.T, s *scanLeaseStore, world, city, completed string) {
	t.Helper()
	fields, err := redis.Strings(s.client.do(t.Context(), "HMGET", s.progress, "world", "city", "completed"))
	if err != nil || !slices.Equal(fields, []string{world, city, completed}) {
		t.Fatal("unexpected scan progress", err)
	}
}

func TestLeaseMutations(t *testing.T) {
	ctx := t.Context()
	s := testLeaseStore(t, testdb.RedisAddr(t), rand.Text())
	l := mustAcquire(t, s)
	defer s.client.do(ctx, "DEL", s.progress)
	// Busy must never dispatch the callback or return a fallback error.
	if err := s.withLease(ctx, func(*scanLease) error { t.Fatal("busy range dispatched"); return nil }); err != nil {
		t.Fatal(err)
	}
	before := l.until
	time.Sleep(30 * time.Millisecond)
	if err := l.renew(ctx); err != nil || !l.until.After(before) {
		t.Fatal("renew failed", err)
	}
	pos := services.QueueID{World: 1, City: 9007199254740993}
	if err := l.save(ctx, pos); err != nil {
		t.Fatal(err)
	}
	checkProgress(t, s, "1", "9007199254740993", "")
	if err := l.complete(ctx, pos); err != nil {
		t.Fatal(err)
	}
	checkProgress(t, s, "1", "9007199254740993", l.token)
	if err := l.release(ctx); err != nil || l.canDispatch() {
		t.Fatal("release failed", err)
	}
	if err := l.save(ctx, pos); !errors.Is(err, errLeaseLost) {
		t.Fatal("released writer admitted")
	}
}

func TestLeaseRenewalLimit(t *testing.T) {
	ctx := t.Context()
	s := testLeaseStore(t, testdb.RedisAddr(t), rand.Text())
	s.ttl = 500 * time.Millisecond
	err := s.withLease(ctx, func(l *scanLease) error {
		time.Sleep(750 * time.Millisecond)
		if !l.canDispatch() {
			t.Error("lost before renewal budget exhausted")
		}
		time.Sleep(350 * time.Millisecond)
		if l.canDispatch() {
			t.Error("lease exceeded time limit")
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.renewals != 2 {
			t.Error("wrong number of renewals")
		}
		return nil
	})
	if !errors.Is(err, errLeaseLost) {
		t.Fatalf("expected expiry: %v", err)
	}
}

func TestLeaseLossWithTransaction(t *testing.T) {
	ctx := t.Context()
	addr := testdb.RedisAddr(t)
	db, dsn := testdb.OpenWithDSN(t)
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec("CREATE TABLE lease_test (id INT PRIMARY KEY) ENGINE=InnoDB"); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DSN: dsn, Redis: config.RedisConfig{Enabled: true, Addr: addr, Environment: "test"}}
	c := newRedisClient(cfg.Redis)
	defer c.pool.Close()
	s, err := newScanLeaseStore(c, cfg)
	if err != nil {
		t.Fatal(err)
	}
	err = s.withLease(ctx, func(l *scanLease) error {
		if !l.canDispatch() {
			return errors.New("initial admission denied")
		}
		tx, err := pool.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec("INSERT INTO lease_test VALUES (1)"); err != nil {
			return err
		}
		// Simulate loss of only this random database's lease during the transaction.
		if _, err = c.do(ctx, "DEL", s.key); err != nil {
			return err
		}
		end := time.Now().Add(1500 * time.Millisecond)
		for l.canDispatch() && time.Now().Before(end) {
			time.Sleep(10 * time.Millisecond)
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		if l.canDispatch() {
			_, err = pool.Exec("INSERT INTO lease_test VALUES (2)")
		}
		return err
	})
	if !errors.Is(err, errLeaseLost) {
		t.Fatal("renewal did not detect loss", err)
	}
	var n int
	if err = pool.QueryRow("SELECT COUNT(*) FROM lease_test").Scan(&n); err != nil || n != 1 {
		t.Fatalf("committed=%d err=%v", n, err)
	}
}

func TestLeaseUnavailable(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s := testLeaseStore(t, l.Addr().String(), rand.Text())
	if lease, err := s.acquire(t.Context()); lease != nil || !errors.Is(err, errLeaseUnavailable) {
		t.Fatalf("ambiguous result treated as contention or success: %v", err)
	}
}

func TestLeaseRedisLatency(t *testing.T) {
	s := testLeaseStore(t, testdb.RedisAddr(t), rand.Text())
	times := make([]time.Duration, 100)
	for i := range times {
		start := time.Now()
		if err := s.client.ping(t.Context()); err != nil {
			t.Fatal(err)
		}
		times[i] = time.Since(start)
	}
	slices.Sort(times)
	t.Logf("100 probes p50=%v p99=%v max=%v", times[49], times[98], times[99])
}
