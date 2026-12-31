package baseline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"my-clan-wars/controllers"
	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

func TestG10Browser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	start := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	d := newDataset(t, 3, start)
	db, ctx := d.game.DB, t.Context()
	run := func(q string, args ...any) { _, err := db.Exec(q, args...); must(t, err) }
	run("UPDATE game_world SET march_enabled=1,training_enabled=1 WHERE id=?", d.world)
	var clock atomic.Int64
	clock.Store(start.Add(24 * time.Hour).Unix())
	d.game.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	handlers := map[string]http.Handler{}
	cities := make([]map[string]any, 0, 3)
	for i, tc := range []struct{ x, y, quantity int }{{58, 60, 3}, {60, 60, 3}, {60, 58, 5}} {
		p := d.cities[i]
		token := fmt.Sprintf("test-g10-browser-member-%d-only", i)
		handlers["Bearer "+token] = controllers.InitController(d.game, token, p.player)
		cities = append(cities, map[string]any{"id": fmt.Sprint(p.city), "x": tc.x, "y": tc.y, "token": token})
		run("UPDATE map_tile SET can_found_city=1 WHERE world_id=? AND x=? AND y=?", d.world, tc.x, tc.y)
		run("UPDATE city SET tile_id=(SELECT id FROM map_tile WHERE world_id=? AND x=? AND y=?) WHERE id=?", d.world, tc.x, tc.y, p.city)
		run(`INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,30,1
 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='rally' ON DUPLICATE KEY UPDATE level=1`, p.city, d.world)
		run(`INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,?
 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_shield'`, p.city, tc.quantity, d.world)
		func() {
			tx, err := db.BeginTx(ctx, nil)
			must(t, err)
			defer tx.Rollback()
			stock, err := models.LoadMist(ctx, tx, p.city)
			must(t, err)
			state, err := citystate.Derive(ctx, tx, p.city, stock)
			must(t, err)
			must(t, tx.QueryRow("SELECT read_rev FROM city_mist_stock WHERE city_id=?", p.city).Scan(&state.Revision))
			must(t, state.Save(ctx, tx, p.city, true))
			must(t, tx.Commit())
		}()
	}
	t.Chdir("../..")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__g10_clock" && r.Method == http.MethodPost && r.Header.Get("Authorization") == "Bearer test-g10-clock-only" {
			sec, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
			if err != nil || sec < clock.Load() || sec > start.Add(30*time.Hour).Unix() {
				w.WriteHeader(400)
				return
			}
			clock.Store(sec)
			if err = d.game.Tick(r.Context()); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(204)
			return
		}
		h := handlers[r.Header.Get("Authorization")]
		if h == nil {
			h = handlers["Bearer test-g10-browser-member-0-only"]
		}
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	raw, err := json.Marshal(cities)
	must(t, err)
	deadline, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(deadline, "node", "scripts/check-g10.js", srv.URL, fmt.Sprint(d.world), string(raw), strconv.FormatInt(clock.Load(), 10))
	result, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Chrome: %v %s", err, result)
	}
	t.Log(string(result))
}
