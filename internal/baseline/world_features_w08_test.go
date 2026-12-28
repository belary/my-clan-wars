package baseline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"my-clan-wars/controllers"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

type worldFeatureMode struct {
	name          string
	notices, book bool
}

var worldFeatureModes = []worldFeatureMode{
	{"off", false, false},
	{"notices", true, false},
	{"book", false, true},
	{"both", true, true},
}

func worldFeatureAPI(t *testing.T, d *dataset, file string, mode worldFeatureMode) http.Handler {
	t.Helper()
	d.game.WorldNotices = nil
	if mode.notices {
		reader, err := services.NewNoticeReader(d.game.DB, bytes.Repeat([]byte{1}, 32))
		must(t, err)
		d.game.WorldNotices = reader
	}
	d.game.EncyclopediaEnabled = mode.book
	api, err := controllers.DeploymentAPI(d.game, file)
	must(t, err)
	return controllers.DatabaseBoundary(api, 6, 5*time.Second)
}

func worldFeatureIdentities(t *testing.T, d *dataset) (string, []string) {
	t.Helper()
	var registry strings.Builder
	var tokens []string
	for _, city := range d.cities {
		token, line := testCredential(city.player, time.Now().Add(time.Hour))
		registry.WriteString(line)
		tokens = append(tokens, token)
	}
	file := filepath.Join(t.TempDir(), "identities")
	must(t, os.WriteFile(file, []byte(registry.String()), 0600))
	return file, tokens
}

func worldFeatureRequest(api http.Handler, method, path, token string, body []byte) (*httptest.ResponseRecorder, *sqlstats.Request, time.Duration) {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	ctx, stats := sqlstats.Start(req.Context())
	response := httptest.NewRecorder()
	start := time.Now()
	api.ServeHTTP(response, req.WithContext(ctx))
	return response, stats, time.Since(start)
}

func worldFeatureCity(d *dataset, city sample) string {
	return fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, city.city)
}

func getWorldFeatureCursor(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var envelope struct {
		Data struct{ Notices services.NoticePage }
	}
	must(t, json.Unmarshal(response.Body.Bytes(), &envelope))
	if envelope.Data.Notices.Cursor == "" {
		t.Fatal("missing notice cursor")
	}
	return envelope.Data.Notices.Cursor
}

type worldFeatureSQL struct {
	Statements, Examined, Sent, Affected uint64
}

func worldFeatureSQLSince(t *testing.T, d *dataset, since uint64, statements int) []worldFeatureSQL {
	t.Helper()
	// Prepared executions have row counters in history_long but no digest.
	// Samples are serial, so each request repeats the same statement sequence.
	rows, err := d.game.DB.QueryContext(t.Context(), fmt.Sprintf(`SELECT MOD(position-1,%d) AS slot,
 COUNT(*),SUM(ROWS_EXAMINED),SUM(ROWS_SENT),SUM(ROWS_AFFECTED) FROM (
 SELECT ROW_NUMBER() OVER (ORDER BY TIMER_START) AS position, ROWS_EXAMINED,ROWS_SENT,ROWS_AFFECTED
 FROM performance_schema.events_statements_history_long WHERE CURRENT_SCHEMA=DATABASE() AND TIMER_START>%d
 AND (EVENT_NAME='statement/com/Execute' OR (EVENT_NAME='statement/sql/select' AND SQL_TEXT NOT LIKE '%%performance_schema%%'))
 ) execution GROUP BY slot ORDER BY slot`, max(statements, 1), since))
	must(t, err)
	defer rows.Close()
	var observed []worldFeatureSQL
	for rows.Next() {
		var slot int
		var v worldFeatureSQL
		must(t, rows.Scan(&slot, &v.Statements, &v.Examined, &v.Sent, &v.Affected))
		observed = append(observed, v)
	}
	must(t, rows.Err())
	return observed
}

