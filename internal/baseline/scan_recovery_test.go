package baseline

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/gomodule/redigo/redis"
	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
	"my-clan-wars/settings"
	"my-clan-wars/worker"
)

func TestScanCrash(t *testing.T) {
	cfg := config.Config{Redis: scanRedis(t), ScanWorkers: 1, ScanPage: 3}
	if point := os.Getenv("SLG_SCAN_CHILD"); point != "" {
		cfg.DSN = os.Getenv("SLG_CHILD_DATABASE")
		db, err := mysql.ParseDSN(cfg.DSN)
		must(t, err)
		host, _, err := net.SplitHostPort(db.Addr)
		must(t, err)
		if !net.ParseIP(host).IsLoopback() || !strings.HasPrefix(db.DBName, "slg_test_") {
			t.Fatal("invalid child database")
		}
		pool, err := settings.InitDb(cfg.DSN)
		must(t, err)
		g, err := services.New(pool)
		must(t, err)
		g.Observer = crashObserver{newRecorder(), point}
		worker.Run(t.Context(), g, cfg)
		t.Fatal("missing crash")
	}
	for _, point := range []string{"event_tx", "redis_scan_precommit"} {
		t.Run(point, func(t *testing.T) {
			d := pending(t, 5, time.Now())
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestScanCrash$")
			cmd.Env = append(os.Environ(), "SLG_SCAN_CHILD="+point, "SLG_CHILD_DATABASE="+d.dsn)
			out, err := cmd.CombinedOutput()
			if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 73 {
				t.Fatalf("child exit: %v %s", err, out)
			}
			start := time.Now()
			before := d.completed(t)
			if point == "event_tx" && before != 1 || point == "redis_scan_precommit" && before != 3 {
				t.Fatalf("unexpected completed count %d", before)
			}
			r := newRecorder()
			stop := d.startWorker(t, cfg, r, true)
			eventually(t, 6*time.Second, func() bool { return r.count("redis_scan_started") > 0 })
			takeover := time.Since(start)
			eventually(t, 4*time.Second, func() bool { return d.completed(t) == 5 })
			stop()
			if r.count("redis_lease_busy") == 0 || r.count("redis_scan_fallback") != 0 || r.count("queues") != int64(5-before) {
				t.Fatal(r.counts)
			}
			t.Logf("before=%d takeover=%v drained=%v extra=%d", before, takeover, time.Since(start), r.count("repeated_queues"))
			d.reconcile(t)
		})
	}
}

func TestScanScaleRollback(t *testing.T) {
	cfg := config.Config{Redis: scanRedis(t), ScanPage: 2}
	d := pending(t, 12, time.Now())
	r := newRecorder()
	stop := d.startWorker(t, cfg, r, true)
	eventually(t, 3*time.Second, func() bool { return r.count("redis_scan_completed") == 1 })
	var extra []func()
	for range 3 {
		extra = append(extra, d.startWorker(t, cfg, r, true))
	}
	eventually(t, 4*time.Second, func() bool { return r.count("redis_scan_completed") == 3 })
	for _, end := range extra {
		end()
	}
	eventually(t, 4*time.Second, func() bool { return r.count("redis_scan_completed") == 4 })
	stop()
	if d.completed(t) != 8 || r.count("repeated_queues") != 0 {
		t.Fatal("scale changed coverage")
	}
	// The shared cursor is deliberately left intact. Each replacement must
	// discover the same first two outstanding queues using its own cursor.
	cfg.Redis.ScanEnabled = false
	lock, err := d.game.DB.Begin()
	must(t, err)
	defer lock.Rollback()
	_, err = lock.Exec("UPDATE city SET id=id WHERE world_id=?", d.world)
	must(t, err)
	a, b := newRecorder(), newRecorder()
	stopA := d.startWorker(t, cfg, a, true)
	stopB := d.startWorker(t, cfg, b, true)
	eventually(t, 3*time.Second, func() bool { return a.count("queues") == 2 && b.count("queues") == 2 })
	must(t, lock.Rollback())
	eventually(t, 5*time.Second, func() bool { return d.completed(t) == 12 })
	stopA()
	stopB()
	for _, rec := range []*recorder{a, b} {
		if rec.count("redis_lease_acquired") != 0 {
			t.Fatal("disabled worker acquired a lease")
		}
		for _, city := range d.cities[8:10] {
			if !rec.seen[services.QueueID{World: d.world, City: city.city}] {
				t.Fatal("rollback missed queue")
			}
		}
	}
	d.reconcile(t)
}

