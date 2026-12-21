package baseline

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/controllers"
	"my-clan-wars/internal/citycache"
)

func (d *cacheTrial) rotate(t *testing.T, identity string) {
	before := d.cfg.Generation
	d.cfg.Generation = fmt.Sprintf("%x", sha256.Sum256([]byte(before)))[:32]
	d.cfg.Identity = identity
	a, e := citycache.New(d.cfg.Binding, d.server.Address, d.server.Admin, true)
	must(t, e)
	t.Cleanup(func() { a.Close() })
	must(t, a.Enable(t.Context(), d.game.DB, before))
	c, e := citycache.New(d.cfg.Binding, d.server.Address, d.server.Password, false)
	must(t, e)
	t.Cleanup(func() { c.Close() })
	d.game.CityCache, d.admin = c, a
}

func TestCityCachePermissions(t *testing.T) {
	d := newTrial(t, 2)
	ctx, db := t.Context(), d.game.DB
	h, c := d.local(t, true)
	d.sample(t, c)
	d.get(t, h, d.token, 200, 1)
	d.get(t, h, d.expired, 401, 0)
	d.get(t, h, d.other, 403, 0)
	for _, header := range []string{"Authorization", "X-Player-ID", "X-World-Player-ID"} {
		req := httptest.NewRequest("GET", d.path(0), nil)
		req.Header.Set("Authorization", "Bearer "+d.token)
		req.Header.Add(header, "attack")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 400 && w.Code != 401 {
			t.Fatal("header accepted", header)
		}
	}
	old, e := os.ReadFile(d.file)
	must(t, e)
	for _, raw := range []string{"broken", strings.Split(string(old), "\n")[1] + "\n"} {
		must(t, os.WriteFile(d.file, []byte(raw), 0600))
		d.get(t, h, d.token, 503, 0)
		ready := httptest.NewRecorder()
		h.ServeHTTP(ready, httptest.NewRequest("GET", "/readyz", nil))
		if ready.Code != 503 {
			t.Fatal("stale identity still ready")
		}
	}
	// Revoke while every old entry point is drained, then open a fresh generation.
	c.State.Draining.Store(true)
	must(t, d.admin.Disable(ctx, db))
	newToken, newRow := testCredential(d.cities[0].player, time.Now().Add(time.Hour))
	must(t, os.WriteFile(d.file, []byte(newRow), 0600))
	d.rotate(t, fmt.Sprintf("%x", sha256.Sum256([]byte(newRow))))
	d.get(t, h, d.token, 503, 0)
	h, c = d.local(t, true)
	d.sample(t, c)
	d.get(t, h, d.token, 401, 0)
	d.get(t, h, newToken, 200, 1)
	// The same principal also owns a city in a second, uncached world.
	g := d.game
	w, e := g.CreateMistWorld(ctx, "second", 42, os.DirFS("../../docs/design"))
	must(t, e)
	joined, e := g.JoinMist(ctx, w, d.cities[0].player, faction(t, g, w), "second")
	must(t, e)
	otherWorld := func(handler http.Handler, want int) {
		req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/worlds/%d/cities/%d", w, joined.CityID), nil)
		req.Header.Set("Authorization", "Bearer "+newToken)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("cross-world: %d", out.Code)
		}
	}
	otherWorld(h, 200)
	// A world membership change must only affect that world.
	must(t, d.admin.Disable(ctx, db))
	_, e = db.Exec("UPDATE world_player SET status=2 WHERE id=?", d.cities[0].member)
	must(t, e)
	d.rotate(t, d.cfg.Identity)
	h, c = d.local(t, true)
	d.sample(t, c)
	d.get(t, h, newToken, 403, 0)
	otherWorld(h, 200)
	// Player disable is global. Close the active generation before changing it.
	must(t, d.admin.Disable(ctx, db))
	_, e = db.Exec("UPDATE player SET status=2 WHERE id=?", d.cities[0].player)
	must(t, e)
	d.rotate(t, d.cfg.Identity)
	h, c = d.local(t, true)
	d.sample(t, c)
	d.get(t, h, newToken, 401, 0)
	otherWorld(h, 401)
}