func TestWorldFeaturesReadCost(t *testing.T) {
	if os.Getenv("SLG_W08") != "1" {
		t.Skip("set SLG_W08=1 with independent MySQL and statement history enabled")
	}
	t.Setenv("SLG_SQL_STATS", "1")
	d := newDataset(t, 45, time.Now().UTC().Truncate(time.Second).Add(-5*time.Minute))
	d.game.DB.SetMaxOpenConns(6)
	var historyEnabled string
	must(t, d.game.DB.QueryRow("SELECT ENABLED FROM performance_schema.setup_consumers WHERE NAME='events_statements_history_long'").Scan(&historyEnabled))
	if historyEnabled != "YES" {
		t.Fatal("isolated MySQL must enable performance_schema.events_statements_history_long")
	}
	file, tokens := worldFeatureIdentities(t, d)
	brief := fmt.Sprintf("/api/v1/worlds/%d/brief", d.world)
	book := worldFeatureCity(d, d.cities[0]) + "/encyclopedia"
	// An already-due event must still be present after the new GETs.
	_, err := d.build(t.Context(), 0)
	must(t, err)
	d.game.Now = time.Now
	beforeState := testdb.WorldFeatureState(t, d.game.DB)
	off := worldFeatureAPI(t, d, file, worldFeatureModes[0])
	on := worldFeatureAPI(t, d, file, worldFeatureModes[3])
	req := func(api http.Handler, path string, want int) (*httptest.ResponseRecorder, *sqlstats.Request, time.Duration) {
		t.Helper()
		response, stats, elapsed := worldFeatureRequest(api, http.MethodGet, path, tokens[0], nil)
		if response.Code != want {
			t.Fatalf("unexpected status %d for feature read, want %d: %s", response.Code, want, response.Body)
		}
		return response, stats, elapsed
	}
	history, _, _ := req(on, brief, 200)
	firstPage, _, _ := req(on, brief+"?after=self", 200)
	idle := brief + "?after=" + getWorldFeatureCursor(t, history)
	more := brief + "?after=" + getWorldFeatureCursor(t, firstPage)
	noticeQueries := []string{"identity", "world", "membership", "upper", "list"}
	for _, tc := range []struct {
		name, path string
		api        http.Handler
		status     int
		queries    []string
	}{
		{"disabled-notice", brief, off, 404, nil},
		{"disabled-book", book, off, 404, nil},
		{"history", brief, on, 200, noticeQueries},
		{"idle-delta", idle, on, 200, noticeQueries},
		{"delta-first-page", brief + "?after=self", on, 200, noticeQueries},
		{"delta-fixed-upper", more, on, 200, []string{"identity", "world", "membership", "list"}},
		{"supplement", book, on, 200, []string{"identity", "city/world/rules", "buildings", "troops"}},
	} {
		const count = 120
		var samples []time.Duration
		byQuery := make([][]time.Duration, len(tc.queries))
		// Warm each shape, including the prepared statement path.
		req(tc.api, tc.path, tc.status)
		var since uint64
		must(t, d.game.DB.QueryRow("SELECT COALESCE(MAX(TIMER_END),0) FROM performance_schema.events_statements_history_long WHERE CURRENT_SCHEMA=DATABASE()").Scan(&since))
		poolBefore := d.game.DB.Stats()
		for i := 0; i < count; i++ {
			_, stats, elapsed := req(tc.api, tc.path, tc.status)
			if stats.Selects != len(tc.queries) || len(stats.Calls) != len(tc.queries) {
				t.Fatalf("%s unexpected SQL: %+v", tc.name, stats.Calls)
			}
			for j, call := range stats.Calls {
				if call.Op != "SELECT" || call.Failed {
					t.Fatalf("%s unexpected SQL: %+v", tc.name, call)
				}
				byQuery[j] = append(byQuery[j], time.Duration(call.Micros)*time.Microsecond)
			}
			if len(tc.queries) > 0 && stats.Calls[0].Stage != "identity" {
				t.Fatal("the first read must authenticate the identity")
			}
			samples = append(samples, elapsed)
		}
		poolAfter := d.game.DB.Stats()
		observed := worldFeatureSQLSince(t, d, since, len(tc.queries))
		if len(observed) != len(tc.queries) {
			t.Fatalf("%s SQL history mismatch: %+v", tc.name, observed)
		}
		t.Logf("W08 read %s latency=%+v selects=%d waits=%d wait_us=%d",
			tc.name, summarize(samples), len(tc.queries), poolAfter.WaitCount-poolBefore.WaitCount,
			(poolAfter.WaitDuration - poolBefore.WaitDuration).Microseconds())
		for i, statement := range observed {
			if statement.Statements != count || statement.Affected != 0 {
				t.Fatalf("%s %s SQL history mismatch: %+v", tc.name, tc.queries[i], statement)
			}
			t.Logf("W08 SQL %s %s latency=%+v examined/req=%.2f sent/req=%.2f", tc.name, tc.queries[i], summarize(byQuery[i]), float64(statement.Examined)/count, float64(statement.Sent)/count)
		}
	}

	// Hold the exact world, stock and queue rows ordinary writes coordinate
	// on. A locking read would not complete while these locks are held.
	tx, err := d.game.DB.BeginTx(t.Context(), nil)
	must(t, err)
	defer tx.Rollback()
	for _, q := range []struct {
		sql string
		id  int64
	}{
		{"SELECT id FROM game_world WHERE id=? FOR UPDATE", d.world},
		{"SELECT city_id FROM city_mist_stock WHERE city_id=? FOR UPDATE", d.cities[0].city},
		{"SELECT id FROM world_event WHERE city_id=? AND status=0 FOR UPDATE", d.cities[0].city},
	} {
		var locked int64
		must(t, tx.QueryRowContext(t.Context(), q.sql, q.id).Scan(&locked))
	}
	// Put the gameplay clock after the due second while the row stays pending.
	d.game.Now = func() time.Time { return time.Now().Add(time.Hour) }
	for _, path := range []string{brief, book} {
		_, _, elapsed := req(on, path, 200)
		t.Logf("W08 feature under held write locks: %s", elapsed)
	}
	must(t, tx.Rollback())
	if beforeState != testdb.WorldFeatureState(t, d.game.DB) {
		t.Fatal("feature reads changed gameplay state")
	}
}

