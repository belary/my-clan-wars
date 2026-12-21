package services

import (
	"reflect"
	"testing"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

// Rebuild independently from business details. Use a single RR snapshot.
func checkStoredCity(t *testing.T, f *fixture, revision int64) {
	t.Helper()
	shadowCity(t, f, revision)
	ctx, id := t.Context(), f.joined.CityID
	tx, err := f.s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var row citystate.Record
	if err = tx.QueryRowContext(ctx, "SELECT "+citystate.Columns+" FROM city_mist_stock s WHERE s.city_id=?", id).Scan(row.Dest()...); err != nil {
		t.Fatal(err)
	}
	if err = row.Decode(); err != nil {
		t.Fatal(err)
	}
	raw, err := models.LoadMist(ctx, tx, id)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := citystate.Derive(ctx, tx, id, raw)
	if err != nil {
		t.Fatal(err)
	}
	expected.Revision = revision
	if !reflect.DeepEqual(row.State, expected) {
		t.Fatalf("city %d state diverged at v%d: stored=%+v details=%+v", id, revision, row.State, expected)
	}
}

func TestCityStateRollback(t *testing.T) {
	f := paidFixture(t)
	db, ctx, id := f.s.DB, t.Context(), f.joined.CityID
	checkStoredCity(t, f, 1)
	order, err := f.order(SiteCommand{2, "crop", 1}, "rollback")
	if err != nil {
		t.Fatal(err)
	}
	checkStoredCity(t, f, 2)
	f.clock.Add(10)
	exec(t, db, `CREATE TRIGGER stop_state BEFORE UPDATE ON city_mist_stock FOR EACH ROW SIGNAL SQLSTATE 'HY000' SET MYSQL_ERRNO=1205,MESSAGE_TEXT='injected'`)
	tx, p := f.stagedDebit(t, order)
	if err = f.s.commitPaidCompletion(ctx, tx, p); !Transient(err) {
		t.Fatal(err)
	}
	checkStoredCity(t, f, 2)
	if scalar(t, db, "SELECT COUNT(*) FROM gold_ledger WHERE reason=3") != 0 || scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE command_type=2") != 0 {
		t.Fatal("partial paid completion")
	}
	f.clock.Store(order.FinishAt.Unix())
	wake := Wake{World: f.world, City: id, Event: scalar(t, db, "SELECT id FROM world_event WHERE city_id=?", id)}
	for i, run := range []func() error{
		func() error { return f.s.HandleWake(ctx, wake) },
		func() error { return f.s.Tick(ctx) },
		func() error { _, e := f.order(SiteCommand{5, "clay", 1}, "catchup"); return e },
	} {
		if err := run(); (i != 1 && !Transient(err)) || (i == 1 && err != nil && !Transient(err)) {
			t.Fatalf("unexpected result at %d: %v", i, err)
		}
		checkStoredCity(t, f, 2)
		if scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND source_type=2", id) != 0 || scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE city_id=? AND status=0", id) != 1 || scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE id=? AND status=0 AND retry_count=0", wake.Event) != 1 {
			t.Fatal("partial event")
		}
	}
	exec(t, db, "DROP TRIGGER stop_state")
	if err = f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	if err = f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	checkStoredCity(t, f, 3)
}

func TestCityStateJoinFailure(t *testing.T) {
	f := mistFixture(t)
	db, ctx := f.s.DB, t.Context()
	p, err := f.s.CreateDevPlayer(ctx, "join-failure")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, `CREATE TRIGGER stop_join BEFORE INSERT ON city_mist_stock FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='injected'`)
	if _, err = f.s.JoinMist(ctx, f.world, p, f.faction, "third"); err == nil {
		t.Fatal("accepted failed state insert")
	}
	if scalar(t, db, "SELECT COUNT(*) FROM world_player WHERE player_id=?", p) != 0 || scalar(t, db, "SELECT COUNT(*) FROM city WHERE world_id=?", f.world) != 2 {
		t.Fatal("partial join")
	}
}