func TestCityCacheRecovery(t *testing.T) {
	d := newTrial(t, 2)
	ctx, db := t.Context(), d.game.DB
	h, c := d.local(t, true)
	d.sample(t, c)
	d.get(t, h, d.token, 200, 1)
	old := d.game.CityCache
	c.State.Draining.Store(true)
	d.get(t, h, d.token, 503, 0)
	c.State.Draining.Store(false)
	must(t, d.admin.Disable(ctx, db))
	// Even during the previous clock sample old clients cannot read READY.
	if _, _, e := old.Read(ctx, d.cities[0].city, d.cities[0].player); e == nil {
		t.Fatal("closed gate read")
	}
	d.game.CityCache = nil
	o, e := d.build(ctx, 0)
	must(t, e)
	if o.ID <= 0 {
		t.Fatal("DB_ONLY unavailable")
	}
	plain, e := controllers.DeploymentAPI(d.game, d.file)
	must(t, e)
	d.get(t, plain, d.token, 200, 2)
	d.rotate(t, d.cfg.Identity)
	h, c = d.local(t, true)
	d.sample(t, c)
	if n := d.get(t, h, d.token, 200, 2); n != 4 {
		t.Fatal("not lazy", n)
	}
	if n := d.get(t, h, d.token, 200, 2); n != 0 {
		t.Fatal("no new hit", n)
	}
	// Alter one value while preserving the header, then verify repair by misses.
	keys, e := redis.Strings(d.server.Root.Do("KEYS", "*:g"+d.cfg.Generation+":c*"))
	must(t, e)
	if len(keys) != 1 {
		t.Fatal("unexpected keys", keys)
	}
	_, e = d.server.Root.Do("APPEND", keys[0], "bad")
	must(t, e)
	if n := d.get(t, h, d.token, 200, 2); n != 3 {
		t.Fatal("corrupt hit", n)
	}
	if n := d.get(t, h, d.token, 200, 2); n != 4 {
		t.Fatal("not repaired", n)
	}
	if d.admin.Retire(ctx, db, d.server) == nil {
		t.Fatal("retired live child")
	}
	d.server.Stop()
	if n := d.get(t, h, d.token, 200, 2); n != 3 {
		t.Fatal("Redis outage", n)
	}
	if e = d.admin.Disable(ctx, db); e == nil {
		t.Fatal("unconfirmed close")
	}
	if _, e = d.build(ctx, 1); e == nil {
		t.Fatal("write not guarded")
	}
	d.server.Restart(t)
	if e = d.admin.Disable(ctx, db); e == nil {
		t.Fatal("new process accepted as old")
	}
	must(t, d.admin.Retire(ctx, db, d.server))
	o2, e := d.build(ctx, 1)
	must(t, e)
	d.cities[0].order, d.cities[1].order = o, o2
	d.cfg.RunID = d.server.RunID
	d.rotate(t, d.cfg.Identity)
	h, c = d.local(t, true)
	d.sample(t, c)
	if n := d.get(t, h, d.token, 200, 2); n != 4 {
		t.Fatal("unexpected old generation")
	}
	// Final offline reconciliation advances the fixture by five minutes.
	d.game.CheckUTC = nil
	d.finish(t)
}

func TestCityCacheBackpressure(t *testing.T) {
	d := newTrial(t, 2)
	_, clock := d.local(t, true)
	entered, release := make(chan struct{}), make(chan struct{})
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-release; w.WriteHeader(200) })
	h, e := controllers.CityBoundary(next, d.game, d.file, clock, true, 2, time.Second)
	must(t, e)
	call := func() int {
		req := httptest.NewRequest("GET", d.path(0), nil)
		req.Header.Set("Authorization", "Bearer "+d.token)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res.Code
	}
	done := make(chan int, 1)
	go func() { done <- call() }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("no cold fallback")
	}
	for range 6 {
		if call() != 503 {
			t.Fatal("cold fallback unbounded")
		}
	}
	close(release)
	if <-done != 200 {
		t.Fatal("in-flight request lost")
	}
}

func TestCityCacheGlobalHead(t *testing.T) {
	d := newTrial(t, 2)
	h, c := d.local(t, true)
	d.sample(t, c)
	d.get(t, h, d.token, 200, 1)
	must(t, d.admin.Disable(t.Context(), d.game.DB))
	_, err := d.game.DB.Exec(`INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority,retry_after,status)
 VALUES(?,0,2,1,987654320,UTC_TIMESTAMP()-INTERVAL 3 SECOND,20,UTC_TIMESTAMP(),2)`, d.world)
	must(t, err)
	d.rotate(t, d.cfg.Identity)
	h, c = d.local(t, true)
	d.sample(t, c)
	d.get(t, h, d.token, 200, 1)
	out, hit, _ := d.game.CachedCity(t.Context(), d.cities[0].player, d.cities[0].city, time.Now())
	if !hit || !out.PendingEvents || out.Projection.NextEvent == nil || !out.EstimatedAt.Equal(*out.Projection.NextEvent) {
		t.Fatal("global head ignored")
	}
}
