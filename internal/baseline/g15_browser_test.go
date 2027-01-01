package baseline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"my-clan-wars/controllers"
	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

type g15Player struct {
	services.MarchTarget `json:"-"`
	ID                   string `json:"id"`
	Token                string `json:"token"`
	X                    int    `json:"x"`
	Y                    int    `json:"y"`
}

func g15World(t *testing.T) (*services.GameService, string, *atomic.Int64, []g15Player) {
	t.Helper()
	ctx := t.Context()
	game, dsn := migratedGame(t)
	clock := new(atomic.Int64)
	clock.Store(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC).Unix())
	game.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	game.CityActors = true
	world, err := game.CreateMistWorld(ctx, "G15 fixture", 42, os.DirFS("../../docs/design"))
	must(t, err)
	db := game.DB
	_, err = db.Exec("UPDATE game_world SET march_enabled=1 WHERE id=?", world)
	must(t, err)
	var players []g15Player
	for i, side := range []string{"obsidian", "forest"} {
		var faction int64
		must(t, db.QueryRow("SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code=?", world, side).Scan(&faction))
		player, err := game.CreateDevPlayer(ctx, "g15-"+side)
		must(t, err)
		home, err := game.JoinMist(ctx, world, player, faction, "g15-"+side)
		must(t, err)
		p := g15Player{MarchTarget: services.MarchTarget{World: world, Player: player, City: home.CityID}, ID: fmt.Sprint(home.CityID), Token: fmt.Sprintf("fixture-g15-browser-token-%d", i)}
		must(t, db.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", p.City).Scan(&p.X, &p.Y))
		tx, err := db.BeginTx(ctx, nil)
		must(t, err)
		t.Cleanup(func() { _ = tx.Rollback() })
		_, err = tx.Exec(`INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,IF(b.code='rally',30,40),1 FROM cfg_building b
 JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND (b.code='rally' OR b.code='wall' AND ?)`, p.City, world, i == 1)
		must(t, err)
		_, err = tx.Exec("UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", p.City)
		must(t, err)
		inf, cav := int64(10), int64(4)
		if i == 1 {
			inf, cav = 3, 2
		}
		_, err = tx.Exec(`INSERT INTO city_troop(city_id,troop_type_id,quantity)
 SELECT ?,id,IF(unit_class=1,?,?) FROM cfg_troop WHERE faction_id=? AND unit_class IN (1,3)`, p.City, inf, cav, faction)
		must(t, err)
		stock, err := models.LoadMist(ctx, tx, p.City)
		must(t, err)
		state, err := citystate.Derive(ctx, tx, p.City, stock)
		must(t, err)
		must(t, tx.QueryRow("SELECT read_rev FROM city_mist_stock WHERE city_id=?", p.City).Scan(&state.Revision))
		must(t, state.Save(ctx, tx, p.City, true))
		must(t, tx.Commit())
		players = append(players, p)
	}
	clock.Add(24 * 3600)
	return game, dsn, clock, players
}

func TestG15Browser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	game, _, clock, players := g15World(t)
	world := players[0].World
	handlers := map[string]http.Handler{}
	for _, p := range players {
		handlers["Bearer "+p.Token] = controllers.InitController(game, p.Token, p.Player)
	}
	t.Chdir("../..")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler := handlers[r.Header.Get("Authorization")]
		if r.URL.Path == "/__g15_clock" && r.Method == http.MethodPost && handler != nil {
			at, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
			if err != nil || at < clock.Load() {
				w.WriteHeader(400)
				return
			}
			clock.Store(at)
			if err := game.Tick(r.Context()); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(204)
			return
		}
		if handler == nil {
			handler = handlers["Bearer "+players[0].Token]
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	payload, err := json.Marshal(players)
	must(t, err)
	deadline, cancel := context.WithTimeout(t.Context(), 55*time.Second)
	defer cancel()
	out, err := exec.CommandContext(deadline, "node", "scripts/check-g15.js", server.URL, fmt.Sprint(world), string(payload)).CombinedOutput()
	if err != nil {
		t.Fatalf("Chrome: %v %s", err, out)
	}
	t.Log(string(out))
}

