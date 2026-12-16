package baseline

import (
	"io"
	"net"
	"testing"
	"time"

	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
)

func TestRedisLocalScan(t *testing.T) {
	addr := testdb.RedisAddr(t)
	d := pending(t, 3, time.Now())
	cfg := config.Config{ScanPage: 2, Redis: config.RedisConfig{Enabled: true, Addr: addr}}
	r := newRecorder()
	stop := d.startWorker(t, cfg, r, true)
	eventually(t, 5*time.Second, func() bool { return d.completed(t) == 3 && r.count("redis_probe_ok") > 0 })
	stop()
	d.reconcile(t)
}

func TestRedisSilentScan(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	must(t, err)
	defer l.Close()
	d := pending(t, 2, time.Now())
	r := newRecorder()
	cfg := config.Config{ScanPage: 1, Redis: config.RedisConfig{Enabled: true, Addr: l.Addr().String()}}
	stop := d.startWorker(t, cfg, r, true)
	eventually(t, 4*time.Second, func() bool { return d.completed(t) == 2 && r.count("redis_timeout") == 1 })
	stop()
	if r.count("redis_degraded") != 1 || r.count("redis_recovered") != 0 {
		t.Fatal("invalid degraded state")
	}
	d.reconcile(t)
}

// Cut only the test connection. The dedicated project Redis stays online.
func TestRedisReconnect(t *testing.T) {
	addr := testdb.RedisAddr(t)
	d := pending(t, 8, time.Now())
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	must(t, err)
	defer l.Close()
	bridge := func() func() {
		must(t, l.SetDeadline(time.Now().Add(7*time.Second)))
		front, err := l.Accept()
		must(t, err)
		t.Cleanup(func() { front.Close() })
		back, err := net.DialTimeout("tcp", addr, time.Second)
		must(t, err)
		t.Cleanup(func() { back.Close() })
		go io.Copy(front, back)
		go io.Copy(back, front)
		return func() { front.Close(); back.Close() }
	}
	r := newRecorder()
	cfg := config.Config{ScanPage: 1, Redis: config.RedisConfig{Enabled: true, Addr: l.Addr().String()}}
	start := time.Now()
	stop := d.startWorker(t, cfg, r, true)
	disconnect := bridge()
	eventually(t, time.Second, func() bool { return r.count("redis_probe_ok") == 1 })
	disconnect()
	eventually(t, 6*time.Second, func() bool { return r.count("redis_degraded") == 1 })
	n := d.completed(t)
	t.Logf("degraded after %s, completed=%d", time.Since(start), n)
	if n >= 8 {
		t.Fatal("expected outstanding orders at disconnect")
	}
	eventually(t, 4*time.Second, func() bool { return d.completed(t) == 8 })
	if r.count("redis_recovered") != 0 {
		t.Fatal("expected local completion during outage")
	}
	t.Logf("all orders settled after %s", time.Since(start))
	reconnect := bridge()
	defer reconnect()
	eventually(t, time.Second, func() bool { return r.count("redis_recovered") == 1 })
	stop()
	t.Logf("recovered after %s", time.Since(start))
	if r.count("redis_degraded") != 1 || r.count("redis_probe_ok") != 2 || len(r.times["redis_probe"]) != 3 || len(r.times["redis_pool_wait"]) != 3 {
		t.Fatal("unexpected probe metrics")
	}
	d.reconcile(t)
}
