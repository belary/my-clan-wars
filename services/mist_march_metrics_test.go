package services

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/internal/health"
)

type arrivalRecorder struct {
	mu        sync.Mutex
	counts    map[string]int
	durations map[string][]time.Duration
	samples   []MarchSample
}

func recordArrivals(s *GameService) *arrivalRecorder {
	o := &arrivalRecorder{counts: map[string]int{}, durations: map[string][]time.Duration{}}
	s.Observer = o
	return o
}

func (o *arrivalRecorder) Count(k string) { o.mu.Lock(); defer o.mu.Unlock(); o.counts[k]++ }
func (o *arrivalRecorder) Duration(k string, d time.Duration) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.durations[k] = append(o.durations[k], d)
}
func (*arrivalRecorder) Scanned(context.Context, *sql.Conn, []QueueID) {}
func (o *arrivalRecorder) ObserveMarch(v MarchSample) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.samples = append(o.samples, v)
}

// Called only after all workers have returned. Reconcile against independent
// tables, never against the number of deliveries, scanner hits or HTTP replies.
func (o *arrivalRecorder) verify(t *testing.T, f *fixture, n int) {
	t.Helper()
	seen := map[int64]bool{}
	for _, v := range o.samples {
		if v.Outcome != "committed" {
			continue
		}
		if v.End.IsZero() || v.Start.IsZero() {
			t.Fatal("missing interval", v)
		}
		if seen[v.Event] || v.World != f.world || scalar(t, f.s.DB, `SELECT COUNT(*) FROM world_event e JOIN battle_report b ON b.world_id=e.world_id AND b.march_id=e.subject_id
 WHERE e.id=? AND e.world_id=? AND e.event_type=3 AND e.status=1 AND e.subject_id=? AND b.attacker_city_id=? AND b.defender_city_id=? AND b.battle_at=?`, v.Event, v.World, v.March, v.Attacker, v.Defender, v.Due) != 1 {
			t.Fatal("duplicate or unmatched sample", v)
		}
		seen[v.Event] = true
		var names []string
		for _, stage := range v.Stages {
			if stage.Elapsed < 0 {
				t.Fatal(stage)
			}
			names = append(names, stage.Name)
		}
		if !slices.Equal(names, []string{"connection", "begin", "world_lock", "city_lock_1", "city_lock_2", "heads", "verify", "compute", "write", "derive", "invalidate", "clock_check", "commit"}) {
			t.Fatal(names)
		}
	}
	var total, attempts int
	for _, source := range []string{"consumer", "scan", "catchup", "manual", "other"} {
		count := o.counts["march_result_"+source+"_committed"]
		if count != len(o.durations["march_tx_"+source+"_committed"]) || count != len(o.durations["march_stage_"+source+"_committed_commit"]) {
			t.Fatal("wrong successful duration count", source)
		}
		total += count
		attempts += o.counts["march_attempt_"+source]
	}
	if len(o.samples) != attempts || total != n || len(seen) != n || scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event WHERE event_type=3 AND status=1") != int64(n) || scalar(t, f.s.DB, "SELECT COUNT(*) FROM battle_report") != int64(n) {
		t.Fatal("sample/arrival/report mismatch", o.counts, seen, n)
	}
	t.Logf("attempts=%d confirmed=%d unique=%d counts=%v", attempts, total, len(seen), o.counts)
}

