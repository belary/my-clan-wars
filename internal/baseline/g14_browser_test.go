package baseline

import (
	"context"
	"database/sql"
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

func marketBrowserBuildings(t *testing.T, db *sql.DB, world, city int64, capital bool) {
	t.Helper()
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	must(t, err)
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,IF(b.code='market',19,21),IF(b.code='market',2,1) FROM cfg_building b
 JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND (b.code='market' OR ? AND b.code='residence')`, city, world, capital)
	must(t, err)
	stock, err := models.LoadMist(ctx, tx, city)
	must(t, err)
	state, err := citystate.Derive(ctx, tx, city, stock)
	must(t, err)
	must(t, tx.QueryRow("SELECT read_rev FROM city_mist_stock WHERE city_id=?", city).Scan(&state.Revision))
	must(t, state.Save(ctx, tx, city, false))
	must(t, tx.Commit())
}

func TestG14Browser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	ctx := t.Context()
	start := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)
	var clock atomic.Int64
	clock.Store(start.Unix())
	game, _ := migratedGame(t)
	game.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	game.CityActors = true
	world, err := game.CreateMistSeasonWorld(ctx, "market-browser", 42, os.DirFS("../../docs/design"),
		services.MistSeasonConfig{DurationHours: 36, Rates: [3]int{10, 12, 16}})
	must(t, err)
	db := game.DB
	obsidian := faction(t, game, world)
	var forest int64
	must(t, db.QueryRow("SELECT id FROM cfg_faction WHERE code='forest' AND ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?)", world).Scan(&forest))
	type login struct {
		City  string `json:"city"`
		Token string `json:"token"`
	}
	var players []login
	var homes []services.TrainingTarget
	handlers := map[string]http.Handler{}
	var fallback http.Handler
	for i := range 4 {
		name := fmt.Sprintf("market-%d", i+1)
		player, err := game.CreateDevPlayer(ctx, name)
		must(t, err)
		factionID := obsidian
		if i >= 2 {
			factionID = forest
		}
		out, err := game.JoinMist(ctx, world, player, factionID, name)
		must(t, err)
		marketBrowserBuildings(t, db, world, out.CityID, true)
		homes = append(homes, services.TrainingTarget{World: world, Player: player, City: out.CityID})
		token := fmt.Sprintf("local-g14-browser-fixture-token-%d", i+1)
		handler := controllers.InitController(game, token, player)
		if fallback == nil {
			fallback = handler
		}
		handlers["Bearer "+token] = handler
		players = append(players, login{fmt.Sprint(out.CityID), token})
	}
	for i := 0; i < 4; i += 2 {
		a, b := homes[i], homes[i+1]
		offer, err := game.ChangeAlliance(ctx, a, services.AllianceCommand{Request: "browser-alliance", Action: "create", Peer: b.City,
			Name: fmt.Sprint("Market Alliance ", i), Tag: fmt.Sprint("MKT", i)})
		must(t, err)
		_, err = game.ChangeAlliance(ctx, b, services.AllianceCommand{Request: "browser-join-alliance", Action: "accept", Peer: a.City, Alliance: offer.Alliance})
		must(t, err)
	}
	clock.Add(24 * 3600)
	home := homes[0]
	guide, err := game.MistGuide(ctx, world, home.Player, home.City)
	must(t, err)
	var branch int64
	for _, cell := range guide.Cells {
		if !cell.Foundable {
			continue
		}
		trip, err := game.StartSettlement(ctx, home, "browser-new-branch", cell.X, cell.Y)
		must(t, err)
		clock.Store(trip.Arrival.Unix())
		must(t, game.Tick(ctx))
		must(t, db.QueryRow("SELECT new_city_id FROM mist_settlement WHERE id=?", trip.ID).Scan(&branch))
		break
	}
	if branch == 0 {
		t.Fatal("no valid branch site")
	}
	t.Chdir("../..")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler := handlers[r.Header.Get("Authorization")]
		if r.URL.Path == "/__g14_clock" && r.Method == http.MethodPost && handler != nil {
			at, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
			if err != nil || at < clock.Load() || at > start.Add(72*time.Hour).Unix() {
				w.WriteHeader(400)
				return
			}
			clock.Store(at)
			if err := game.Tick(r.Context()); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			if err := game.CloseDueMistSeasons(r.Context()); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(204)
			return
		}
		if handler == nil {
			handler = fallback
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	raw, err := json.Marshal(players)
	must(t, err)
	deadline, cancel := context.WithTimeout(ctx, 110*time.Second)
	defer cancel()
	out, err := exec.CommandContext(deadline, "node", "scripts/check-g14.js", server.URL, fmt.Sprint(world), string(raw), fmt.Sprint(branch)).CombinedOutput()
	if err != nil {
		t.Fatalf("Chrome: %v %s", err, out)
	}
	t.Log(string(out))
}
