package baseline

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"my-clan-wars/controllers"
	"my-clan-wars/services"
)

// Exercise both authenticated pages on real stored outcomes. All adjustments
// are confined to the disposable scenario and the injected game clock.
func TestMarchDisplayBrowser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires Chrome and Playwright")
	}
	for _, kind := range []string{"empty", "defeated", "overflow"} {
		t.Run(kind, func(t *testing.T) {
			d := trainingDatasetAt(t, 2, time.Now().UTC().Truncate(time.Second).Add(-25*time.Hour))
			a, b := d.cities[0], d.cities[1]
			db, ctx := d.game.DB, t.Context()
			now := time.Now().UTC().Truncate(time.Second)
			d.game.Now = func() time.Time { return now }
			for i, actor := range d.cities {
				if i == 1 && kind != "defeated" {
					continue
				}
				target := services.TrainingTarget{World: d.world, Player: actor.player, City: actor.city}
				qty := int64(1 + 2*i)
				q, err := d.game.TrainingPreview(ctx, target, "obs_shield", qty)
				must(t, err)
				_, err = d.game.Train(ctx, target, services.TrainingCommand{Request: "display-training", Code: "obs_shield", Quantity: qty, Version: q.Version})
				must(t, err)
			}
			now = now.Add(time.Minute)
			must(t, d.game.Tick(ctx))
			_, err := db.Exec("UPDATE game_world SET march_enabled=1 WHERE id=?", d.world)
			must(t, err)
			target := services.MarchTarget{World: d.world, Player: a.player, City: a.city}
			selection := services.MarchSelection{Code: "obs_shield", Quantity: 1}
			must(t, db.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", b.city).Scan(&selection.X, &selection.Y))
			q, err := d.game.MarchPreview(ctx, target, selection)
			must(t, err)
			r, err := d.game.March(ctx, target, services.MarchCommand{MarchSelection: selection, Target: b.city, Request: "display-order", Version: q.Version})
			must(t, err)
			now = r.Preview.Arrival
			if kind == "empty" {
				_, err = db.Exec("UPDATE city_mist_stock SET wood=0,clay=0,iron=0,crop=0,settled_at=? WHERE city_id=?", now, b.city)
				must(t, err)
			}
			must(t, d.game.Tick(ctx))
			if kind == "overflow" {
				_, err = db.Exec("UPDATE city_mist_stock SET wood=warehouse_capacity,clay=warehouse_capacity,iron=warehouse_capacity,crop=granary_capacity WHERE city_id=?", a.city)
				must(t, err)
			}
			now = r.Preview.ExpectedReturn
			must(t, d.game.Tick(ctx))
			view, err := d.game.Marches(ctx, target, services.FeedQuery{ID: r.MarchID})
			must(t, err)
			v := view.Items[0]
			if kind == "defeated" && v.Kind != "defeated" || kind != "defeated" && v.Kind != "returned" {
				t.Fatal(kind, v)
			}
			if kind != "defeated" {
				var total int64
				for _, n := range v.Overflow.Array() {
					total += n
				}
				if (kind == "overflow") != (total > 0) {
					t.Fatal(kind, v.Overflow)
				}
			}
			t.Chdir("../..")
			const first = "test-march-display-first-only"
			const second = "test-march-display-second-only"
			attacker := controllers.InitController(d.game, first, a.player)
			defender := controllers.InitController(d.game, second, b.player)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") == "Bearer "+second {
					defender.ServeHTTP(w, req)
					return
				}
				attacker.ServeHTTP(w, req)
			}))
			defer server.Close()
			timeout, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			out, err := exec.CommandContext(timeout, "node", "scripts/check-march-display.js", server.URL, fmt.Sprint(d.world), fmt.Sprint(a.city), fmt.Sprint(b.city), kind).CombinedOutput()
			if err != nil {
				t.Fatalf("%v %s", err, out)
			}
			t.Log(kind, string(out))
		})
	}
}
