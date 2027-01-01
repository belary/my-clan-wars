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

func TestG16Browser(t *testing.T) {
	playAllianceSiege(t, "g16")
}

func TestG17Browser(t *testing.T) {
	playAllianceSiege(t, "g17")
}

func TestG18Browser(t *testing.T) {
	t.Run("request", func(t *testing.T) { playAllianceSiege(t, "g18") })
	t.Run("without-aid", func(t *testing.T) { playAllianceSiege(t, "g18-control") })
}

func playAllianceSiege(t *testing.T, scenario string) {
	t.Helper()
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	ctx := t.Context()
	defense := scenario == "g18" || scenario == "g18-control"
	game, _ := migratedGame(t)
	var clock atomic.Int64
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	clock.Store(start.Unix())
	game.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	game.CityActors = true
	world, err := game.CreateMistSeasonWorld(ctx, t.Name(), 42, os.DirFS("../../docs/design"), services.MistSeasonConfig{DurationHours: 72, Rates: [3]int{10, 12, 16}})
	must(t, err)
	must(t, game.SetTrainingIntake(ctx, world, true))
	db := game.DB
	_, err = db.Exec("UPDATE game_world SET march_enabled=1 WHERE id=?", world)
	must(t, err)
	obsidian := faction(t, game, world)
	players := make([]g15Player, 3)
	handlers := make(map[string]http.Handler)
	for i := range players {
		name := fmt.Sprintf("G16-%c", 'A'+i)
		player, err := game.CreateDevPlayer(ctx, name)
		must(t, err)
		city, err := game.JoinMist(ctx, world, player, obsidian, name)
		must(t, err)
		p := g15Player{MarchTarget: services.MarchTarget{World: world, Player: player, City: city.CityID}, ID: fmt.Sprint(city.CityID), Token: fmt.Sprint("g16-local-browser-account-", i)}
		tx, err := db.BeginTx(ctx, nil)
		must(t, err)
		defer tx.Rollback()
		_, err = tx.Exec(`INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,CASE b.code WHEN 'rally' THEN 30 WHEN 'residence' THEN 21 ELSE 22 END,1
 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code IN ('rally','residence','market')`, p.City, world)
		must(t, err)
		_, err = tx.Exec("UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", p.City)
		must(t, err)
		infantry := []int{10, 4, 4}[i]
		if scenario == "g17" && i == 1 || defense && i == 2 {
			infantry += 2
		}
		_, err = tx.Exec(`INSERT INTO city_troop(city_id,troop_type_id,quantity)
 SELECT ?,id,IF(unit_class=1,?,2) FROM cfg_troop WHERE faction_id=? AND unit_class IN (1,3)`, p.City, infantry, obsidian)
		must(t, err)
		must(t, saveG16FixtureCity(ctx, tx, p.City))
		must(t, tx.Commit())
		handlers["Bearer "+p.Token] = controllers.InitController(game, p.Token, player)
		players[i] = p
	}
	t.Chdir("../..")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler := handlers[r.Header.Get("Authorization")]
		switch r.URL.Path {
		case "/__g16_clock":
			at, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
			if r.Method != http.MethodPost || handler == nil || err != nil || at < clock.Load() || at > start.Add(70*time.Hour).Unix() {
				w.WriteHeader(400)
				return
			}
			clock.Store(at)
			if err = game.Tick(r.Context()); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(204)
		case "/__g16_fort":
			if r.Method != http.MethodPost || handler == nil {
				w.WriteHeader(400)
				return
			}
			id, err := seedG16Fort(r.Context(), game, world, players, obsidian, defense)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			fmt.Fprint(w, id)
		default:
			if handler == nil {
				handler = handlers["Bearer "+players[0].Token]
			}
			handler.ServeHTTP(w, r)
		}
	}))
	defer server.Close()
	input, err := json.Marshal(players)
	must(t, err)
	deadline, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	out, err := exec.CommandContext(deadline, "node", "scripts/check-g16.js", server.URL, fmt.Sprint(world), string(input), scenario).CombinedOutput()
	if err != nil {
		t.Fatalf("Chrome: %v %s", err, out)
	}
	t.Log(string(out))
}

func seedG16Fort(ctx context.Context, game *services.GameService, world int64, players []g15Player, faction int64, defense bool) (int64, error) {
	tx, err := game.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var city int64
	owner, enemyY, garrison := players[2].Player, 58, 8
	if defense {
		owner, enemyY, garrison = players[1].Player, 57, 2
	}
	if err = tx.QueryRowContext(ctx, `SELECT c.id FROM mist_strategic_city s JOIN city c ON c.id=s.city_id AND c.world_id=s.world_id
 JOIN world_player p ON p.id=c.world_player_id WHERE s.world_id=? AND s.slot=2 AND p.player_id=?`, world, owner).Scan(&city); err != nil {
		return 0, err
	}
	for _, spot := range []struct {
		city int64
		x, y int
	}{{players[0].City, 58, 60}, {players[1].City, 63, 60}, {players[2].City, 60, enemyY}, {city, 60, 60}} {
		if _, err = tx.Exec("UPDATE map_tile SET can_found_city=1 WHERE world_id=? AND x=? AND y=?", world, spot.x, spot.y); err != nil {
			return 0, err
		}
		if _, err = tx.Exec("UPDATE city SET tile_id=(SELECT id FROM map_tile WHERE world_id=? AND x=? AND y=?) WHERE id=?", world, spot.x, spot.y, spot.city); err != nil {
			return 0, err
		}
	}
	if _, err = tx.Exec(`INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,19,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='barracks'`, city, world); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", city); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,id,? FROM cfg_troop WHERE faction_id=? AND code='obs_shield'", city, garrison, faction); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("UPDATE city_mist_stock SET wood=warehouse_capacity,clay=300000000,iron=300000000,crop=300000000 WHERE city_id=?", city); err != nil {
		return 0, err
	}
	if err = saveG16FixtureCity(ctx, tx, city); err != nil {
		return 0, err
	}
	return city, tx.Commit()
}

func saveG16FixtureCity(ctx context.Context, tx *sql.Tx, city int64) error {
	stock, err := models.LoadMist(ctx, tx, city)
	if err != nil {
		return err
	}
	state, err := citystate.Derive(ctx, tx, city, stock)
	if err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", city).Scan(&state.Revision); err != nil {
		return err
	}
	return state.Save(ctx, tx, city, true)
}
