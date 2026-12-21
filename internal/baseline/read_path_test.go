package baseline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"my-clan-wars/controllers"
	"my-clan-wars/internal/health"
	"my-clan-wars/internal/sqlstats"
)

func TestCityReadCost(t *testing.T) {
	t.Setenv("SLG_SQL_STATS", "1")
	d := newDataset(t, 2, time.Now().UTC().Truncate(time.Second).Add(-10*time.Second))
	_, err := d.build(t.Context(), 0)
	must(t, err)
	g := d.game
	g.Now = time.Now
	clock := &health.Clock{}
	g.CheckUTC = clock.Check
	g.DB.SetMaxOpenConns(6)
	state := &health.State{Probe: health.DatabaseWithClock(g.DB, clock)}
	actor := d.cities[0]
	token, row := testCredential(actor.player, time.Now().Add(time.Hour))
	file := filepath.Join(t.TempDir(), "identities")
	must(t, os.WriteFile(file, []byte(row), 0600))
	api, err := controllers.DeploymentAPI(g, file)
	must(t, err)
	var output bytes.Buffer
	router := sqlstats.HTTP(controllers.DatabaseBoundary(state.Wrap(api), 6, 5*time.Second), slog.New(slog.NewJSONHandler(&output, nil)))
	path := fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, actor.city)
	request := func(suffix string, status int) (int, int64) {
		output.Reset()
		req := httptest.NewRequest("GET", path+suffix, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if suffix == "" && status == 200 && (!bytes.Contains(w.Body.Bytes(), []byte(`"active_order":{`)) || bytes.Contains(w.Body.Bytes(), []byte(`"orders":`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"read_rev":"2"`))) {
			t.Fatal("incorrect current city contract")
		}
		if w.Code != status || bytes.Contains(output.Bytes(), []byte(token)) || bytes.Contains(output.Bytes(), []byte(path)) {
			t.Fatalf("unexpected response or unsafe log: status=%d", w.Code)
		}
		var stats struct {
			Selects int
			Elapsed int64 `json:"elapsed_us"`
			Calls   []sqlstats.Call
			Reason  string
		}
		must(t, json.Unmarshal(output.Bytes(), &stats))
		if len(stats.Calls) != stats.Selects || (status == 200 && (stats.Selects < 2 || stats.Calls[0].Stage != "ready" || stats.Calls[1].Stage != "identity")) || (status == 503 && stats.Reason != "not_ready") {
			t.Fatal(output.String())
		}
		return stats.Selects, stats.Elapsed
	}
	for _, tc := range []struct {
		suffix string
		want   int
	}{{"", 3}, {"/guide", 5}} {
		cold, _ := request(tc.suffix, 200)
		t.Logf("cold %s: %s", tc.suffix, output.String())
		if tc.suffix == "" && cold != 3 {
			t.Fatal("cold city loaded extra details", cold)
		}
		before := g.DB.Stats()
		var times []time.Duration
		for i := 0; i < 100; i++ {
			count, micros := request(tc.suffix, 200)
			if count != tc.want {
				t.Fatalf("unexpected count %d: %s", count, output.String())
			}
			times = append(times, time.Duration(micros)*time.Microsecond)
		}
		after := g.DB.Stats()
		t.Logf("city%s cold=%d warm=%d latency=%+v waits=%d wait_us=%d", tc.suffix, cold, tc.want, summarize(times), after.WaitCount-before.WaitCount, (after.WaitDuration - before.WaitDuration).Microseconds())
	}
	state.Draining.Store(true)
	if n, _ := request("", 503); n != 0 {
		t.Fatal("drained request reached database")
	}
}