type worldFeaturePair struct {
	Read, Write, Replay, IdleAfter latency
	Waits                          int64
	WaitMicros                     int64
}

func TestWorldFeaturesMixedCost(t *testing.T) {
	if os.Getenv("SLG_W08") != "1" {
		t.Skip("set SLG_W08=1 with independent MySQL for paired W08 measurements")
	}
	const rounds = 6 // one warm-up and five retained pairs
	const builds = 12
	start := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	d := newDataset(t, rounds*len(worldFeatureModes)*builds, start)
	db := d.game.DB
	db.SetMaxOpenConns(6)
	d.game.Now = func() time.Time { return start }
	file, tokens := worldFeatureIdentities(t, d)
	apis := make([]http.Handler, len(worldFeatureModes))
	for i, mode := range worldFeatureModes {
		apis[i] = worldFeatureAPI(t, d, file, mode)
	}
	brief := fmt.Sprintf("/api/v1/worlds/%d/brief", d.world)
	probeCity := worldFeatureCity(d, d.cities[0])
	probeBook := probeCity + "/encyclopedia"
	get := func(api http.Handler, path, token string) time.Duration {
		t.Helper()
		res, _, elapsed := worldFeatureRequest(api, http.MethodGet, path, token, nil)
		if res.Code != 200 {
			t.Fatalf("unexpected read %d: %s", res.Code, res.Body)
		}
		return elapsed
	}
	// Spacing is deliberately compressed to 20 summaries/s and ~2 book
	// reads/s across simulated sessions. The browser separately checks cadence.
	extras := func(api http.Handler, mode worldFeatureMode, quit <-chan struct{}, done chan<- error) {
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		cursor := ""
		for i := 0; ; i++ {
			select {
			case <-quit:
				done <- nil
				return
			case <-ticker.C:
			}
			var paths []string
			if mode.notices {
				path := brief
				if cursor != "" {
					path += "?after=" + cursor
				}
				paths = append(paths, path)
			}
			if mode.book && i%10 == 0 {
				paths = append(paths, probeBook)
			}
			for _, path := range paths {
				res, _, _ := worldFeatureRequest(api, http.MethodGet, path, tokens[0], nil)
				if res.Code != 200 {
					done <- fmt.Errorf("mixed feature GET: unexpected %d", res.Code)
					return
				}
				if strings.HasPrefix(path, brief) && cursor == "" {
					var next struct {
						Data struct{ Notices services.NoticePage }
					}
					if err := json.Unmarshal(res.Body.Bytes(), &next); err != nil || next.Data.Notices.Cursor == "" {
						done <- fmt.Errorf("mixed feature GET: invalid cursor")
						return
					}
					cursor = next.Data.Notices.Cursor
				}
			}
		}
	}
	results := make([][]worldFeaturePair, rounds)
	var firstOrder models.Order
	next := 0
	for round := 0; round < rounds; round++ {
		results[round] = make([]worldFeaturePair, len(apis))
		for shift := 0; shift < len(apis); shift++ {
			mode := (round + shift) % len(apis)
			api := apis[mode]
			poolBefore := db.Stats()
			var reads, writes, replay, idle []time.Duration
			quit, done := make(chan struct{}), make(chan error, 1)
			go extras(api, worldFeatureModes[mode], quit, done)
			var stop sync.Once
			finish := func() { stop.Do(func() { close(quit) }) }
			t.Cleanup(finish)
			for j := 0; j < builds; j++ {
				s := &d.cities[next]
				city, token := worldFeatureCity(d, *s), tokens[next]
				next++
				body, err := json.Marshal(map[string]any{"slot": 2, "code": "crop", "target_level": 1, "request_id": s.request})
				must(t, err)
				for k := 0; k < 6; k++ {
					reads = append(reads, get(api, probeCity, tokens[0]))
				}
				post := func() (models.Order, time.Duration) {
					res, _, elapsed := worldFeatureRequest(api, http.MethodPost, city+"/buildings", token, body)
					if res.Code != 200 {
						t.Fatalf("unexpected build %d: %s", res.Code, res.Body)
					}
					var payload struct{ Data models.Order }
					must(t, json.Unmarshal(res.Body.Bytes(), &payload))
					return payload.Data, elapsed
				}
				order, elapsed := post()
				writes = append(writes, elapsed)
				s.order = order
				if order.ID == 0 || order.TargetLevel != 1 || order.FinishAt.Sub(order.StartAt) != 150*time.Second {
					t.Fatal("unexpected order", order)
				}
				if firstOrder.ID == 0 {
					firstOrder = order
				}
				if order.StartAt != firstOrder.StartAt || order.FinishAt != firstOrder.FinishAt || order.Status != firstOrder.Status {
					t.Fatal("order result differs from first mode", order)
				}
				cached, elapsed := post()
				replay = append(replay, elapsed)
				if cached != order {
					t.Fatal("replay differs", order, cached)
				}
				// Keep the feature stream running long enough to overlap normal
				// requests without turning this into a capacity benchmark.
				time.Sleep(55 * time.Millisecond)
			}
			finish()
			must(t, <-done)
			for i := 0; i < 72; i++ {
				idle = append(idle, get(api, probeCity, tokens[0]))
			}
			after := db.Stats()
			result := worldFeaturePair{summarize(reads), summarize(writes), summarize(replay), summarize(idle), after.WaitCount - poolBefore.WaitCount, (after.WaitDuration - poolBefore.WaitDuration).Microseconds()}
			results[round][mode] = result
			t.Logf("W08 mixed round=%d mode=%s result=%+v", round, worldFeatureModes[mode].name, result)
		}
	}
	d.game.Now = func() time.Time { return firstOrder.FinishAt }
	for range d.cities {
		var pending int
		must(t, db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM world_event WHERE world_id=? AND status=0", d.world).Scan(&pending))
		if pending == 0 {
			break
		}
		must(t, d.game.Tick(t.Context()))
	}
	d.reconcile(t)

	metrics := []struct {
		name string
		p95  func(worldFeaturePair) float64
	}{
		{"city", func(p worldFeaturePair) float64 { return p.Read.P95 }},
		{"build", func(p worldFeaturePair) float64 { return p.Write.P95 }},
		{"replay", func(p worldFeaturePair) float64 { return p.Replay.P95 }},
	}
	for mode := 1; mode < len(apis); mode++ {
		for _, metric := range metrics {
			var deltas []float64
			for round := 1; round < rounds; round++ {
				control := metric.p95(results[round][0])
				deltas = append(deltas, 100*(metric.p95(results[round][mode])/control-1))
			}
			slices.Sort(deltas)
			median := deltas[len(deltas)/2]
			t.Logf("W08 paired %s %s P95 delta percent %.2f; all=%v", worldFeatureModes[mode].name, metric.name, median, deltas)
			if median > 10 {
				t.Errorf("%s %s P95 median regression %.2f%% exceeds the 10%% budget", worldFeatureModes[mode].name, metric.name, median)
			}
		}
	}

}
