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
	"my-clan-wars/models"
	"my-clan-wars/services"
)

func TestCityRaidBrowser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires Chrome and Playwright")
	}
	now := time.Now().UTC().Truncate(time.Second)
	d := trainingDatasetAt(t, 2, now.Add(-23*time.Hour))
	a, b := d.cities[0], d.cities[1]
	game, ctx := d.game, t.Context()
	game.CityActors = true
	var clock atomic.Int64
	clock.Store(now.Unix())
	game.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	run := func(query string, args ...any) {
		_, err := game.DB.Exec(query, args...)
		must(t, err)
	}
	run("UPDATE game_world SET march_enabled=1 WHERE id=?", d.world)
	// Keep the attacker in protection for two hours after the defender expires.
	run(`UPDATE resource_ledger SET effective_at=effective_at+INTERVAL 2 HOUR
      WHERE city_id=? AND source_type=3 AND source_id=? AND resource_type=1 AND line_no=1`, a.city, a.city)
	run(`UPDATE city_mist_stock SET wood=350000000,clay=350000000,iron=350000000,crop=350000000
      WHERE city_id IN (?,?)`, a.city, b.city)
	var tile int64
	must(t, game.DB.QueryRow(`SELECT t.id FROM map_tile t JOIN city s ON s.id=? JOIN map_tile a ON a.id=s.tile_id
     WHERE t.world_id=s.world_id AND t.can_found_city=1 AND POW(CAST(t.x AS SIGNED)-a.x*1.0,2)+POW(CAST(t.y AS SIGNED)-a.y*1.0,2)=25
     AND ABS(CAST(t.y AS SIGNED)-a.y*1.0)<=4 AND NOT EXISTS(SELECT 1 FROM city c WHERE c.tile_id=t.id) ORDER BY t.id LIMIT 1`, a.city).Scan(&tile))
	run("UPDATE city SET tile_id=? WHERE id=?", tile, b.city)

	var trained time.Time
	for i, site := range d.cities {
		tgt := services.TrainingTarget{World: d.world, Player: site.player, City: site.city}
		n := []int64{6, 2}[i]
		q, err := game.TrainingPreview(ctx, tgt, "obs_shield", n)
		must(t, err)
		r, err := game.Train(ctx, tgt, services.TrainingCommand{Request: "city-raid-train", Code: "obs_shield", Quantity: n, Version: q.Version})
		must(t, err)
		if r.Order.Finish.After(trained) {
			trained = r.Order.Finish
		}
	}
	clock.Store(trained.Unix())
	must(t, game.Tick(ctx))
	for i, build := range []services.SiteCommand{{Slot: 20, Code: "hide", TargetLevel: 1}, {Slot: 40, Code: "wall", TargetLevel: 1}} {
		r, err := game.Build(ctx, d.world, b.player, b.city, build, fmt.Sprintf("city-raid-defense-%d", i))
		must(t, err)
		clock.Store(r.FinishAt.Unix())
		must(t, game.Tick(ctx))
	}

	type browserCity struct {
		ID int64 `json:"id,string"`
		X  int   `json:"x"`
		Y  int   `json:"y"`
	}
	var cities []browserCity
	for _, site := range d.cities {
		seat := browserCity{ID: site.city}
		must(t, game.DB.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", site.city).Scan(&seat.X, &seat.Y))
		cities = append(cities, seat)
	}

	t.Chdir("../..")
	const attackToken = "test-city-raid-attacker-only"
	const defendToken = "test-city-raid-defender-only"
	attacker := controllers.InitController(game, attackToken, a.player)
	defender := controllers.InitController(game, defendToken, b.player)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if r.Method == http.MethodPost && r.URL.Path == "/__raid-clock" && auth == "Bearer "+attackToken {
			sec, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
			if err != nil || sec < clock.Load() {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			at := time.Unix(sec, 0).UTC()
			if r.URL.Query().Get("battle") == "1" {
				// Fix only the test warehouse input at the logical arrival second.
				_, err = game.DB.Exec(`UPDATE city_mist_stock SET wood=280000000,clay=240000000,iron=220000000,crop=204000000,
                   wood_carry=0,clay_carry=0,iron_carry=0,crop_carry=0,settled_at=? WHERE city_id=?`, at, b.city)
			}
			clock.Store(sec)
			if err == nil {
				err = game.Tick(r.Context())
			}
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if auth == "Bearer "+defendToken {
			defender.ServeHTTP(w, r)
			return
		}
		attacker.ServeHTTP(w, r)
	}))
	defer server.Close()
	raw, err := json.Marshal(cities)
	must(t, err)
	timeout, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(timeout, "node", "scripts/check-city-raid.js", server.URL, fmt.Sprint(d.world), string(raw), fmt.Sprint(now.Add(2*time.Hour).Unix())).CombinedOutput()
	if err != nil {
		t.Fatalf("city raid browser: %v\n%s", err, out)
	}
	t.Log(string(out))

	var defense int
	must(t, game.DB.QueryRow("SELECT combat_log->>'$.Defense' FROM battle_report WHERE report_type=2 AND defender_city_id=?", b.city).Scan(&defense))
	if defense != 96 { // floor(2 × 42 × 1.03) + 10
		t.Fatalf("defense including the level-one wall = %d", defense)
	}
	// Reconcile both ledger entries by resource with the browser's report.
	for _, row := range []struct {
		city   int64
		reason int
		sign   int64
	}{{b.city, 3, -1}, {a.city, 4, 1}} {
		var got models.Goods
		must(t, game.DB.QueryRow(`SELECT COALESCE(SUM(IF(resource_type=1,delta,0)),0),COALESCE(SUM(IF(resource_type=6,delta,0)),0),
         COALESCE(SUM(IF(resource_type=3,delta,0)),0),COALESCE(SUM(IF(resource_type=4,delta,0)),0)
         FROM resource_ledger l JOIN world_event e ON e.id=l.source_id AND e.world_id=l.world_id
         JOIN army_march m ON m.id=e.subject_id AND m.world_id=e.world_id
         WHERE l.city_id=? AND l.source_type=2 AND l.reason=? AND m.march_type=2`, row.city, row.reason).Scan(&got.Wood, &got.Clay, &got.Iron, &got.Crop))
		u := row.sign * models.Unit
		if got != (models.Goods{Wood: 40 * u, Clay: 20 * u, Iron: 10 * u, Crop: 2 * u}) {
			t.Fatalf("city %d reason %d: %v", row.city, row.reason, got)
		}
	}
}
