package baseline

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"my-clan-wars/controllers"
	"my-clan-wars/internal/citycache"
	"my-clan-wars/internal/health"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/internal/testredis"
)

type cacheTrial struct {
	*dataset
	server                      *testredis.Server
	admin                       *citycache.Client
	cfg                         citycache.File
	file, token, other, expired string
}

func newTrial(t *testing.T, n int) *cacheTrial {
	t.Helper()
	t.Setenv("SLG_SQL_STATS", "1")
	return bindTrial(t, newDataset(t, n, time.Now().UTC().Add(-10*time.Minute).Truncate(time.Second)))
}

func bindTrial(t *testing.T, d *dataset) *cacheTrial {
	t.Helper()
	t.Setenv("SLG_SQL_STATS", "1")
	r := testredis.Start(t)
	a, row := testCredential(d.cities[0].player, time.Now().Add(time.Hour))
	other, row2 := testCredential(d.cities[1].player, time.Now().Add(time.Hour))
	expired, row3 := testCredential(d.cities[0].player, time.Now().Add(-time.Minute))
	raw := []byte(row + row2 + row3)
	path := filepath.Join(t.TempDir(), "allow")
	must(t, os.WriteFile(path, raw, 0600))
	var rule int64
	var published time.Time
	must(t, d.game.DB.QueryRow("SELECT r.id,r.published_at FROM cfg_ruleset r JOIN game_world w ON w.ruleset_id=r.id WHERE w.id=?", d.world).Scan(&rule, &published))
	var gen [16]byte
	rand.Read(gen[:])
	b := citycache.Binding{World: d.world, Dataset: "local", Generation: fmt.Sprintf("%x", gen), Identity: fmt.Sprintf("%x", sha256.Sum256(raw)), RunID: r.RunID, Rule: citycache.Revision(rule, published)}
	admin, err := citycache.New(b, r.Address, r.Admin, true)
	must(t, err)
	t.Cleanup(func() { admin.Close() })
	must(t, admin.Enable(t.Context(), d.game.DB, ""))
	c, err := citycache.New(b, r.Address, r.Password, false)
	must(t, err)
	t.Cleanup(func() { c.Close() })
	d.game.CityCache = c
	return &cacheTrial{d, r, admin, citycache.File{Binding: b, Address: r.Address, DriftMS: 3, Fast: true}, path, a, other, expired}
}

func (d *cacheTrial) path(i int) string {
	return fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, d.cities[i].city)
}

func (d *cacheTrial) local(t *testing.T, fast bool) (http.Handler, *health.CityClock) {
	g := d.game
	g.Now = time.Now
	clock := &health.Clock{}
	g.CheckUTC = clock.Check
	state := &health.State{Clock: clock, Probe: health.DatabaseWithClock(g.DB, clock)}
	sampler := &health.CityClock{State: state, Drift: 3 * time.Millisecond}
	api, err := controllers.DeploymentAPI(g, d.file)
	must(t, err)
	handler, err := controllers.CityBoundary(controllers.DatabaseBoundary(state.Wrap(api), 6, time.Second), g, d.file, sampler, fast, 6, time.Second)
	must(t, err)
	return handler, sampler
}

func (d *cacheTrial) get(t *testing.T, h http.Handler, token string, status int, rev int64) int {
	t.Helper()
	ctx, st := sqlstats.Start(t.Context())
	req := httptest.NewRequestWithContext(ctx, "GET", d.path(0), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != status || status == 200 && !bytes.Contains(res.Body.Bytes(), []byte(fmt.Sprintf(`"read_rev":"%d"`, rev))) {
		t.Fatalf("status=%d rev=%d response=%.160s", res.Code, rev, res.Body.String())
	}
	if len(st.Calls) != st.Selects {
		t.Fatal("write on read")
	}
	return st.Selects
}

func (d *cacheTrial) sample(t *testing.T, c *health.CityClock) {
	t.Helper()
	for range 40 {
		if c.Sample(t.Context(), d.game.DB, d.cfg.Binding) {
			if _, ok := c.Window(time.Now().Unix() + 3600); ok != nil && time.Now().Nanosecond() < 900000000 {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no usable clock")
}

func TestCityCacheHTTP(t *testing.T) {
	d := newTrial(t, 2)
	h, clock := d.local(t, false)
	d.sample(t, clock)
	if n := d.get(t, h, d.token, 200, 1); n != 4 {
		t.Fatalf("cold %d", n)
	}
	if n := d.get(t, h, d.token, 200, 1); n != 3 {
		t.Fatalf("shadow %d", n)
	}
	h, clock = d.local(t, true)
	d.sample(t, clock)
	if n := d.get(t, h, d.token, 200, 1); n != 0 {
		t.Fatalf("hit %d", n)
	}
	_, err := d.build(t.Context(), 0)
	must(t, err)
	a := d.cities[0]
	raw, _, err := d.game.CityCache.Read(t.Context(), a.city, a.player)
	must(t, err)
	if raw != nil {
		t.Fatal("unexpected eager rebuild")
	}
	d.sample(t, clock)
	if n := d.get(t, h, d.token, 200, 2); n != 4 {
		t.Fatalf("rebuild %d", n)
	}
	if n := d.get(t, h, d.token, 200, 2); n != 0 {
		t.Fatalf("updated hit %d", n)
	}
	d.get(t, h, d.other, 403, 0)
	t.Log("HTTP SELECT cold=4 shadow=3 hit=0 after build=4 subsequent=0")
}

func (d *cacheTrial) config(t *testing.T, cfg citycache.File) string {
	data, e := json.Marshal(cfg)
	must(t, e)
	path := filepath.Join(t.TempDir(), "cache.json")
	must(t, os.WriteFile(path, data, 0600))
	return path
}
