package baseline

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"my-clan-wars/config"
	"my-clan-wars/services"
	"my-clan-wars/worker"
)

// Group discoveries by timer round. Repeated visits in later rounds are separate.
type scanRecorder struct {
	*recorder
	start      time.Time
	roundSeen  map[int64]map[services.QueueID]bool
	duplicates int
	covered    time.Duration
}

func (r *scanRecorder) Scanned(ctx context.Context, c *sql.Conn, ids []services.QueueID) {
	elapsed := time.Since(r.start)
	r.recorder.Scanned(ctx, c, ids)
	if len(ids) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	round := int64(elapsed / time.Second)
	if r.roundSeen[round] == nil {
		r.roundSeen[round] = map[services.QueueID]bool{}
	}
	for _, id := range ids {
		if r.roundSeen[round][id] {
			r.duplicates++
		}
		r.roundSeen[round][id] = true
	}
	r.covered = max(r.covered, elapsed)
}

// The 36 real-time runs take several minutes. Use only the disposable DB
// created by pending. Restore the five tables affected by natural completion.
func TestScanMatrix(t *testing.T) {
	if os.Getenv("SLG_TEST_SCAN_MATRIX") != "1" {
		t.Skip("set SLG_TEST_SCAN_MATRIX=1 for the 36-run comparison")
	}
	redisCfg := scanRedis(t)
	for _, size := range []int{32, 1000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			d := pending(t, size, time.Now())
			db := d.game.DB
			tables := []string{"city_mist_stock", "city_building", "resource_ledger", "world_event", "game_order"}
			for _, table := range tables {
				_, err := db.Exec("CREATE TABLE baseline_" + table + " AS SELECT * FROM " + table)
				must(t, err)
			}
			for trial := 1; trial <= 3; trial++ {
				for _, n := range []int{1, 2, 4} {
					for _, enabled := range []bool{false, true} {
						for _, table := range tables {
							_, err := db.Exec("DELETE FROM " + table)
							must(t, err)
							_, err = db.Exec("INSERT INTO " + table + " SELECT * FROM baseline_" + table)
							must(t, err)
						}
						cfg := config.Config{DSN: d.dsn, ScanPage: 64, ScanWorkers: 2, ScanEvents: 64}
						if enabled {
							cfg.Redis = redisCfg
							cfg.Redis.Environment = "test-" + rand.Text()
						}
						must(t, cfg.ValidateWorker())
						ctx, cancel := context.WithCancel(t.Context())
						var wg sync.WaitGroup
						before := db.Stats()
						r := &scanRecorder{recorder: newRecorder(), roundSeen: map[int64]map[services.QueueID]bool{}, start: time.Now()}
						// Each trial starts exactly at the fixture's due second, then advances 1:1.
						d.game.Now = func() time.Time { return d.cities[0].order.FinishAt.Add(time.Since(r.start)) }
						d.game.Observer = r
						for range n {
							wg.Go(func() { worker.Run(ctx, d.game, cfg) })
						}
						deadline := r.start.Add(45 * time.Second)
						for r.count("event_precommit") < int64(size) && time.Now().Before(deadline) {
							time.Sleep(10 * time.Millisecond)
						}
						// Let the last page finish, including the cursor receipt and idle competitors.
						time.Sleep(200 * time.Millisecond)
						cancel()
						wg.Wait()
						after := db.Stats()
						must(t, r.scanError)
						lag := r.times["completion_scan"]
						if len(lag) != size || len(r.seen) != size || (enabled && (r.duplicates > 0 || r.count("redis_scan_fallback") > 0 || r.count("redis_scan_completed") != int64((size+63)/64))) {
							t.Fatalf("size=%d n=%d coordinated=%t completed=%d seen=%d counters=%v", size, n, enabled, len(lag), len(r.seen), r.counts)
						}
						d.reconcile(t)
						latency := summarize(lag)
						t.Logf("MATRIX size=%d workers=%d enabled=%t trial=%d examined=%d discovered=%d duplicates=%d revisit=%d coverage_ms=%d oldest_ms=%d p95_ms=%.2f p99_ms=%.2f wait_us=%d", size, n, enabled, trial, r.count("rows_examined"), r.count("queues"), r.duplicates, r.count("repeated_queues")-int64(r.duplicates), r.covered.Milliseconds(), slices.Max(lag).Milliseconds(), latency.P95, latency.P99, (after.WaitDuration - before.WaitDuration).Microseconds())
					}
				}
			}
		})
	}
}
