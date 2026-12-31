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
	"my-clan-wars/services"
)

func TestG13Browser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	start := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)
	var clock atomic.Int64
	clock.Store(start.Unix())
	game, _ := migratedGame(t)
	game.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	game.CityActors = true
	ctx, db := t.Context(), game.DB
	world, err := game.CreateMistSeasonWorld(ctx, "browser-season", 42, os.DirFS("../../docs/design"),
		services.MistSeasonConfig{DurationHours: 72, Rates: [3]int{10, 12, 16}})
	must(t, err)
	must(t, game.SetTrainingIntake(ctx, world, true))
	_, err = db.Exec("UPDATE game_world SET march_enabled=1 WHERE id=?", world)
	must(t, err)
	type login struct {
		City  string `json:"city"`
		Token string `json:"token"`
	}
	var players []login
	handlers := map[string]http.Handler{}
	var fallback http.Handler
	for i := range 4 {
		name := fmt.Sprintf("season-%d", i+1)
		player, err := game.CreateDevPlayer(ctx, name)
		must(t, err)
		city, err := game.JoinMist(ctx, world, player, faction(t, game, world), name)
		must(t, err)
		tx, err := db.BeginTx(ctx, nil)
		must(t, err)
		defer tx.Rollback()
		_, err = tx.Exec(`INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,IF(b.code='rally',30,21),1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
 WHERE w.id=? AND b.code IN ('rally','residence')`, city.CityID, world)
		must(t, err)
		if i == 3 {
			_, err = tx.Exec(`INSERT INTO city_troop(city_id,troop_type_id,quantity)
 SELECT ?,t.id,5 FROM cfg_troop t JOIN world_player wp ON wp.faction_id=t.faction_id AND wp.ruleset_id=t.ruleset_id
 WHERE wp.id=? AND t.code='obs_shield'`, city.CityID, city.WorldPlayerID)
			must(t, err)
		}
		stock, err := models.LoadMist(ctx, tx, city.CityID)
		must(t, err)
		state, err := citystate.Derive(ctx, tx, city.CityID, stock)
		must(t, err)
		must(t, tx.QueryRow("SELECT read_rev FROM city_mist_stock WHERE city_id=?", city.CityID).Scan(&state.Revision))
		must(t, state.Save(ctx, tx, city.CityID, true))
		must(t, tx.Commit())
		token := fmt.Sprintf("local-g13-browser-fixture-token-%d", i+1)
		handler := controllers.InitController(game, token, player)
		if fallback == nil {
			fallback = handler
		}
		handlers["Bearer "+token] = handler
		players = append(players, login{fmt.Sprint(city.CityID), token})
	}
	t.Chdir("../..")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler := handlers[r.Header.Get("Authorization")]
		if r.URL.Path == "/__g13_clock" && r.Method == http.MethodPost && handler != nil {
			at, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
			if err != nil || at < clock.Load() || at > start.Add(96*time.Hour).Unix() {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			clock.Store(at)
			if err := game.Tick(r.Context()); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if err := game.CloseDueMistSeasons(r.Context()); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if handler == nil {
			handler = fallback
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	data, err := json.Marshal(players)
	must(t, err)
	deadline, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	out, err := exec.CommandContext(deadline, "node", "scripts/check-g13.js", server.URL, fmt.Sprint(world), string(data)).CombinedOutput()
	if err != nil {
		t.Fatalf("Chrome: %v %s", err, out)
	}
	t.Log(string(out))
}
