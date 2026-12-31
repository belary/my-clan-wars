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
	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

func prepareG12Dataset(t *testing.T, start time.Time) (*dataset, *atomic.Int64, int64, services.SettlementExpedition) {
	t.Helper()
	d := newDataset(t, 3, start)
	ctx, db := t.Context(), d.game.DB
	var clock atomic.Int64
	clock.Store(start.Add(24 * time.Hour).Unix())
	d.game.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	_, err := db.Exec("UPDATE game_world SET march_enabled=1 WHERE id=?", d.world)
	must(t, err)
	for i, p := range d.cities {
		tx, err := db.BeginTx(ctx, nil)
		must(t, err)
		defer tx.Rollback()
		_, err = tx.Exec(`INSERT INTO city_building(city_id,building_type_id,slot_no,level)
   SELECT ?,b.id,IF(b.code='rally',30,21),1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
   WHERE w.id=? AND b.code IN ('rally','residence')`, p.city, d.world)
		must(t, err)
		if i != 0 {
			_, err = tx.Exec(`INSERT INTO city_troop(city_id,troop_type_id,quantity)
    SELECT ?,t.id,5 FROM cfg_troop t JOIN world_player wp ON wp.faction_id=t.faction_id AND wp.ruleset_id=t.ruleset_id
    WHERE wp.id=? AND t.code='obs_shield'`, p.city, p.member)
			must(t, err)
		}
		stock, err := models.LoadMist(ctx, tx, p.city)
		must(t, err)
		state, err := citystate.Derive(ctx, tx, p.city, stock)
		must(t, err)
		must(t, tx.QueryRow("SELECT read_rev FROM city_mist_stock WHERE city_id=?", p.city).Scan(&state.Revision))
		must(t, state.Save(ctx, tx, p.city, true))
		must(t, tx.Commit())
	}
	home := d.cities[0]
	guide, err := d.game.MistGuide(ctx, d.world, home.player, home.city)
	must(t, err)
	var trip services.SettlementExpedition
	for _, cell := range guide.Cells {
		if cell.Foundable {
			trip, err = d.game.StartSettlement(ctx, services.TrainingTarget{World: d.world, Player: home.player, City: home.city}, "browser-found", cell.X, cell.Y)
			must(t, err)
			break
		}
	}
	if trip.ID == 0 {
		t.Fatal("no test site")
	}
	clock.Store(trip.Arrival.Unix())
	must(t, d.game.Tick(ctx))
	clock.Add(7200)
	var branch int64
	must(t, db.QueryRow("SELECT new_city_id FROM mist_settlement WHERE id=?", trip.ID).Scan(&branch))

	return d, &clock, branch, trip
}

func TestG12Browser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	start := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)
	d, clock, branch, _ := prepareG12Dataset(t, start)
	ctx := t.Context()
	handlers := make(map[string]http.Handler)
	args := []string{"scripts/check-g12.js", "", fmt.Sprint(d.world), fmt.Sprint(branch)}
	var fallback http.Handler
	for i, p := range d.cities {
		token := fmt.Sprintf("test-local-g12-browser-token-%d", i)
		handler := controllers.InitController(d.game, token, p.player)
		handlers["Bearer "+token] = handler
		if i == 0 {
			fallback = handler
		}
		args = append(args, fmt.Sprint(p.city), token)
	}
	t.Chdir("../..")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := handlers[r.Header.Get("Authorization")]
		if r.URL.Path == "/__g12_clock" && r.Method == http.MethodPost && auth != nil {
			sec, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
			if err != nil || sec < clock.Load() || sec > start.Add(96*time.Hour).Unix() {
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
		if auth == nil {
			auth = fallback
		}
		auth.ServeHTTP(w, r)
	}))
	defer srv.Close()
	args[1] = srv.URL
	deadline, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	out, err := exec.CommandContext(deadline, "node", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("Chrome: %v %s", err, out)
	}
	t.Log(string(out))
}

func TestG12Broker(t *testing.T) {
	cfg := testdb.Pulsar(t)
	d, _, branch, trip := prepareG12Dataset(t, time.Now().UTC().Truncate(time.Second).Add(-72*time.Hour))
	ctx, db := t.Context(), d.game.DB
	for _, p := range d.cities[1:] {
		target := services.MarchTarget{World: d.world, Player: p.player, City: p.city}
		sel := services.MarchSelection{Mode: "siege", X: trip.X, Y: trip.Y, Code: "obs_shield", Quantity: 5}
		quote, err := d.game.MarchPreview(ctx, target, sel)
		must(t, err)
		if !quote.ExpectedReturn.Before(time.Now()) {
			t.Fatal(quote)
		}
		_, err = d.game.March(ctx, target, services.MarchCommand{MarchSelection: sel, Request: "broker-siege", Target: branch, Version: quote.Version})
		must(t, err)
	}
	r := newRecorder()
	defer d.startWorker(t, cfg, r, false)()
	eventually(t, 20*time.Second, func() bool {
		var finished, withdrawn, reports int
		must(t, db.QueryRow(`SELECT SUM(status=2),SUM(no_battle_reason='target_occupied') FROM army_march
   WHERE world_id=? AND target_city_id=?`, d.world, branch).Scan(&finished, &withdrawn))
		must(t, db.QueryRow("SELECT COUNT(*) FROM battle_report WHERE world_id=? AND defender_city_id=?", d.world, branch).Scan(&reports))
		return finished == 2 && withdrawn == 1 && reports == 1 && r.count("ack") >= 1
	})
	var wake services.Wake
	must(t, db.QueryRow(`SELECT ev.world_id,ev.city_id,ev.id FROM world_event ev
 JOIN battle_report battle ON battle.world_id=ev.world_id AND battle.march_id=ev.subject_id
 WHERE ev.world_id=? AND ev.event_type=3 AND ev.subject_type=2 AND battle.defender_city_id=?`, d.world, branch).Scan(&wake.World, &wake.City, &wake.Event))
	duplicates := r.count("wake_duplicate")
	notify := d.notify(t, cfg)
	notify(wake)
	notify(wake)
	eventually(t, 10*time.Second, func() bool { return r.count("wake_duplicate") >= duplicates+2 })
	var reports int
	must(t, db.QueryRow("SELECT COUNT(*) FROM battle_report WHERE world_id=? AND defender_city_id=?", d.world, branch).Scan(&reports))
	if reports != 1 {
		t.Fatal(reports)
	}
}