func TestMySQLMarchHC02Lock(t *testing.T) {
	f, from, to, _, r, w := marchBattleFixture(t)
	ctx, db := t.Context(), f.s.DB
	if from.City >= to.City {
		t.Fatal("attacker must be locked first")
	}
	o := recordArrivals(f.s)
	f.clock.Store(r.Preview.Arrival.Unix())
	// Save a stale candidate as if another worker finished its single-city
	// probe just before the winner acquired both locks.
	_, err := f.s.processScopedHead(ctx, f.world, to.City, w.Event, 0, "consumer")
	var stale *pairedHead
	if !errors.As(err, &stale) {
		t.Fatal(err)
	}
	// Exercise real time calibration for this deliberately overdue event.
	if time.Now().After(r.Preview.Arrival.Add(time.Minute)) {
		f.s.Now = time.Now
		f.s.CheckUTC = (&health.Clock{}).Check
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var blocker int64
	if err = tx.QueryRowContext(ctx, "SELECT PS_CURRENT_THREAD_ID() FROM city WHERE id=? FOR UPDATE", from.City).Scan(&blocker); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- f.s.HandleWake(ctx, w) }()
	// Check the blocking thread and schema instead of assuming a sleep
	// happened to coincide with the query.
	deadline := time.Now().Add(5 * time.Second)
	for scalar(t, db, `SELECT COUNT(*) FROM performance_schema.data_lock_waits w JOIN performance_schema.data_locks l
 ON l.ENGINE=w.ENGINE AND l.ENGINE_LOCK_ID=w.REQUESTING_ENGINE_LOCK_ID
 WHERE w.BLOCKING_THREAD_ID=? AND l.OBJECT_SCHEMA=DATABASE() AND l.OBJECT_NAME='city'`, blocker) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no matching InnoDB wait")
		}
		time.Sleep(5 * time.Millisecond)
	}
	const hold = 80 * time.Millisecond
	time.Sleep(hold)
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	returned := time.Now()
	if _, err = f.s.marchPrerequisite(ctx, f.world, stale.event, "consumer", 0); err != nil {
		t.Fatal(err)
	}
	if err = f.s.HandleWake(ctx, w); err != nil {
		t.Fatal(err)
	}
	o.verify(t, f, 1)
	v := o.samples[0]
	if v.Outcome != "committed" || v.Source != "consumer" || !slices.Equal(o.durations["march_probe_consumer"], []time.Duration{v.Probe}) || v.Stages[3].Elapsed < hold || v.End.After(returned) || o.counts["head_duplicate_consumer"] != 1 || o.counts["march_result_consumer_duplicate"] != 1 {
		t.Fatal("wrong wait, sample or duplicate count", v, o.counts)
	}
	if !v.Due.Equal(r.Preview.Arrival) || v.ClockValid != (f.s.CheckUTC != nil) || v.ClockValid && !slices.Equal(o.durations["march_completion_consumer"], []time.Duration{v.End.Sub(v.Due)}) {
		t.Fatal("not timed at commit return", v)
	}
	t.Logf("confirmed InnoDB city lock held for additional %v, probe=%s validated=%t stages=%v", hold, v.Probe, v.ClockValid, v.Stages)
}

func TestMySQLMarchHC02Dependencies(t *testing.T) {
	hcDependencies(t, true)
}

func TestMySQLMarchHC02Replay(t *testing.T) {
	var ref []hcSnapshot
	for _, enabled := range []bool{false, true} {
		f, a, b, _, r, w := marchBattleFixture(t)
		c := addMarchAttacker(t, f, b.City, 4)
		r2, w2 := hcSend(t, f, c, b.City, 4, "second")
		var o *arrivalRecorder
		if enabled {
			o = recordArrivals(f.s)
		}
		read := func() hcSnapshot { return hcRead(t, f, map[int64]int64{a.City: 0, b.City: 0, c.City: 4}) }
		start := read()
		f.clock.Store(r.Preview.Arrival.Unix())
		hcReplay(t, f, []Wake{w2, w}, true)
		battle := read()
		f.clock.Store(r.Preview.ExpectedReturn.Unix())
		hcReplay(t, f, []Wake{hcEvent(t, f, r.MarchID, 4), hcEvent(t, f, r2.MarchID, 4), w, w2}, true)
		end := read()
		if !enabled {
			ref = []hcSnapshot{start, battle, end}
			continue
		}
		o.verify(t, f, 2)
		for i, got := range []hcSnapshot{start, battle, end} {
			hcCompare(t, ref[i], got)
		}
		for _, v := range o.samples {
			if v.ClockValid || len(o.durations["march_completion_"+v.Source]) > 0 {
				t.Fatal("simulated time reported as wall latency")
			}
		}
	}
}

// Wrap only the disposable fixture pool. Both cases run all writes on
// MySQL. The application sees the same transport error in both cases.
type arrivalConnector struct {
	driver.Connector
	persisted bool
}
type arrivalConnection struct {
	driver.Conn
	persisted bool
}
type arrivalCommit struct {
	driver.Tx
	persisted bool
}

