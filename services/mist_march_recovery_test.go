package services

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
)

func TestMySQLMarchArrivalRollback(t *testing.T) {
	f, from, to, _, r, wake := marchBattleFixture(t)
	f.s.CityActors = true
	db, ctx := f.s.DB, t.Context()
	exec(t, db, "UPDATE city_mist_stock SET clay=warehouse_capacity,iron=warehouse_capacity,crop=granary_capacity WHERE city_id=?", from.City)
	f.clock.Store(r.Preview.Arrival.Unix())
	read := func(id MarchTarget) any {
		t.Helper()
		c, err := f.s.City(ctx, id.World, id.Player, id.City)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, d := read(from), read(to)
	ledger := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger")
	for _, tc := range []struct{ name, verb, table, condition string }{
		{"source-production", "INSERT", "resource_ledger", fmt.Sprintf("NEW.city_id=%d", from.City)},
		{"target-production", "INSERT", "resource_ledger", fmt.Sprintf("NEW.city_id=%d AND NEW.reason=1", to.City)},
		{"target-loot", "INSERT", "resource_ledger", "NEW.reason=3"},
		{"garrison", "DELETE", "city_troop", "TRUE"},
		{"army", "UPDATE", "army_march", "TRUE"},
		{"detail", "UPDATE", "march_troop", "TRUE"},
		{"report", "INSERT", "battle_report", "TRUE"},
		{"return-event", "INSERT", "world_event", "NEW.event_type=4"},
		{"arrival-event", "UPDATE", "world_event", "TRUE"},
		{"source-state", "UPDATE", "city_mist_stock", fmt.Sprintf("NEW.city_id=%d", from.City)},
		{"target-state", "UPDATE", "city_mist_stock", fmt.Sprintf("NEW.city_id=%d", to.City)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec(t, db, fmt.Sprintf("CREATE TRIGGER march_completion_fault BEFORE %s ON %s FOR EACH ROW BEGIN IF %s THEN SIGNAL SQLSTATE '40001' SET MYSQL_ERRNO=1213,MESSAGE_TEXT='injected march deadlock'; END IF; END", tc.verb, tc.table, tc.condition))
			err := f.s.HandleWake(ctx, wake)
			exec(t, db, "DROP TRIGGER march_completion_fault")
			if !Transient(err) || !reflect.DeepEqual(a, read(from)) || !reflect.DeepEqual(d, read(to)) || scalar(t, db, "SELECT COUNT(*) FROM resource_ledger") != ledger || scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id=?", r.MarchID) != 0 || scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID) != 0 || scalar(t, db, "SELECT retry_count FROM world_event WHERE id=?", wake.Event) != 0 {
				t.Fatal("rollback or retry metadata differs", err)
			}
		})
	}
	// Two independent scanner objects contend with a new player command. The
	// successful command must observe the immutable battle, not cross its waterline.
	other := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
	var wg sync.WaitGroup
	errs := make(chan error, 3)
	wg.Go(func() { errs <- f.s.HandleWake(ctx, wake) })
	wg.Go(func() { errs <- other.HandleWake(ctx, wake) })
	wg.Go(func() {
		_, err := other.Build(ctx, from.World, from.Player, from.City, SiteCommand{2, "crop", 1}, "during-arrival")
		errs <- err
	})
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id=?", r.MarchID) != 1 || scalar(t, db, "SELECT quantity FROM march_troop WHERE march_id=?", r.MarchID) != 3 {
		t.Fatal("concurrent settlement diverged")
	}
}

func TestMySQLMarchReturnRollback(t *testing.T) {
	f, from, _, _, r, wake := marchBattleFixture(t)
	db, ctx := f.s.DB, t.Context()
	f.clock.Store(r.Preview.Arrival.Unix())
	if err := f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	f.clock.Store(r.Preview.ExpectedReturn.Unix())
	ret := Wake{World: f.world, City: from.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID)}
	before := f.city(t)
	ledger := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger")
	for _, tc := range []struct{ verb, table string }{{"INSERT", "resource_ledger"}, {"INSERT", "city_troop"}, {"UPDATE", "march_troop"}, {"UPDATE", "army_march"}, {"UPDATE", "world_event"}, {"UPDATE", "city_mist_stock"}} {
		t.Run(tc.table, func(t *testing.T) {
			exec(t, db, "CREATE TRIGGER return_fault BEFORE "+tc.verb+" ON "+tc.table+" FOR EACH ROW SIGNAL SQLSTATE 'HY000' SET MYSQL_ERRNO=1205,MESSAGE_TEXT='injected return lock timeout'")
			err := f.s.HandleWake(ctx, ret)
			exec(t, db, "DROP TRIGGER return_fault")
			if !Transient(err) || !reflect.DeepEqual(before, f.city(t)) || scalar(t, db, "SELECT COUNT(*) FROM resource_ledger") != ledger || scalar(t, db, "SELECT quantity FROM march_troop WHERE march_id=?", r.MarchID) != 3 || scalar(t, db, "SELECT retry_count FROM world_event WHERE id=?", ret.Event) != 0 {
				t.Fatal(err)
			}
		})
	}
	if err := f.s.HandleWake(ctx, ret); err != nil {
		t.Fatal(err)
	}
	if err := f.s.HandleWake(ctx, ret); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT quantity FROM city_troop WHERE city_id=?", from.City) != 5 {
		t.Fatal("return duplication")
	}
}

func TestMySQLMarchThreeCityDependency(t *testing.T) {
	f, _, to, _, r, wake := marchBattleFixture(t)
	db, ctx := f.s.DB, t.Context()
	// Use the established neighbor from mistFixture. A newly founded third city is protected.
	third := scalar(t, db, "SELECT id FROM city WHERE world_id=? AND id NOT IN (?,?) ORDER BY id LIMIT 1", f.world, r.City, to.City)
	tile := scalar(t, db, `SELECT t.id FROM map_tile t JOIN city src ON src.id=? JOIN map_tile a ON a.id=src.tile_id WHERE t.world_id=src.world_id AND t.can_found_city=1 AND (CAST(t.x AS SIGNED)-CAST(a.x AS SIGNED))*(CAST(t.x AS SIGNED)-CAST(a.x AS SIGNED))+(CAST(t.y AS SIGNED)-CAST(a.y AS SIGNED))*(CAST(t.y AS SIGNED)-CAST(a.y AS SIGNED))=25 AND NOT EXISTS(SELECT 1 FROM city c WHERE c.tile_id=t.id) LIMIT 1`, to.City)
	exec(t, db, "UPDATE city SET tile_id=? WHERE id=?", tile, third)
	sel := marchSelectionFor(t, f, third, 1)
	sel.Code = "for_spear"
	p, err := f.s.MarchPreview(ctx, to, sel)
	if err != nil || !p.Arrival.Before(r.Preview.Arrival) {
		t.Fatal(p, err)
	}
	next, err := f.s.March(ctx, to, MarchCommand{MarchSelection: sel, Target: third, Request: "third-city-dependency", Version: p.Version})
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(r.Preview.Arrival.Unix())
	if err = f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id IN (?,?)", r.MarchID, next.MarchID) != 2 {
		t.Fatal("dependency not resolved")
	}
	if scalar(t, db, "SELECT quantity FROM march_troop WHERE march_id=?", r.MarchID) != 4 {
		t.Fatal("outbound defender incorrectly defended")
	}
	if scalar(t, db, "SELECT quantity FROM march_troop WHERE march_id=?", next.MarchID) != 1 {
		t.Fatal("third-city march damaged by attack at home")
	}
}
