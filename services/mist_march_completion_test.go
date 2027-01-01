package services

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

// The fixture uses actual city joining, construction, training and departure.
// Stock is explicitly set at the departure second to reproduce the documented
// pre-battle balances, rather than relying on the earlier fixture economy.
func marchBattleFixture(t *testing.T) (*fixture, MarchTarget, MarchTarget, MarchCommand, MarchReceipt, Wake) {
	t.Helper()
	return marchBattleWithSize(t, 4)
}

func marchBattleWithSize(t *testing.T, sent int64) (*fixture, MarchTarget, MarchTarget, MarchCommand, MarchReceipt, Wake) {
	t.Helper()
	f, base := trainingFixture(t)
	db := f.s.DB
	order := trainingBarracks(t, f, base)
	f.clock.Store(order.FinishAt.Unix())
	if err := f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE city_mist_stock SET wood=warehouse_capacity,clay=warehouse_capacity,iron=warehouse_capacity,crop=granary_capacity,wood_carry=0,clay_carry=0,iron_carry=0,crop_carry=0 WHERE city_id=?", base.City)
	_, sourceBatch := orderTroops(t, f, base, "obs_shield", "march-training", 6)
	f.clock.Store(sourceBatch.Order.Finish.Unix())
	if err := f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	forest := scalar(t, db, "SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code='forest'", f.world)
	player, err := f.s.CreateDevPlayer(t.Context(), "battle-forest")
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.s.JoinMist(t.Context(), f.world, player, forest, "battle-forest")
	if err != nil {
		t.Fatal(err)
	}
	other := TrainingTarget{f.world, player, c.CityID}
	o := trainingBarracks(t, f, other)
	f.clock.Store(o.FinishAt.Unix())
	if err = f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	_, batch := orderTroops(t, f, other, "for_spear", "defender", 1)
	f.clock.Store(batch.Order.Finish.Unix())
	if err = f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	hide := trainingBuild(t, f, other, SiteCommand{20, "hide", 1})
	f.clock.Store(hide.FinishAt.Unix())
	if err = f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	tile := scalar(t, db, `SELECT t.id FROM map_tile t JOIN city src ON src.id=? JOIN map_tile a ON a.id=src.tile_id WHERE t.world_id=src.world_id AND t.can_found_city=1 AND (CAST(t.x AS SIGNED)-CAST(a.x AS SIGNED))*(CAST(t.x AS SIGNED)-CAST(a.x AS SIGNED))+(CAST(t.y AS SIGNED)-CAST(a.y AS SIGNED))*(CAST(t.y AS SIGNED)-CAST(a.y AS SIGNED))=25 AND NOT EXISTS(SELECT 1 FROM city c WHERE c.tile_id=t.id) LIMIT 1`, base.City)
	exec(t, db, "UPDATE city SET tile_id=? WHERE id=?", tile, other.City)
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
	f.clock.Add(24 * 3600) // Let both cities age out of beginner protection before seeding battle stock.
	from, to := MarchTarget(base), MarchTarget(other)
	sel := marchSelectionFor(t, f, to.City, sent)
	p, err := f.s.MarchPreview(t.Context(), from, sel)
	if err != nil || p.Seconds != 3000 {
		t.Fatal(p, err)
	}
	at := time.Unix(f.clock.Load(), 0).UTC()
	const u = models.Unit
	// Prepare exact battle-time stock, using the authoritative old rates.
	exec(t, db, `UPDATE city_mist_stock SET wood=280000000-FLOOR(wood_rate*3000/3600),clay=240000000-FLOOR(clay_rate*3000/3600),iron=220000000-FLOOR(iron_rate*3000/3600),crop=204000000-FLOOR(crop_rate*3000/3600),wood_carry=0,clay_carry=0,iron_carry=0,crop_carry=0,settled_at=? WHERE city_id=?`, at, to.City)
	exec(t, db, `UPDATE city_mist_stock SET wood=warehouse_capacity-30000000-FLOOR(wood_rate*6000/3600),clay=0,iron=0,crop=0,wood_carry=0,clay_carry=0,iron_carry=0,crop_carry=0,settled_at=? WHERE city_id=?`, at, from.City)
	cmd := MarchCommand{MarchSelection: sel, Target: to.City, Request: "first-battle", Version: p.Version}
	r, err := f.s.March(t.Context(), from, cmd)
	if err != nil {
		t.Fatal(err)
	}
	wake := Wake{World: f.world, City: to.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE event_type=3 AND subject_id=?", r.MarchID)}
	return f, from, to, cmd, r, wake
}

func TestMySQLMarchArrival(t *testing.T) {
	f, from, to, cmd, r, wake := marchBattleFixture(t)
	db, ctx := f.s.DB, t.Context()
	const u = models.Unit
	f.clock.Store(r.Preview.Arrival.Unix() - 1)
	if err := f.s.HandleWake(ctx, wake); !errors.Is(err, ErrEarly) {
		t.Fatal(err)
	}
	f.clock.Store(r.Preview.Arrival.Unix() + 1)
	if err := f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	if err := f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, db, "SELECT quantity FROM march_troop WHERE march_id=?", r.MarchID); got != 3 {
		t.Fatal(got)
	}
	if got := scalar(t, db, "SELECT COUNT(*) FROM city_troop WHERE city_id=?", to.City); got != 0 {
		t.Fatal(got)
	}
	if got := scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id=? AND result=1 AND battle_at=?", r.MarchID, r.Preview.Arrival); got != 1 {
		t.Fatal(got)
	}
	var raw []byte
	var loot models.Goods
	if err := db.QueryRow("SELECT loot FROM battle_report WHERE march_id=?", r.MarchID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &loot); err != nil || loot != (models.Goods{Wood: 40 * u, Clay: 20 * u, Iron: 10 * u, Crop: 2 * u}) {
		t.Fatal(loot, err)
	}
	if got := scalar(t, db, "SELECT SUM(loot_wood+loot_clay+loot_iron+loot_crop) FROM army_march WHERE id=?", r.MarchID); got != 72*u {
		t.Fatal(got)
	}
	if got := scalar(t, db, "SELECT SUM(delta) FROM resource_ledger WHERE city_id=? AND source_type=2 AND source_id=? AND reason=3", to.City, wake.Event); got != -72*u {
		t.Fatal(got)
	}
	if got := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND source_type=2 AND source_id=? AND reason=4", from.City, wake.Event); got != 0 {
		t.Fatal(got)
	}
	if got := scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE event_type=4 AND subject_id=? AND due_at=? AND status=0", r.MarchID, r.Preview.ExpectedReturn); got != 1 {
		t.Fatal(got)
	}
	a, err := f.s.City(ctx, from.World, from.Player, from.City)
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.s.City(ctx, to.World, to.Player, to.City)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Garrison) != 1 || a.Garrison[0].Quantity != 2 || a.ActiveMarch == nil || a.ActiveMarch.Status != 1 || a.TroopUpkeep != 5*u || d.TroopUpkeep != 0 {
		t.Fatal(a, d)
	}
	if old, err := f.s.March(ctx, from, cmd); err != nil || !reflect.DeepEqual(old, r) {
		t.Fatal(old, err)
	}
}

