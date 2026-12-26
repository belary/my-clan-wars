//go:build hc03

package baseline

import (
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/config"
)

// Hold the first of three queues beyond the *entire* renewal budget.
// A transaction admitted in time may finish. Neither the next queue nor
// the shared cursor may be dispatched by the expired owner.
func TestHO02SlowPage(t *testing.T) {
	cfg := config.Config{Redis: scanRedis(t), ScanPage: 3, ScanWorkers: 1}
	d := pending(t, 3, time.Now())
	lock, err := d.game.DB.Begin()
	must(t, err)
	defer lock.Rollback()
	_, err = lock.Exec("UPDATE city SET id=id WHERE world_id=?", d.world)
	must(t, err)
	prefix, err := cfg.Redis.ScanPrefix(d.dsn)
	must(t, err)
	conn, err := redis.Dial("tcp", cfg.Redis.Addr, redis.DialReadTimeout(time.Second))
	must(t, err)
	defer conn.Close()
	exists := func(name string) bool {
		v, e := redis.Bool(conn.Do("EXISTS", prefix+"{mist}:"+name))
		must(t, e)
		return v
	}
	r := newRecorder()
	stop := d.startWorker(t, cfg, r, true)
	eventually(t, 3*time.Second, func() bool { return r.count("queues") == 3 && exists("owner") })
	begin := time.Now()
	eventually(t, 6*time.Second, func() bool { return !exists("owner") })
	if elapsed := time.Since(begin); elapsed < 3500*time.Millisecond {
		t.Fatalf("renewals did not extend slow page: %s", elapsed)
	}
	must(t, lock.Rollback())
	eventually(t, 800*time.Millisecond, func() bool { return d.completed(t) == 1 })
	stop()
	if d.completed(t) != 1 || exists("progress") || r.count("redis_scan_completed") != 0 {
		t.Fatal("expired page advanced")
	}
	next := newRecorder()
	finish := d.startWorker(t, cfg, next, true)
	eventually(t, 3*time.Second, func() bool { return d.completed(t) == 3 && next.count("redis_scan_completed") == 1 })
	finish()
	if next.count("queues") != 2 || !exists("progress") {
		t.Fatal("incomplete takeover")
	}
	d.reconcile(t)
	t.Logf("slow page and takeover %s", time.Since(begin))
}
