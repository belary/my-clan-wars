package baseline

import (
	"testing"
	"time"

	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

func scanRedis(t *testing.T) config.RedisConfig {
	return config.RedisConfig{Enabled: true, ScanEnabled: true, Addr: testdb.RedisAddr(t), Environment: "test"}
}

func TestScanSharedPages(t *testing.T) {
	cfg := config.Config{Redis: scanRedis(t), ScanPage: 2}
	d := pending(t, 6, time.Now())
	exec := func(query string, args ...any) { _, err := d.game.DB.Exec(query, args...); must(t, err) }
	exec("UPDATE world_event SET due_at=DATE_ADD(due_at, INTERVAL 1 HOUR) WHERE city_id=?", d.cities[0].city)
	exec("UPDATE world_event SET retry_after=DATE_ADD(UTC_TIMESTAMP(), INTERVAL 1 HOUR) WHERE city_id=?", d.cities[1].city)
	exec("UPDATE world_event SET status=2 WHERE city_id=?", d.cities[2].city)
	page := func(expected int, ids ...int) {
		t.Helper()
		r := newRecorder()
		stop := d.startWorker(t, cfg, r, true)
		eventually(t, 3*time.Second, func() bool { return r.count("redis_scan_completed") == 1 })
		stop()
		if d.completed(t) != expected || len(r.seen) != len(ids) {
			t.Fatalf("completed=%d queues=%v", d.completed(t), r.seen)
		}
		for _, i := range ids {
			if !r.seen[services.QueueID{World: d.world, City: d.cities[i].city}] {
				t.Fatalf("wrong shared cursor: %v", r.seen)
			}
		}
	}
	page(1, 1, 3)
	exec("UPDATE world_event SET due_at=? WHERE city_id=?", d.cities[0].order.FinishAt, d.cities[0].city)
	exec("UPDATE world_event SET retry_after=NULL WHERE city_id=?", d.cities[1].city)
	exec("UPDATE world_event SET status=0 WHERE city_id=?", d.cities[2].city)
	page(3, 4, 5)
	page(3)
	page(5, 0, 1)
	page(6, 2)
	d.reconcile(t)
}

func TestScanPageAbort(t *testing.T) {
	d := pending(t, 3, time.Now())
	s := services.NewScanner(d.game, 2, 1, 1)
	calls := 0
	after, err := s.CityPage(t.Context(), services.QueueID{}, func() error {
		calls++
		if calls > 1 {
			return services.ErrUnavailable
		}
		return nil
	})
	if err == nil || after != (services.QueueID{}) || d.completed(t) != 1 {
		t.Fatal("published an incomplete page")
	}
	must(t, s.Cities(t.Context()))
	d.reconcile(t)
}

func TestScanRound(t *testing.T) {
	for _, mode := range []string{"mysql", "pulsar"} {
		t.Run(mode, func(t *testing.T) {
			cfg := config.Config{}
			if mode == "pulsar" {
				cfg = testdb.Pulsar(t)
			}
			cfg.Redis = scanRedis(t)
			d := pending(t, 1, time.Now())
			r := newRecorder()
			stop := d.startWorker(t, cfg, r, true)
			eventually(t, 3*time.Second, func() bool { return r.count("redis_scan_completed") == 1 })
			stop()
			second := d.startWorker(t, cfg, r, true)
			eventually(t, 2*time.Second, func() bool { return r.count("redis_scan_wait") > 0 })
			time.Sleep(200 * time.Millisecond)
			if r.count("redis_scan_started") != 1 {
				t.Fatal("rescan after release")
			}
			if mode == "mysql" {
				eventually(t, 2*time.Second, func() bool { return r.count("redis_scan_completed") == 2 })
			}
			second()
			d.reconcile(t)
		})
	}
}