func (c arrivalConnector) Connect(ctx context.Context) (driver.Conn, error) {
	raw, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return arrivalConnection{raw, c.persisted}, nil
}
func (c arrivalConnection) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return arrivalCommit{tx, c.persisted}, nil
}
func (tx arrivalCommit) Commit() error {
	finish := tx.Tx.Rollback
	if tx.persisted {
		finish = tx.Tx.Commit
	}
	if err := finish(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}

func TestMySQLMarchHC02Commit(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted=%t", persisted), func(t *testing.T) {
			f, a, b, _, r, w := marchBattleFixture(t)
			ctx, db := t.Context(), f.s.DB
			f.clock.Store(r.Preview.Arrival.Unix())
			cfg, err := mysql.ParseDSN(os.Getenv("SLG_TEST_DSN"))
			if err != nil {
				t.Fatal(err)
			}
			if err = db.QueryRow("SELECT DATABASE()").Scan(&cfg.DBName); err != nil {
				t.Fatal(err)
			}
			cfg.ParseTime = true
			cfg.Loc = time.UTC
			raw, err := mysql.NewConnector(cfg)
			if err != nil {
				t.Fatal(err)
			}
			pool := sql.OpenDB(arrivalConnector{raw, persisted})
			defer pool.Close()
			o := recordArrivals(f.s)
			faulty := &GameService{DB: pool, Now: f.s.Now, MaxCatchup: f.s.MaxCatchup, Observer: o}
			read := func() hcSnapshot { return hcRead(t, f, map[int64]int64{a.City: 0, b.City: 0}) }
			before := read()
			if err = faulty.HandleWake(ctx, w); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatal(err)
			}
			if len(o.samples) != 1 || o.samples[0].Outcome != "commit_unknown" || len(o.durations["march_tx_consumer_committed"]) != 0 || o.counts["event_committed"] != 0 {
				t.Fatal(o.samples, o.counts)
			}
			after := read()
			discovered := time.Now().UTC()
			v := o.samples[0]
			commit := v.Stages[len(v.Stages)-1]
			if commit.Name != "commit" {
				t.Fatal("missing commit phase", v)
			}
			t.Logf("unknown commit: start=%s return=%s reconciled=%s reports=%d", v.End.Add(-commit.Elapsed).Format(time.RFC3339Nano), v.End.Format(time.RFC3339Nano), discovered.Format(time.RFC3339Nano), len(after.Rows["reports"]))
			if persisted {
				if len(after.Rows["reports"]) != 1 {
					t.Fatal("missing committed battle")
				}
				if err = f.s.HandleWake(ctx, w); err != nil {
					t.Fatal(err)
				}
				hcCompare(t, after, read())
				if o.counts["head_duplicate_consumer"] != 1 || len(o.samples) != 1 {
					t.Fatal("lost reply counted as fresh commit")
				}
				return
			}
			hcCompare(t, before, after)
			o.verify(t, f, 0)
			if err = f.s.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			if err = f.s.HandleWake(ctx, w); err != nil {
				t.Fatal(err)
			}
			o.verify(t, f, 1)
			if o.counts["march_result_scan_committed"] != 1 || o.counts["head_idle_scan"] == 0 || o.counts["head_duplicate_consumer"] != 1 {
				t.Fatal(o.counts)
			}
		})
	}
}

func TestMySQLMarchHC02Errors(t *testing.T) {
	f, a, b, _, r, w := marchBattleFixture(t)
	db, ctx := f.s.DB, t.Context()
	db.SetMaxOpenConns(1)
	f.clock.Store(r.Preview.Arrival.Unix())
	o := recordArrivals(f.s)
	for _, tc := range []struct {
		number  int
		outcome string
	}{{1205, "lock_timeout"}, {1213, "deadlock"}, {1644, "failed"}} {
		exec(t, db, fmt.Sprintf("CREATE TRIGGER hc02 BEFORE INSERT ON battle_report FOR EACH ROW SIGNAL SQLSTATE '45000' SET MYSQL_ERRNO=%d,MESSAGE_TEXT='HC02'", tc.number))
		err := f.s.HandleWake(ctx, w)
		exec(t, db, "DROP TRIGGER hc02")
		var me *mysql.MySQLError
		if !errors.As(err, &me) || int(me.Number) != tc.number || o.counts["march_result_consumer_"+tc.outcome] != 1 {
			t.Fatal(err, o.counts)
		}
		o.verify(t, f, 0)
	}
	if scalar(t, db, "SELECT retry_count FROM world_event WHERE id=?", w.Event) != 1 {
		t.Fatal("wrong retry metadata")
	}
	f.clock.Add(2)
	// The source fixture has insufficient clay and iron. A rejected
	// command must not erase the earlier arrival's independent commit.
	if _, err := f.s.Build(ctx, a.World, a.Player, a.City, SiteCommand{2, "crop", 1}, "hc02-catchup"); !errors.Is(err, ErrFunds) {
		t.Fatal("expected insufficient resources after catch-up", err)
	}
	o.verify(t, f, 1)
	if o.counts["march_retry_catchup"] != 1 || o.counts["march_result_catchup_committed"] != 1 || o.samples[len(o.samples)-1].Defender != b.City {
		t.Fatal(o.samples)
	}
}

func TestMarchHC02Labels(t *testing.T) {
	if marchSource("march") != "catchup" || marchSource("player-7788") != "other" {
		t.Fatal("unbounded label")
	}
	s := &GameService{PlayWorld: 1, CheckUTC: (&health.Clock{}).Check}
	o := recordArrivals(s)
	m := s.startMarch(1, event{}, "scan", 0)
	m.stop("committed")
	m.publish(o, nil)
	if len(o.durations["march_completion_scan"]) != 0 {
		t.Fatal("accelerated world in latency histogram")
	}
	s.PlayWorld = 0
	due := time.Now().UTC().Add(-time.Second)
	for _, outcome := range []string{"commit_unknown", "duplicate", "committed"} {
		m = s.startMarch(1, event{Due: due}, "scan", 0)
		m.stop(outcome)
		m.publish(o, nil)
	}
	if !slices.Equal(o.durations["march_completion_scan"], []time.Duration{m.sample.End.Sub(due)}) {
		t.Fatal(o.durations)
	}
}
