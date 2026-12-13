package baseline

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"time"

	"my-clan-wars/config"
	"my-clan-wars/controllers"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/models"
	"my-clan-wars/worker"
)

// Each subtest owns an isolated world, pool and worker. The HTTP server
// retains the current single-player authentication model.
func TestSingleInstance(t *testing.T) {
	t.Run("mysql", func(t *testing.T) { runBaseline(t, "mysql", config.Config{}) })
	t.Run("pulsar", func(t *testing.T) { runBaseline(t, "pulsar", testdb.Pulsar(t)) })
}

func (d *dataset) readCity(t *testing.T, r *recorder) {
	t.Helper()
	const token = "baseline-only-development-player"
	s := d.cities[0]
	srv := httptest.NewServer(controllers.InitController(d.game, token, s.player))
	defer srv.Close()
	addr := fmt.Sprintf("%s/api/v1/worlds/%d/cities/%d", srv.URL, d.world, s.city)
	client := srv.Client()
	client.Timeout = 5 * time.Second
	for i := 0; i < 100; i++ {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, addr, nil)
		must(t, err)
		req.Header.Set("Authorization", "Bearer "+token)
		begin := time.Now()
		resp, err := client.Do(req)
		must(t, err)
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		must(t, err)
		r.Duration("read_e2e", time.Since(begin))
		var out struct {
			Code int
			Data models.City
		}
		must(t, json.Unmarshal(data, &out))
		if resp.StatusCode != 200 || out.Code != 200 || out.Data.ID != s.city {
			t.Fatalf("read %d status=%d city=%d", i, resp.StatusCode, out.Data.ID)
		}
	}
}

func (d *dataset) buildBurst(t *testing.T, r *recorder) {
	t.Helper()
	begin := make(chan struct{})
	var group sync.WaitGroup
	errs := make([]error, len(d.cities))
	for i := range d.cities {
		group.Go(func() {
			<-begin
			start := time.Now()
			d.cities[i].order, errs[i] = d.build(t.Context(), i)
			r.Duration("build_service", time.Since(start))
		})
	}
	start := time.Now()
	close(begin)
	group.Wait()
	r.Duration("build_batch", time.Since(start))
	for i, err := range errs {
		if err != nil {
			r.Count("build_failed")
			t.Errorf("city=%d build: %v", d.cities[i].city, err)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
}

func (d *dataset) complete(t *testing.T, r *recorder, cfg config.Config, source string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		worker.Run(ctx, d.game, cfg)
	}()
	defer func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(12 * time.Second):
			t.Fatal("worker shutdown timed out")
		}
	}()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", source, ctx.Err())
		case <-tick.C:
			r.mu.Lock()
			n := len(r.times["completion_"+source])
			r.mu.Unlock()
			if n == len(d.cities) {
				return
			}
		}
	}
}

func runBaseline(t *testing.T, mode string, cfg config.Config) {
	const n = 32
	// Seed the world before the opening timestamp, then align all orders
	// six seconds ahead without altering persisted rules, costs or due times.
	d := newDataset(t, n, time.Now().UTC().Truncate(time.Second).Add(-180*time.Second))
	g := d.game
	r := newRecorder()
	g.Observer = r
	var version string
	must(t, g.DB.QueryRow("SELECT VERSION()").Scan(&version))
	before := d.snapshot(t)
	d.readCity(t, r)
	due := time.Now().UTC().Truncate(time.Second).Add(6 * time.Second)
	g.Now = func() time.Time { return due.Add(-150 * time.Second) }
	r.pool = g.DB
	d.buildBurst(t, r)
	g.Now = time.Now
	if time.Until(due) < time.Second {
		t.Fatal("build burst exceeded time budget")
	}
	for _, s := range d.cities {
		if !s.order.FinishAt.Equal(due) {
			t.Fatal("unexpected completion time")
		}
	}
	source := "scan"
	if mode == "pulsar" {
		source = "consumer"
	}
	queued := d.snapshot(t)
	d.complete(t, r, cfg, source)
	after := d.snapshot(t)
	must(t, r.scanError)
	d.reconcile(t)
	if mode == "pulsar" {
		var published int
		must(t, g.DB.QueryRow("SELECT COUNT(*) FROM world_event WHERE world_id=? AND published_at IS NOT NULL AND published_at<due_at", d.world).Scan(&published))
		if published != n {
			t.Fatalf("expected %d messages confirmed before due, got %d", n, published)
		}
	}
	for key, want := range map[string]int{"event_tx": n, "command_tx": n, "read_e2e": 100, "completion_" + source: n} {
		if len(r.times[key]) != want {
			t.Fatalf("invalid sample count %s=%d expected %d", key, len(r.times[key]), want)
		}
	}
	for _, key := range []string{"received", "redelivered", "nack", "publish_failed", "publish_claim", "publish_confirmed", "publish_retry", "build_failed", "repeated_queues", "http_error", "queues", "wake_duplicate"} {
		r.counts[key] += 0
	}
	if r.counts["http_error"] != 0 || after.overdue != 0 {
		t.Fatal("incomplete load")
	}
	durations := map[string]latency{}
	for k, samples := range r.times {
		durations[k] = summarize(samples)
	}
	summary := map[string]any{
		"mode": mode, "go": runtime.Version(), "os": runtime.GOOS, "mysql": version, "cities": n,
		"max_connections": before.pool.MaxOpenConnections, "redis": false,
		"counts": r.counts, "latency": durations,
		"pool_waits":   after.pool.WaitCount - before.pool.WaitCount,
		"pool_wait_ms": float64((after.pool.WaitDuration - before.pool.WaitDuration).Microseconds()) / 1000,
		"row_waits":    after.lockWaits - before.lockWaits, "row_wait_ms": after.lockMS - before.lockMS,
		"oldest_unsent_ms_before_worker": queued.oldestUnsentMS, "overdue_after_worker": after.overdue,
		"orders_reconciled": n, "read_requests": 100, "unique_builds": n, "uncompleted": n - len(r.times["completion_"+source]),
		"peak_pool_in_use":  r.peak,
		"publish_window_ms": float64(r.publishWindow.Microseconds()) / 1000,
	}
	line, err := json.Marshal(summary)
	must(t, err)
	t.Logf("BASELINE %s", line)
}
