package baseline

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
	"my-clan-wars/settings"
	"my-clan-wars/worker"
)

func (r *recorder) count(name string) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.counts[name]
}

func (d *dataset) startWorker(t *testing.T, c config.Config, r *recorder, scan bool) func() {
	c.DSN = d.dsn
	pool, err := settings.InitDb(d.dsn)
	must(t, err)
	g, err := services.New(pool)
	must(t, err)
	if os.Getenv("HC_CITY_ACTORS") == "1" {
		c.CityActors = true
		g.CityActors = true
	}
	g.Observer = r
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		defer g.DB.Close()
		if scan {
			worker.Run(ctx, g, c)
			done <- nil
			return
		}
		done <- worker.ServeBroker(ctx, g, c)
	}()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		case <-time.After(15 * time.Second):
			t.Error("worker shutdown timeout")
		}
	}
	t.Cleanup(stop)
	return stop
}

func (d *dataset) completed(t *testing.T) int {
	var n int
	must(t, d.game.DB.QueryRow("SELECT COUNT(*) FROM world_event WHERE world_id=? AND status=1", d.world).Scan(&n))
	return n
}

type crashObserver struct {
	*recorder
	point string
}

func (o crashObserver) Count(name string) {
	if name == o.point {
		os.Exit(73)
	}
}
func (o crashObserver) Duration(name string, _ time.Duration) {
	if name == o.point {
		os.Exit(73)
	}
}

// Re-exec this test so the process disappears with the actual connection
// and unacknowledged delivery. No service code knows about the exit points.
func TestBrokerCrash(t *testing.T) {
	if point := os.Getenv("SLG_CHILD_CRASH"); point != "" {
		cfg := testdb.Pulsar(t)
		dsn := os.Getenv("SLG_CHILD_DATABASE")
		db, err := mysql.ParseDSN(dsn)
		must(t, err)
		host, _, err := net.SplitHostPort(db.Addr)
		must(t, err)
		if !net.ParseIP(host).IsLoopback() || !strings.HasPrefix(db.DBName, "slg_test_") {
			t.Fatal("invalid child database")
		}
		cfg.PulsarTopic = os.Getenv("SLG_CHILD_TOPIC")
		if !strings.HasPrefix(cfg.PulsarTopic, "persistent://public/default/slg-test-") {
			t.Fatal("invalid test topic")
		}
		pool, err := settings.InitDb(dsn)
		must(t, err)
		g, err := services.New(pool)
		must(t, err)
		if os.Getenv("HC_CITY_ACTORS") == "1" {
			cfg.CityActors = true
			g.CityActors = true
		}
		g.Observer = crashObserver{newRecorder(), point}
		if strings.HasPrefix(point, "publish_") {
			g.Now = func() time.Time { return time.Now().Add(-time.Hour) }
		}
		t.Fatal(worker.ServeBroker(t.Context(), g, cfg))
	}
	for _, point := range []string{"publish_claim", "publish_confirmed", "event_precommit", "event_tx"} {
		t.Run(point, func(t *testing.T) {
			cfg := testdb.Pulsar(t)
			d := pending(t, 1, time.Now())
			exe, err := os.Executable()
			must(t, err)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestBrokerCrash$")
			cmd.Env = append(os.Environ(), "SLG_CHILD_CRASH="+point, "SLG_CHILD_DATABASE="+d.dsn, "SLG_CHILD_TOPIC="+cfg.PulsarTopic)
			out, err := cmd.CombinedOutput()
			if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 73 {
				t.Fatalf("%v %s", err, out)
			}
			committed := point == "event_tx"
			if (d.completed(t) == 1) != committed {
				t.Fatal("wrong commit state at exit")
			}
			if strings.HasPrefix(point, "publish_") {
				if d.published(t) != 0 {
					t.Fatal("unexpected receipt")
				}
				// Verify a live lease before advancing just this fixture's expiry.
				result, err := d.game.DB.Exec("UPDATE world_event SET publish_after=UTC_TIMESTAMP(3) WHERE world_id=? AND publish_attempts=1 AND publish_after>UTC_TIMESTAMP(3)", d.world)
				must(t, err)
				n, err := result.RowsAffected()
				must(t, err)
				if n != 1 {
					t.Fatal("lease lost")
				}
			}
			r := newRecorder()
			stop := d.startWorker(t, cfg, r, false)
			eventually(t, 18*time.Second, func() bool { return d.completed(t) == 1 && r.count("ack") >= 1 })
			stop()
			if committed && r.count("wake_duplicate") == 0 {
				t.Fatal("missing redelivery after commit")
			}
			if point == "publish_claim" && r.count("publish_retry") != 1 {
				t.Fatal("lease not reclaimed")
			}
			t.Logf("reclaims=%d receipts=%d ack=%d duplicates=%d", r.count("publish_retry"), r.count("publish_confirmed"), r.count("ack"), r.count("wake_duplicate"))
			d.reconcile(t)
		})
	}
}

func TestBrokerOutage(t *testing.T) {
	cfg := testdb.Pulsar(t)
	d := newDataset(t, 2, time.Now().UTC().Truncate(time.Second).Add(-240*time.Second))
	r := newRecorder()
	manual := os.Getenv("SLG_TEST_BROKER_RESTART") == "1"
	down := cfg
	if manual {
		d.startWorker(t, cfg, r, true)
		eventually(t, 10*time.Second, func() bool { return r.count("broker_connected") == 1 && r.count("scans") >= 2 })
		t.Log("READY FOR TEMPORARY BROKER STOP")
		eventually(t, 18*time.Second, func() bool {
			c, err := net.DialTimeout("tcp", strings.TrimPrefix(cfg.PulsarURL, "pulsar://"), time.Second)
			if err != nil {
				return true
			}
			c.Close()
			return false
		})
	} else {
		// Reserve an unresponsive local endpoint. Never stop a shared test broker.
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		must(t, err)
		t.Cleanup(func() { listener.Close() })
		down.PulsarURL = "pulsar://" + listener.Addr().String()
	}
	for i := range d.cities {
		due := time.Now().UTC().Truncate(time.Second)
		if i == 1 {
			if manual {
				due = due.Add(24 * time.Second)
			} else {
				due = due.Add(5 * time.Second)
			}
		}
		d.game.Now = func() time.Time { return due.Add(-150 * time.Second) }
		o, err := d.build(t.Context(), i)
		must(t, err)
		d.cities[i].order = o
	}
	d.game.Now = time.Now
	stop := d.startWorker(t, down, r, true)
	eventually(t, 5*time.Second, func() bool { return d.completed(t) == 1 })
	if d.published(t) != 0 {
		t.Fatal("unexpected receipt while broker down")
	}
	t.Log("FALLBACK COMMITTED WHILE DISCONNECTED")
	if !manual {
		d.startWorker(t, cfg, r, false)
	}
	eventually(t, 28*time.Second, func() bool { return d.completed(t) == 2 && r.count("ack") >= 1 })
	stop()
	r.mu.Lock()
	scans, messages := len(r.times["completion_scan"]), len(r.times["completion_consumer"])
	r.mu.Unlock()
	if scans != 1 || messages != 1 {
		t.Fatalf("fallback=%d broker=%d", scans, messages)
	}
	t.Logf("scan=%d broker=%d confirmed=%d", scans, messages, r.count("publish_confirmed"))
	d.reconcile(t)
}
