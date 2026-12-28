// Real browser on a disposable world. No production route can open intake.
package baseline

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"my-clan-wars/controllers"
	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

func TestMarchBrowser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	d := newDataset(t, 4, time.Now().UTC().Truncate(time.Second).Add(-25*time.Hour))
	d.game.Now = time.Now
	db, ctx := d.game.DB, t.Context()
	run := func(q string, args ...any) { _, err := db.Exec(q, args...); must(t, err) }
	a, b := d.cities[0], d.cities[1]
	var closed bool
	must(t, db.QueryRow("SELECT march_enabled=0 AND cache_mode='DB_ONLY' AND speed_multiplier=1 FROM game_world WHERE id=?", d.world).Scan(&closed))
	if !closed {
		t.Fatal("expected new closed world")
	}
	run("UPDATE game_world SET training_enabled=1 WHERE id=?", d.world)
	run("UPDATE city SET world_player_id=?,is_capital=0 WHERE id=?", a.member, d.cities[3].city)
	var tile, forest int64
	must(t, db.QueryRow("SELECT id FROM cfg_faction WHERE code='forest' AND ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?)", d.world).Scan(&forest))
	run("UPDATE world_player SET faction_id=? WHERE id=?", forest, b.member)
	run("UPDATE city_mist_stock SET faction_id=? WHERE city_id=?", forest, b.city)
	must(t, db.QueryRow(`SELECT t.id FROM map_tile t JOIN city s ON s.id=? JOIN map_tile a ON a.id=s.tile_id
 WHERE t.world_id=s.world_id AND t.can_found_city=1 AND POW(CAST(t.x AS SIGNED)-a.x*1.0,2)+POW(CAST(t.y AS SIGNED)-a.y*1.0,2)=25
 AND ABS(CAST(t.y AS SIGNED)-a.y*1.0)<=4 AND NOT EXISTS(SELECT 1 FROM city c WHERE c.tile_id=t.id) ORDER BY t.id LIMIT 1`, a.city).Scan(&tile))
	run("UPDATE city SET tile_id=? WHERE id=?", tile, b.city)
	for i, code := range []string{"obs_shield", "for_spear"} {
		id := d.cities[i].city
		run(`INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,30,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='rally' ON DUPLICATE KEY UPDATE level=1`, id, d.world)
		run(`INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,6 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code=?`, id, d.world, code)
		func() {
			tx, err := db.BeginTx(ctx, nil)
			must(t, err)
			defer tx.Rollback()
			stock, err := models.LoadMist(ctx, tx, id)
			must(t, err)
			state, err := citystate.Derive(ctx, tx, id, stock)
			must(t, err)
			must(t, tx.QueryRow("SELECT read_rev FROM city_mist_stock WHERE city_id=?", id).Scan(&state.Revision))
			must(t, state.Save(ctx, tx, id, true))
			must(t, tx.Commit())
		}()
	}
	reader, err := services.NewNoticeReader(db, bytes.Repeat([]byte{1}, 32))
	must(t, err)
	d.game.WorldNotices, d.game.EncyclopediaEnabled = reader, true
	t.Chdir("../..")
	handlers := map[string]http.Handler{}
	var cities []map[string]any
	for i, p := range d.cities {
		var x, y int
		must(t, db.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", p.city).Scan(&x, &y))
		cities = append(cities, map[string]any{"id": fmt.Sprint(p.city), "x": x, "y": y})
		if i < 3 {
			token := fmt.Sprintf("test-march-browser-member-%d-only", i)
			handlers["Bearer "+token] = controllers.InitController(d.game, token, p.player)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if r.Method == "GET" && auth == "Bearer test-march-control-only" && r.URL.Path == "/__unchanged" {
			var unchanged bool
			err := db.QueryRow(`SELECT NOT EXISTS (SELECT 1 FROM army_march)
     AND NOT EXISTS (SELECT 1 FROM command_request WHERE command_type=4)
     AND NOT EXISTS (SELECT 1 FROM world_event WHERE event_type=3)
     AND (SELECT COUNT(*) FROM city_troop WHERE quantity=6)=2`).Scan(&unchanged)
			if err != nil || !unchanged {
				t.Errorf("unexpected command before confirmation: %v", err)
				w.WriteHeader(500)
				return
			}
			w.WriteHeader(204)
			return
		}
		if r.Method == "POST" && auth == "Bearer test-march-control-only" && r.URL.Path == "/__open" {
			_, err := db.Exec("UPDATE game_world SET march_enabled=1 WHERE id=?", d.world)
			if err != nil {
				t.Error(err)
				w.WriteHeader(500)
				return
			}
			w.WriteHeader(204)
			return
		}
		h := handlers[auth]
		if h == nil {
			h = handlers["Bearer test-march-browser-member-0-only"]
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	raw, err := json.Marshal(cities)
	must(t, err)
	timeout, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, "node", "scripts/check-march.js", server.URL, fmt.Sprint(d.world), string(raw))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v %s", err, out)
	}
	t.Log(string(out))
	var n int
	for _, q := range []string{"SELECT COUNT(*) FROM army_march", "SELECT COUNT(*) FROM command_request WHERE command_type=4", "SELECT COUNT(*) FROM world_event WHERE event_type=3"} {
		must(t, db.QueryRow(q).Scan(&n))
		if n != 2 {
			t.Fatal(q, n)
		}
	}
	var history []byte
	for _, src := range []sample{a, b} {
		var id, seconds int64
		var key string
		var departure, arrival time.Time
		must(t, db.QueryRow(`SELECT m.id,c.request_id,TIMESTAMPDIFF(SECOND,m.departure_at,m.arrival_at),m.departure_at,m.arrival_at FROM army_march m
   JOIN command_request c ON c.id=m.command_request_id JOIN world_event e ON e.subject_id=m.id AND e.event_type=3 AND e.due_at=m.arrival_at AND e.status=0
   WHERE m.active_source_city_id=? AND m.status=0`, src.city).Scan(&id, &key, &seconds, &departure, &arrival))
		city, err := d.game.City(ctx, d.world, src.player, src.city)
		must(t, err)
		if city.ActiveMarch == nil || city.ActiveMarch.ID != id || city.ActiveMarch.Quantity != 4 || len(city.Garrison) != 1 || city.Garrison[0].Quantity != 2 || city.TroopUpkeep != 6*city.Garrison[0].Upkeep {
			t.Fatal("troop accounting", city.ActiveMarch, city.Garrison)
		}
		receipt, err := d.game.MarchResult(ctx, services.MarchTarget{World: d.world, Player: src.player, City: src.city}, key)
		must(t, err)
		if receipt.MarchID != id || receipt.Preview.Seconds != seconds || (src.city == a.city && seconds != 3000) || (src.city == b.city && seconds != 2572) {
			t.Fatal("receipt mismatch")
		}
		if src.city == a.city {
			q := receipt.Preview
			history, err = json.Marshal(map[string]any{"key": fmt.Sprintf("mist.march.v1:%d:%d:%d", d.world, a.member, a.city), "id": fmt.Sprint(id), "body": map[string]any{
				"x": q.X, "y": q.Y, "troop_code": receipt.Code, "quantity": fmt.Sprint(q.Quantity), "request_id": key, "target_city_id": fmt.Sprint(q.Target), "quote_version": q.Version}})
			must(t, err)
		}
		t.Logf("depart=%s due=%s", departure.UTC(), arrival.UTC())
		t.Logf("city=%d march=%d seconds=%d home=2 away=4 upkeep=%d", src.city, id, seconds, city.TroopUpkeep)
	}
	run("UPDATE game_world SET march_enabled=0 WHERE id=?", d.world)
	// The browser has exited. Advance this fixture only, never the host clock.
	stage := func(name string) {
		cmd := exec.CommandContext(timeout, "node", "scripts/check-march.js", server.URL, fmt.Sprint(d.world), string(raw), name)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("browser %s: %v %s", name, err, out)
		}
		t.Log(string(out))
	}
	due := time.Now().UTC().Add(55 * time.Minute)
	d.game.Now = func() time.Time { return due }
	stage("due")
	for i := 0; i < 2; i++ {
		must(t, d.game.Tick(ctx))
	}
	stage("returning")
	later := time.Now().UTC().Add(2 * time.Hour)
	d.game.Now = func() time.Time { return later }
	for i := 0; i < 4; i++ {
		must(t, d.game.Tick(ctx))
	}
	must(t, db.QueryRow("SELECT COUNT(*) FROM world_event WHERE status<>1").Scan(&n))
	if n != 0 {
		t.Fatal("pending after return", n)
	}
	must(t, db.QueryRow("SELECT COUNT(*) FROM battle_report b JOIN army_march m ON b.march_id=m.id AND b.battle_at=m.arrival_at WHERE m.active_source_city_id IS NULL").Scan(&n))
	if n != 2 {
		t.Fatal("historical battles", n)
	}
	t.Logf("fixture processed through %s", later.Truncate(time.Second))
	cmd = exec.CommandContext(timeout, "node", "scripts/check-march.js", server.URL, fmt.Sprint(d.world), string(raw), string(history))
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("history: %v %s", err, out)
	}
	t.Log(string(out))
}
