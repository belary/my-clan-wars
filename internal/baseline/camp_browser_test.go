package baseline

import (
	"context"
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
	"my-clan-wars/services"
)

func TestCampBrowser(t *testing.T)     { runCampBrowser(t, "attack") }
func TestScoutBrowser(t *testing.T)    { runCampBrowser(t, "scout") }
func TestCampRaidBrowser(t *testing.T) { runCampBrowser(t, "raid") }

func runCampBrowser(t *testing.T, mission string) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome, field-draft assets and Playwright")
	}
	start := time.Now().UTC().Truncate(time.Second)
	d := newDataset(t, 1, start)
	ctx, game, city := t.Context(), d.game, d.cities[0]
	var clock atomic.Int64
	clock.Store(start.Unix())
	game.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	game.CityActors = true
	_, err := game.DB.Exec("UPDATE game_world SET march_enabled=1,training_enabled=1 WHERE id=?", d.world)
	must(t, err)
	advance := func(ctx context.Context, at time.Time) error {
		clock.Store(at.Unix())
		return game.Tick(ctx)
	}
	for i, build := range []services.SiteCommand{
		{Slot: 29, Code: "main", TargetLevel: 2},
		{Slot: 29, Code: "main", TargetLevel: 3},
		{Slot: 30, Code: "rally", TargetLevel: 1},
		{Slot: 19, Code: "barracks", TargetLevel: 1},
	} {
		order, err := game.Build(ctx, d.world, city.player, city.city, build, fmt.Sprintf("camp-setup-%d", i))
		must(t, err)
		must(t, advance(ctx, order.FinishAt))
	}
	tgt := services.TrainingTarget{World: d.world, Player: city.player, City: city.city}
	_, err = game.DB.Exec("UPDATE city_mist_stock SET wood=warehouse_capacity,clay=warehouse_capacity,iron=warehouse_capacity,crop=granary_capacity WHERE city_id=?", city.city)
	must(t, err)
	preview, err := game.TrainingPreview(ctx, tgt, "obs_shield", 6)
	must(t, err)
	batch, err := game.Train(ctx, tgt, services.TrainingCommand{Code: "obs_shield", Quantity: 6, Request: "camp-training", Version: preview.Version})
	must(t, err)
	must(t, advance(ctx, batch.Order.Finish))

	t.Chdir("../..")
	const token = "camp-browser-fixture-token-only"
	api := controllers.InitController(game, token, city.player)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/__g04-clock" && r.Header.Get("Authorization") == "Bearer "+token {
			sec, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
			if err != nil || sec < clock.Load() {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if err = advance(r.Context(), time.Unix(sec, 0)); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		api.ServeHTTP(w, r)
	}))
	defer server.Close()
	timeout, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	run := exec.CommandContext(timeout, "node", "scripts/check-camps.js", server.URL, fmt.Sprint(d.world), fmt.Sprint(city.city), mission)
	out, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("camp browser: %v\n%s", err, out)
	}
	t.Log(string(out))
}
