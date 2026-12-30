package services

import (
	"errors"
	"testing"
)

// Deliberate corruption here models writes outside the application. None of
// these references may grant visibility, redirect a debit or apply an event.
func TestMySQLServiceRelations(t *testing.T) {
	f := mistFixture(t)
	db := f.s.DB
	for kind, want := range map[string]int64{"FOREIGN KEY": 0, "CHECK": 51} {
		if n := scalar(t, db, "SELECT COUNT(*) FROM information_schema.table_constraints WHERE constraint_schema=DATABASE() AND constraint_type=?", kind); n != want {
			t.Fatalf("%s: %d", kind, n)
		}
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM information_schema.table_constraints WHERE constraint_schema=DATABASE() AND constraint_name IN ('ck_city_state_revision','ck_city_state_sites','ck_city_state_order') AND constraint_type='CHECK'"); n != 3 {
		t.Fatal("missing city state checks")
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM information_schema.table_constraints WHERE constraint_schema=DATABASE() AND table_name='world_gold_policy' AND constraint_type='CHECK'"); n != 2 {
		t.Fatalf("expected two gold policy checks, got %d policy checks", n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM information_schema.table_constraints WHERE constraint_schema=DATABASE() AND constraint_name IN ('ck_city_governance','ck_gold_ledger_source') AND constraint_type='CHECK'"); n != 2 {
		t.Fatal("missing governance checks")
	}
	city := f.joined.CityID
	wrongTile := scalar(t, db, "SELECT MAX(id) FROM map_tile WHERE world_id<>?", f.world)
	ownTile := scalar(t, db, "SELECT tile_id FROM city WHERE id=?", city)
	cmd := SiteCommand{1, "wood", 1}
	exec(t, db, "UPDATE city SET tile_id=? WHERE id=?", wrongTile, city)
	if _, err := f.s.City(testContext, f.world, f.player, city); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := f.s.Join(testContext, f.world, f.player, f.faction, "新城"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := f.order(cmd, "guard"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=?", city); n != 4 {
		t.Fatal(n)
	}
	exec(t, db, "UPDATE city SET tile_id=? WHERE id=?", ownTile, city)
	order, err := f.order(cmd, "guard")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE world_player SET faction_id=999999 WHERE id=?", f.joined.WorldPlayerID)
	if _, err = f.order(cmd, "guard"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = f.s.MistGuide(testContext, f.world, f.player, city); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	f.clock.Store(order.FinishAt.Unix())
	if done, err := f.s.ProcessOne(testContext, f.world); err == nil || done {
		t.Fatal("orphan faction accepted by worker")
	}
	if scalar(t, db, "SELECT level FROM city_building WHERE id=?", order.BuildingID) != 0 || scalar(t, db, "SELECT status FROM game_order WHERE id=?", order.ID) != 0 {
		t.Fatal("partial completion")
	}
	exec(t, db, "UPDATE world_player SET faction_id=? WHERE id=?", f.faction, f.joined.WorldPlayerID)
	f.clock.Add(2)
	if done, err := f.s.ProcessOne(testContext, f.world); err != nil || !done {
		t.Fatal(done, err)
	}
	if f.city(t).Economy.Population != 6 {
		t.Fatal("repaired relationship did not recover")
	}
}
