package baseline

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"my-clan-wars/controllers"
	"my-clan-wars/services"
)

// One recorder per finite run. Queue IDs are discarded after each fixture.
type recorder struct {
	mu            sync.Mutex
	counts        map[string]int64
	times         map[string][]time.Duration
	seen          map[services.QueueID]bool
	scanError     error
	pool          *sql.DB
	peak          int
	firstClaim    time.Time
	publishWindow time.Duration
}

func newRecorder() *recorder {
	return &recorder{counts: map[string]int64{}, times: map[string][]time.Duration{}, seen: map[services.QueueID]bool{}}
}
func (r *recorder) Count(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.counts[name]++
	if name == "publish_claim" && r.firstClaim.IsZero() {
		r.firstClaim = time.Now()
	}
	if name == "publish_confirmed" && !r.firstClaim.IsZero() {
		r.publishWindow = time.Since(r.firstClaim)
	}
}
func (r *recorder) Duration(name string, d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pool != nil {
		r.peak = max(r.peak, r.pool.Stats().InUse)
	}
	r.times[name] = append(r.times[name], d)
}

func (r *recorder) Scanned(ctx context.Context, c *sql.Conn, ids []services.QueueID) {
	// Look up the just-finished SELECT on this same session. No global digest
	// resets, and no need to change MySQL instrumentation settings.
	var examined, sent int64
	err := c.QueryRowContext(ctx, `SELECT ROWS_EXAMINED,ROWS_SENT
        FROM performance_schema.events_statements_history
        WHERE THREAD_ID=PS_CURRENT_THREAD_ID() AND EVENT_NAME IN ('statement/com/Execute','statement/sql/select')
        ORDER BY EVENT_ID DESC LIMIT 1`).Scan(&examined, &sent)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.scanError = err
	} else if sent != int64(len(ids)) {
		r.scanError = fmt.Errorf("last scan sent %d rows, observed %d", sent, len(ids))
	} else {
		r.counts["rows_examined"] += examined
	}
	r.counts["scans"]++
	r.counts["queues"] += int64(len(ids))
	for _, id := range ids {
		if r.seen[id] {
			r.counts["repeated_queues"]++
		}
		r.seen[id] = true
	}
}

type dbSample struct {
	pool                    sql.DBStats
	lockWaits, lockMS       int64
	overdue, oldestUnsentMS int64
}

func (d *dataset) snapshot(t *testing.T) dbSample {
	t.Helper()
	g := d.game
	p := dbSample{pool: g.DB.Stats()}
	// Instance-wide counters. Run capacity measurements on an idle dedicated MySQL.
	must(t, g.DB.QueryRowContext(t.Context(), `SELECT
          (SELECT VARIABLE_VALUE FROM performance_schema.global_status WHERE VARIABLE_NAME='Innodb_row_lock_waits'),
          (SELECT VARIABLE_VALUE FROM performance_schema.global_status WHERE VARIABLE_NAME='Innodb_row_lock_time')`).Scan(&p.lockWaits, &p.lockMS))
	must(t, g.DB.QueryRowContext(t.Context(), `SELECT
          COUNT(IF(due_at<=UTC_TIMESTAMP(3),1,NULL)),
          COALESCE(MAX(IF(published_at IS NULL,TIMESTAMPDIFF(MICROSECOND,created_at,UTC_TIMESTAMP(3)),0)),0) DIV 1000
          FROM world_event WHERE world_id=? AND status=0`, d.world).Scan(&p.overdue, &p.oldestUnsentMS))
	return p
}

type latency struct {
	N   int     `json:"n"`
	P95 float64 `json:"p95_ms"`
	P99 float64 `json:"p99_ms"`
}

func summarize(samples []time.Duration) latency {
	n := len(samples)
	if n == 0 {
		return latency{}
	}
	a := slices.Clone(samples)
	slices.Sort(a)
	percentile := func(p int) float64 { return float64(a[(n*p+99)/100-1].Microseconds()) / 1000 }
	return latency{n, percentile(95), percentile(99)}
}