func TestScanLostLease(t *testing.T) {
	cfg := config.Config{Redis: scanRedis(t), ScanPage: 3, ScanWorkers: 1}
	d := pending(t, 3, time.Now())
	lock, err := d.game.DB.Begin()
	must(t, err)
	defer lock.Rollback()
	_, err = lock.Exec("UPDATE city SET id=id WHERE world_id=?", d.world)
	must(t, err)
	r := newRecorder()
	stop := d.startWorker(t, cfg, r, true)
	eventually(t, 3*time.Second, func() bool { return r.count("queues") == 3 })
	prefix, err := cfg.Redis.ScanPrefix(d.dsn)
	must(t, err)
	conn, err := redis.Dial("tcp", cfg.Redis.Addr, redis.DialReadTimeout(time.Second))
	must(t, err)
	defer conn.Close()
	n, err := redis.Int(conn.Do("DEL", prefix+"{mist}:owner"))
	must(t, err)
	if n != 1 {
		t.Fatal("missing lease")
	}
	eventually(t, 3*time.Second, func() bool { return r.count("redis_lease_lost") == 1 })
	must(t, lock.Rollback())
	eventually(t, time.Second, func() bool { return d.completed(t) == 1 })
	stop()
	n, err = redis.Int(conn.Do("EXISTS", prefix+"{mist}:progress"))
	must(t, err)
	if n != 0 || r.count("redis_scan_completed") != 0 {
		t.Fatal("lost lease published progress")
	}
	stop = d.startWorker(t, cfg, r, true)
	eventually(t, 3*time.Second, func() bool { return d.completed(t) == 3 })
	stop()
	d.reconcile(t)
}

// Reject connections at a test-only endpoint until recovery. Existing Redis
// and Pulsar services are never stopped or reconfigured.
func offlineProxy(t *testing.T, target string, online *atomic.Bool) string {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			front, err := l.Accept()
			if err != nil {
				return
			}
			if !online.Load() {
				front.Close()
				continue
			}
			go func() {
				defer front.Close()
				back, err := net.DialTimeout("tcp", target, time.Second)
				if err != nil {
					return
				}
				defer back.Close()
				go io.Copy(back, front)
				io.Copy(front, back)
			}()
		}
	}()
	return l.Addr().String()
}

func TestScanOutages(t *testing.T) {
	for _, mode := range []string{"redis", "pulsar", "both"} {
		t.Run(mode, func(t *testing.T) {
			var online atomic.Bool
			cfg := config.Config{ScanPage: 2}
			if mode != "redis" {
				cfg = testdb.Pulsar(t)
				cfg.PulsarURL = "pulsar://" + offlineProxy(t, strings.TrimPrefix(cfg.PulsarURL, "pulsar://"), &online)
			}
			cfg.Redis = scanRedis(t)
			if mode != "pulsar" {
				cfg.Redis.Addr = offlineProxy(t, cfg.Redis.Addr, &online)
			}
			d := pending(t, 4, time.Now())
			r := newRecorder()
			start := time.Now()
			stop := d.startWorker(t, cfg, r, true)
			eventually(t, 5*time.Second, func() bool { return d.completed(t) == 4 })
			drain := time.Since(start)
			if d.published(t) != 0 || r.count("broker_connected") != 0 {
				t.Fatal("unexpected broker delivery")
			}
			online.Store(true)
			eventually(t, 38*time.Second, func() bool {
				return (mode == "redis" || r.count("broker_connected") > 0) && (mode == "pulsar" || r.count("redis_scan_recovered") > 0)
			})
			stop()
			if r.count("repeated_queues") != 0 || len(r.times["completion_scan"]) != 4 || (mode != "pulsar") != (r.count("redis_scan_fallback") > 0) {
				t.Fatal(r.counts)
			}
			t.Logf("drained=%s recovery after restore=%s extra=%d fallback=%d", drain, time.Since(start)-drain, r.count("repeated_queues"), r.count("redis_scan_fallback"))
			d.reconcile(t)
		})
	}
}

func TestScanUncertainCursor(t *testing.T) {
	cfg := config.Config{Redis: scanRedis(t), ScanPage: 1}
	d := pending(t, 3, time.Now())
	first := d.cities[0].city
	_, err := d.game.DB.Exec("UPDATE world_event SET retry_after=DATE_ADD(UTC_TIMESTAMP(), INTERVAL 1 HOUR) WHERE city_id=?", first)
	must(t, err)
	// Both shared and fallback cursors will point past the blocked city.
	old := newRecorder()
	stop := d.startWorker(t, cfg, old, true)
	eventually(t, 3*time.Second, func() bool { return old.count("redis_scan_completed") == 1 })
	stop()
	var online atomic.Bool
	cfg.Redis.Addr = offlineProxy(t, cfg.Redis.Addr, &online)
	r := newRecorder()
	stop = d.startWorker(t, cfg, r, true)
	eventually(t, 2*time.Second, func() bool { return r.count("queues") == 1 })
	_, err = d.game.DB.Exec("UPDATE world_event SET retry_after=NULL WHERE city_id=?", first)
	must(t, err)
	online.Store(true)
	eventually(t, 3*time.Second, func() bool { return r.count("redis_scan_completed") == 1 })
	var status int
	must(t, d.game.DB.QueryRow("SELECT status FROM world_event WHERE city_id=?", first).Scan(&status))
	if status != 1 || r.count("redis_scan_recovered") != 1 {
		t.Fatal("uncertain progress did not restart from head")
	}
	eventually(t, 4*time.Second, func() bool { return d.completed(t) == 3 })
	stop()
	d.reconcile(t)
}