func TestG15LegacyTransit(t *testing.T) {
	baseline := os.Getenv("SLG_TEST_G15_BASELINE")
	if baseline == "" {
		t.Skip("requires local a67b2e58 checkout")
	}
	game, dsn, clock, players := g15World(t)
	from, to := players[0], players[1]
	guide, err := game.MistGuide(t.Context(), from.World, from.Player, from.City)
	must(t, err)
	var picks [2]services.MarchSelection
	for _, cell := range guide.Cells {
		if cell.Camp == nil {
			continue
		}
		switch cell.Camp.Code {
		case "bandit":
			picks[0] = services.MarchSelection{X: cell.X, Y: cell.Y, Code: "obs_light_cav", Quantity: 2, TargetType: "camp", CampCode: "bandit"}
		case "goblin":
			picks[1] = services.MarchSelection{X: cell.X, Y: cell.Y, Code: "obs_shield", Quantity: 3, TargetType: "camp", CampCode: "goblin"}
		}
	}
	input, err := json.Marshal(struct {
		At    int64
		From  services.MarchTarget
		Picks [2]services.MarchSelection
	}{clock.Load(), from.MarchTarget, picks})
	must(t, err)
	helper := filepath.Join(t.TempDir(), "seed.go")
	must(t, os.WriteFile(helper, []byte(g15OldSeeder), 0600))
	cmd := exec.CommandContext(t.Context(), "go", "run", helper)
	cmd.Dir = baseline
	cmd.Env = append(os.Environ(), "SLG_TEST_G15_FIXTURE_DSN="+dsn)
	cmd.Stdin = bytes.NewReader(input)
	raw, err := cmd.Output()
	if err != nil {
		if failure, ok := err.(*exec.ExitError); ok {
			t.Fatalf("baseline fixture: %v %s", err, failure.Stderr)
		}
		t.Fatal("baseline fixture", err)
	}
	var old struct {
		At       int64
		Commands [2]services.MarchCommand
		Receipts [2]services.MarchReceipt
	}
	must(t, json.Unmarshal(raw, &old))
	clock.Store(old.At)
	for i, want := range []int{1, 0} {
		var status int
		must(t, game.DB.QueryRow("SELECT status FROM army_march WHERE id=?", old.Receipts[i].MarchID).Scan(&status))
		if status != want {
			t.Fatal(i, status)
		}
		replay, err := game.March(t.Context(), from.MarchTarget, old.Commands[i])
		must(t, err)
		if replay.MarchID != old.Receipts[i].MarchID || replay.Preview.Formula != "mist-battle-v2" {
			t.Fatal(replay)
		}
	}
	selection := services.MarchSelection{X: to.X, Y: to.Y, Troops: []services.MarchTroopSelection{{Code: "obs_shield", Quantity: 6}, {Code: "obs_light_cav", Quantity: 2}}}
	q, err := game.MarchPreview(t.Context(), from.MarchTarget, selection)
	must(t, err)
	next, err := game.March(t.Context(), from.MarchTarget, services.MarchCommand{MarchSelection: selection, Target: to.City, Request: "g15-new-with-old", Version: q.Version})
	must(t, err)
	deadlines := []int64{next.Preview.Arrival.Unix(), next.Preview.ExpectedReturn.Unix(), old.Receipts[0].Preview.ExpectedReturn.Unix(),
		old.Receipts[1].Preview.Arrival.Unix(), old.Receipts[1].Preview.ExpectedReturn.Unix()}
	slices.Sort(deadlines)
	for _, at := range deadlines {
		clock.Store(at)
		for range 8 {
			err := game.Tick(t.Context())
			if err != nil && !errors.Is(err, services.ErrBacklog) {
				t.Fatal(err)
			}
			var pending int
			must(t, game.DB.QueryRow("SELECT COUNT(*) FROM world_event WHERE world_id=? AND due_at<=? AND status<>1", from.World, time.Unix(at, 0).UTC()).Scan(&pending))
			if pending == 0 {
				break
			}
		}
	}

	page, err := game.Reports(t.Context(), from.MarchTarget, services.FeedQuery{Limit: 5})
	must(t, err)
	if len(page.Items) != 3 {
		t.Fatal(page)
	}
	for i, order := range append(old.Receipts[:], next) {
		moves, err := game.Marches(t.Context(), from.MarchTarget, services.FeedQuery{ID: order.MarchID})
		must(t, err)
		if len(moves.Items) != 1 || moves.Items[0].Kind != "returned" {
			t.Fatal(moves)
		}
		found := false
		for _, r := range page.Items {
			if r.MarchID != order.MarchID {
				continue
			}
			found = true
			if r.Formula != order.Preview.Formula || i == 0 && (r.AttackPower != "100" || r.DefensePower != "48") {
				t.Fatal(r)
			}
		}
		if !found {
			t.Fatal(order.MarchID, "missing report")
		}
	}
}

const g15OldSeeder = `package main
import (
 "context"
 "encoding/json"
 "log"
 "os"
 "time"

 "my-clan-wars/services"
 "my-clan-wars/settings"
)
func main(){
 var input struct {
  At int64
  From services.MarchTarget
  Picks [2]services.MarchSelection
 }
 if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {log.Fatal(err)}
 db,err:=settings.InitDb(os.Getenv("SLG_TEST_G15_FIXTURE_DSN"))
 if err!=nil {log.Fatal("open fixture DB failed")}
 g,err:=services.New(db)
 if err!=nil {log.Fatal(err)}
 g.Now=func()time.Time{return time.Unix(input.At,0).UTC()}
 ctx:=context.Background()
 var out struct{
  At int64
  Commands [2]services.MarchCommand
  Receipts [2]services.MarchReceipt
 }
 for i,pick:=range input.Picks {
  q,err:=g.MarchPreview(ctx,input.From,pick)
  if err!=nil {log.Fatal(err)}
  key:="g15-old-returning"
  if i==1 {key="g15-old-outbound"}
  command:=services.MarchCommand{MarchSelection:pick,Request:key,Version:q.Version}
  r,err:=g.March(ctx,input.From,command)
  if err!=nil {log.Fatal(err)}
  out.Commands[i],out.Receipts[i]=command,r
  if i==0 {
   input.At=r.Preview.Arrival.Unix()
   if err:=g.Tick(ctx);err!=nil{log.Fatal(err)}
  }
 }
 out.At=input.At
 if err:=json.NewEncoder(os.Stdout).Encode(out);err!=nil{log.Fatal(err)}
}
`