func TestMetricSources(t *testing.T) {
	start := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	d := newDataset(t, 3, start)
	g := d.game
	r := newRecorder()
	g.Observer = r
	for i := range d.cities {
		_, err := d.build(t.Context(), i)
		must(t, err)
	}
	_, err := d.build(t.Context(), 0)
	must(t, err)
	g.Now = func() time.Time { return start.Add(152 * time.Second) }
	ctx := t.Context()
	var wake services.Wake
	must(t, g.DB.QueryRowContext(ctx, "SELECT world_id,city_id,id FROM world_event WHERE city_id=?", d.cities[0].city).Scan(&wake.World, &wake.City, &wake.Event))
	must(t, g.HandleWake(ctx, wake))
	must(t, g.HandleWake(ctx, wake))
	s := d.cities[1]
	_, err = g.Build(ctx, d.world, s.player, s.city, services.SiteCommand{Slot: 5, Code: "clay", TargetLevel: 1}, "next")
	must(t, err)
	// Keep the last queue visible across two scans, then let it finish.
	_, err = g.DB.ExecContext(ctx, "UPDATE world_event SET retry_after=? WHERE city_id=?", g.Now().Add(time.Minute), d.cities[2].city)
	must(t, err)
	if err = g.Tick(ctx); err == nil {
		t.Fatal("expected backoff")
	}
	g.Now = func() time.Time { return start.Add(213 * time.Second) }
	must(t, g.Tick(ctx))
	must(t, r.scanError)
	if r.counts["scans"] != 4 || r.counts["queues"] != 2 || r.counts["repeated_queues"] != 1 || r.counts["rows_examined"] < 2 ||
		r.counts["wake_duplicate"] != 1 || r.counts["replay"] != 1 {
		t.Fatalf("unexpected counters: %v", r.counts)
	}
	for _, source := range []string{"catchup", "scan", "consumer"} {
		if len(r.times["completion_"+source]) != 1 {
			t.Fatal(r.times)
		}
	}
	t.Log(r.counts)
}

func TestContendedMetrics(t *testing.T) {
	start := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	d := newDataset(t, 1, start)
	g, s := d.game, d.cities[0]
	r := newRecorder()
	g.Observer = r
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	before := d.snapshot(t)
	// Hold a real city row until we see a blocked transaction in this fixture.
	tx, err := g.DB.BeginTx(ctx, nil)
	must(t, err)
	defer tx.Rollback()
	var id int64
	must(t, tx.QueryRowContext(ctx, "SELECT id FROM city WHERE id=? FOR UPDATE", s.city).Scan(&id))
	done := make(chan error, 1)
	go func() { _, err := d.build(ctx, 0); done <- err }()
	for {
		var waiting int
		must(t, g.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM performance_schema.data_lock_waits w
          JOIN performance_schema.data_locks l ON l.ENGINE_LOCK_ID=w.REQUESTING_ENGINE_LOCK_ID AND l.ENGINE=w.ENGINE
          WHERE l.OBJECT_SCHEMA=DATABASE() AND l.OBJECT_NAME='city'`).Scan(&waiting))
		if waiting > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	must(t, tx.Rollback())
	must(t, <-done)
	after := d.snapshot(t)
	if after.lockWaits <= before.lockWaits {
		t.Fatal("lock wait not recorded")
	}

	const token = "temporary-test-token"
	handler := controllers.InitController(g, token, s.player)
	request := httptest.NewRequestWithContext(ctx, "GET", fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, s.city), nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	g.DB.SetMaxOpenConns(1)
	held, err := g.DB.Conn(ctx)
	must(t, err)
	finished := make(chan struct{})
	go func() { defer close(finished); handler.ServeHTTP(response, request) }()
	for g.DB.Stats().WaitCount == after.pool.WaitCount && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	must(t, held.Close())
	<-finished
	if response.Code != http.StatusOK || g.DB.Stats().WaitDuration <= after.pool.WaitDuration ||
		len(r.times["http_GET /api/v1/worlds/:world/cities/:city"]) != 1 {
		t.Fatal(response.Code, g.DB.Stats(), r.times)
	}
}

func TestPercentile(t *testing.T) {
	a := make([]time.Duration, 100)
	for i := range a {
		a[i] = time.Duration(100-i) * time.Millisecond
	}
	if got := summarize(a); got != (latency{100, 95, 99}) || a[0] != 100*time.Millisecond {
		t.Fatal(got)
	}
}