// Test-only authoritative fixture adjustment. Always rebuild the projection
// from the same underlying relations before invoking the real event path.
func rebuildBattleFixture(t *testing.T, f *fixture, city int64) {
	t.Helper()
	ctx := t.Context()
	tx, err := f.s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var rev int64
	if err = tx.QueryRowContext(ctx, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", city).Scan(&rev); err != nil {
		t.Fatal(err)
	}
	stock, err := models.LoadMist(ctx, tx, city)
	if err != nil {
		t.Fatal(err)
	}
	state, err := citystate.Derive(ctx, tx, city, stock)
	if err != nil {
		t.Fatal(err)
	}
	state.Revision = rev
	if err = state.Save(ctx, tx, city, true); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLMarchArrivalOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name                               string
		defenders, wall, winner, survivors int64
	}{{"draw", 2, 3, 3, 0}, {"defeat", 4, 0, 2, 0}, {"empty-cargo", 0, 0, 1, 4}} {
		t.Run(tc.name, func(t *testing.T) {
			f, from, to, cmd, r, wake := marchBattleFixture(t)
			db := f.s.DB
			if tc.defenders == 0 {
				exec(t, db, "DELETE FROM city_troop WHERE city_id=?", to.City)
				exec(t, db, "UPDATE city_mist_stock SET wood=0,clay=0,iron=0,crop=0 WHERE city_id=?", to.City)
			} else {
				exec(t, db, "UPDATE city_troop SET quantity=? WHERE city_id=?", tc.defenders, to.City)
			}
			if tc.wall > 0 {
				exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,40,? FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='wall' ON DUPLICATE KEY UPDATE level=VALUES(level)`, to.City, tc.wall, f.world)
			}
			rebuildBattleFixture(t, f, to.City)
			f.clock.Store(r.Preview.Arrival.Unix())
			if err := f.s.HandleWake(t.Context(), wake); err != nil {
				t.Fatal(err)
			}
			reports, readErr := f.s.Reports(t.Context(), to, FeedQuery{Limit: 5})
			if readErr != nil || len(reports.Items) != 1 || int64(reports.Items[0].Winner) != tc.winner || reports.Items[0].Defense != tc.defenders {
				t.Fatal(reports, readErr)
			}
			team, readErr := f.s.Marches(t.Context(), from, FeedQuery{ID: r.MarchID})
			if readErr != nil || len(team.Items) != 1 {
				t.Fatal(team, readErr)
			}
			if tc.survivors == 0 && team.Items[0].Kind != "defeated" || tc.survivors > 0 && (team.Items[0].Cargo == nil || *team.Items[0].Cargo != (models.Goods{})) {
				t.Fatal(team)
			}
			if got := scalar(t, db, "SELECT result FROM battle_report WHERE march_id=?", r.MarchID); got != tc.winner {
				t.Fatal(got)
			}
			if got := scalar(t, db, "SELECT quantity FROM march_troop WHERE march_id=?", r.MarchID); got != tc.survivors {
				t.Fatal(got)
			}
			wantStatus, wantEvents := int64(2), int64(0)
			if tc.survivors > 0 {
				wantStatus, wantEvents = 1, 1
			}
			if got := scalar(t, db, "SELECT status FROM army_march WHERE id=?", r.MarchID); got != wantStatus {
				t.Fatal(got)
			}
			if got := scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID); got != wantEvents {
				t.Fatal(got)
			}
			if got := scalar(t, db, "SELECT loot_wood+loot_clay+loot_iron+loot_crop FROM army_march WHERE id=?", r.MarchID); got != 0 {
				t.Fatal(got)
			}
			if old, err := f.s.March(t.Context(), from, cmd); err != nil || !reflect.DeepEqual(old, r) {
				t.Fatal(old, err)
			}
		})
	}
}

func addMarchAttacker(t *testing.T, f *fixture, target, quantity int64) MarchTarget {
	t.Helper()
	db := f.s.DB
	third := addMarchCity(t, f, "second-attacker")
	tile := scalar(t, db, `SELECT t.id FROM map_tile t JOIN city src ON src.id=? JOIN map_tile a ON a.id=src.tile_id WHERE t.world_id=src.world_id AND t.can_found_city=1 AND (CAST(t.x AS SIGNED)-CAST(a.x AS SIGNED))*(CAST(t.x AS SIGNED)-CAST(a.x AS SIGNED))+(CAST(t.y AS SIGNED)-CAST(a.y AS SIGNED))*(CAST(t.y AS SIGNED)-CAST(a.y AS SIGNED))=25 AND NOT EXISTS(SELECT 1 FROM city c WHERE c.tile_id=t.id) ORDER BY t.id LIMIT 1`, target)
	exec(t, db, "UPDATE city SET tile_id=? WHERE id=?", tile, third.City)
	seedMarchAttacker(t, f, third.City, quantity)
	return MarchTarget(third)
}

func seedMarchAttacker(t *testing.T, f *fixture, city, quantity int64) {
	t.Helper()
	db := f.s.DB
	exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,30,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='rally' ON DUPLICATE KEY UPDATE level=1`, city, f.world)
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,? FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_shield'`, city, quantity, f.world)
	rebuildBattleFixture(t, f, city)
}

func TestMySQLMarchArrivalSameSecond(t *testing.T) {
	f, _, to, _, r, wake := marchBattleFixture(t)
	f.s.CityActors = true
	db, ctx := f.s.DB, t.Context()
	third := addMarchAttacker(t, f, to.City, 4)
	sel := marchSelectionFor(t, f, to.City, 4)
	p, err := f.s.MarchPreview(ctx, MarchTarget(third), sel)
	if err != nil || !p.Arrival.Equal(r.Preview.Arrival) {
		t.Fatal(p, err)
	}
	second, err := f.s.March(ctx, MarchTarget(third), MarchCommand{MarchSelection: sel, Target: to.City, Request: "second", Version: p.Version})
	if err != nil {
		t.Fatal(err)
	}
	secondEvent := scalar(t, db, "SELECT id FROM world_event WHERE event_type=3 AND subject_id=?", second.MarchID)
	f.clock.Store(r.Preview.Arrival.Unix())
	if err = f.s.HandleWake(ctx, Wake{World: f.world, City: to.City, Event: secondEvent}); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id IN (?,?) AND result=1", r.MarchID, second.MarchID); got != 2 {
		t.Fatal(got)
	}
	if got := scalar(t, db, "SELECT quantity FROM march_troop WHERE march_id=?", second.MarchID); got != 4 {
		t.Fatal(got)
	}
	// The second team sees only the first battle's remaining exposed 72 units.
	if got := scalar(t, db, "SELECT loot_wood+loot_clay+loot_iron+loot_crop FROM army_march WHERE id=?", second.MarchID); got != 72*models.Unit {
		t.Fatal(got)
	}
	if err = f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
}
