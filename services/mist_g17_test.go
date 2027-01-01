package services

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"my-clan-wars/models"
	"my-clan-wars/settings"
)

func g17Place(t *testing.T, f *fixture, city TrainingTarget, x, y int) {
	t.Helper()
	exec(t, f.s.DB, "UPDATE map_tile SET can_found_city=1 WHERE world_id=? AND x=? AND y=?", f.world, x, y)
	exec(t, f.s.DB, "UPDATE city SET tile_id=(SELECT id FROM map_tile WHERE world_id=? AND x=? AND y=?) WHERE id=?", f.world, x, y, city.City)
}

func g17Selection(target int64, inf, cav int64) TroopTransferSelection {
	p := TroopTransferSelection{Target: target}
	if inf > 0 {
		p.Troops = append(p.Troops, MarchTroopSelection{"obs_shield", inf})
	}
	if cav > 0 {
		p.Troops = append(p.Troops, MarchTroopSelection{"obs_light_cav", cav})
	}
	return p
}

func g17Fixture(t *testing.T) siegeFixture {
	t.Helper()
	f := newSiegeFixture(t)
	db := f.s.DB
	g17Place(t, f.fixture, f.owner, 30, 30)
	g17Place(t, f.fixture, f.branch, 33, 30)
	exec(t, db, "UPDATE city_building SET level=3 WHERE city_id IN (?,?) AND slot_no=2", f.owner.City, f.branch.City)
	g16Roster(t, f.fixture, f.owner, 6, 5)
	g16Roster(t, f.fixture, f.branch, 2, 0)
	return f
}

func TestMySQLG17Preview(t *testing.T) {
	f := g17Fixture(t)
	db := f.s.DB
	ctx := t.Context()
	revision := scalar(t, db, "SELECT SUM(read_rev) FROM city_mist_stock")
	events := scalar(t, db, "SELECT COUNT(*) FROM world_event")
	commands := scalar(t, db, "SELECT COUNT(*) FROM command_request")
	q, err := f.s.PreviewTroopTransfer(ctx, f.owner, g17Selection(f.branch.City, 0, 1))
	if err != nil || q.Seconds != 1080 || q.Upkeep != 2*models.Unit {
		t.Fatalf("%+v %v", q, err)
	}
	p := g17Selection(f.branch.City, 2, 1)
	q, err = f.s.PreviewTroopTransfer(ctx, f.owner, p)
	if err != nil || q.Seconds != 1800 || q.Upkeep != 4*models.Unit || q.Available < q.Upkeep || len(q.Troops) != 2 {
		t.Fatalf("%+v %v", q, err)
	}
	p.Troops[0], p.Troops[1] = p.Troops[1], p.Troops[0]
	swapped, err := f.s.PreviewTroopTransfer(ctx, f.owner, p)
	if err != nil || swapped.Version != q.Version {
		t.Fatal(swapped, err)
	}
	if _, err = f.s.PreviewTroopTransfer(ctx, f.first, p); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = f.s.PreviewTroopTransfer(ctx, f.owner, g17Selection(f.branch.City, 7, 0)); !errors.Is(err, ErrMarchTroops) {
		t.Fatal(err)
	}
	if revision != scalar(t, db, "SELECT SUM(read_rev) FROM city_mist_stock") ||
		events != scalar(t, db, "SELECT COUNT(*) FROM world_event") ||
		commands != scalar(t, db, "SELECT COUNT(*) FROM command_request") {
		t.Fatal("preview mutated state")
	}
	exec(t, db, "UPDATE city_mist_stock SET crop_rate=? WHERE city_id=?", 5*models.Unit, f.branch.City)
	if _, err = f.s.PreviewTroopTransfer(ctx, f.owner, p); err != nil {
		t.Fatal("exact crop capacity", err)
	}
	exec(t, db, "UPDATE city_mist_stock SET crop_rate=? WHERE city_id=?", 5*models.Unit-1, f.branch.City)
	if q, err = f.s.PreviewTroopTransfer(ctx, f.owner, p); err != nil || q.Shortfall != 1 || q.Version != "" {
		t.Fatal("crop limit", q, err)
	}
}

func g17Command(t *testing.T, f siegeFixture, inf, cav int64, key string) (TroopTransferCommand, TroopTransferQuote) {
	t.Helper()
	p := g17Selection(f.branch.City, inf, cav)
	q, err := f.s.PreviewTroopTransfer(t.Context(), f.owner, p)
	if err != nil || q.Version == "" {
		t.Fatal(q, err)
	}
	return TroopTransferCommand{p, key, q.Version}, q
}

func g17Wake(t *testing.T, f siegeFixture, trip TroopTransfer, kind int) Wake {
	t.Helper()
	var wake Wake
	wake.World = f.world
	err := f.s.DB.QueryRow("SELECT id,city_id FROM world_event WHERE world_id=? AND subject_type=6 AND subject_id=? AND event_type=?", f.world, trip.ID, kind).Scan(&wake.Event, &wake.City)
	if err != nil {
		t.Fatal(err)
	}
	return wake
}

func TestMySQLG17Settlement(t *testing.T) {
	t.Run("shared_garrison", func(t *testing.T) {
		f := g17Fixture(t)
		ctx, db := t.Context(), f.s.DB
		cmd, _ := g17Command(t, f, 6, 0, "g17-racing-transfer")
		sel := marchSelectionFor(t, f.fixture, f.first.City, 6)
		q, err := f.s.MarchPreview(ctx, MarchTarget(f.owner), sel)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var marchErr, transferErr error
		wg.Go(func() {
			_, marchErr = f.s.March(ctx, MarchTarget(f.owner), MarchCommand{MarchSelection: sel, Target: q.Target, Request: "g17-racing-march", Version: q.Version})
		})
		wg.Go(func() {
			_, transferErr = f.s.StartTroopTransfer(ctx, f.owner, cmd)
		})
		wg.Wait()
		if (marchErr == nil) == (transferErr == nil) {
			t.Fatal(marchErr, transferErr)
		}
		if n := scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE request_id IN (?,?)", "g17-racing-march", "g17-racing-transfer"); n != 1 {
			t.Fatal(n)
		}
		if n := scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", f.owner.City); n != 5 {
			t.Fatal(n)
		}
	})

	t.Run("stationed", func(t *testing.T) {
		f := g17Fixture(t)
		ctx, db := t.Context(), f.s.DB
		cmd, q := g17Command(t, f, 2, 1, "g17-mixed")
		count := func(city int64) int64 {
			return scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", city)
		}
		rate := func(city int64) int64 {
			return scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", city)
		}
		exec(t, db, `CREATE TRIGGER fail_transfer_arrival BEFORE INSERT ON world_event FOR EACH ROW
 SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fixture event failure'`)
		if _, err := f.s.StartTroopTransfer(ctx, f.owner, cmd); err == nil {
			t.Fatal("accepted before event write")
		}
		if count(f.owner.City) != 11 || scalar(t, db, "SELECT COUNT(*) FROM mist_troop_transfer") != 0 ||
			scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE request_id=?", cmd.Request) != 0 {
			t.Fatal("partial send")
		}
		exec(t, db, "DROP TRIGGER fail_transfer_arrival")
		trip, err := f.s.StartTroopTransfer(ctx, f.owner, cmd)
		if err != nil || !trip.Arrival.Equal(q.Arrival) || count(f.owner.City) != 8 ||
			rate(f.owner.City) != q.SourceNet || rate(f.branch.City) != q.TargetNet {
			t.Fatal(trip, err)
		}
		if replay, err := f.s.StartTroopTransfer(ctx, f.owner, cmd); err != nil || !reflect.DeepEqual(replay, trip) {
			t.Fatal(replay, err)
		}
		conflict := cmd
		conflict.Version = "different"
		if _, err := f.s.StartTroopTransfer(ctx, f.owner, conflict); !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
		if _, err := f.s.PreviewTroopTransfer(ctx, f.owner, g17Selection(f.branch.City, 1, 0)); !errors.Is(err, ErrTransferBusy) {
			t.Fatal(err)
		}
		exec(t, db, "UPDATE game_world SET march_enabled=0 WHERE id=?", f.world)
		f.clock.Store(trip.Arrival.Unix())
		wake := g17Wake(t, f, trip, transferArrivalEvent)
		for range 2 {
			if err := f.s.HandleWake(ctx, wake); err != nil {
				t.Fatal(err)
			}
		}
		if count(f.owner.City) != 8 || count(f.branch.City) != 5 ||
			rate(f.owner.City) != q.SourceNet+q.Upkeep || rate(f.branch.City) != q.TargetNet-q.Upkeep {
			t.Fatal("incorrect garrison or upkeep after landing")
		}
		if n := scalar(t, db, `SELECT g.quantity FROM city_troop g JOIN cfg_troop t ON t.id=g.troop_type_id
 WHERE g.city_id=? AND t.code='obs_light_cav'`, f.branch.City); n != 1 {
			t.Fatal("incorrect cavalry", n)
		}
		trips, err := f.s.TroopTransfers(ctx, f.branch)
		if err != nil || len(trips) != 1 || trips[0].Status != "stationed" ||
			scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE subject_type=6 AND event_type=12") != 0 {
			t.Fatal(trips, err)
		}
		exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
		if q, err := f.s.MarchPreview(ctx, MarchTarget(f.branch), marchSelectionFor(t, f.fixture, f.first.City, 4)); err != nil {
			t.Fatal("could not use own stationed troops", q, err)
		}
	})

	t.Run("return_for_crop", func(t *testing.T) {
		f := g17Fixture(t)
		ctx, db := t.Context(), f.s.DB
		exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,id,19,1 FROM cfg_building WHERE ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?) AND code='barracks'`, f.branch.City, f.world)
		exec(t, db, "UPDATE game_world SET training_enabled=1 WHERE id=?", f.world)
		rebuildAidCity(t, f.fixture, f.branch.City)
		net := scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", f.branch.City)
		g16Roster(t, f.fixture, f.branch, 2+int(net/models.Unit)-12, 0)
		cmd, q := g17Command(t, f, 0, 5, "g17-crop-return")
		trip, err := f.s.StartTroopTransfer(ctx, f.owner, cmd)
		if err != nil {
			t.Fatal(err)
		}
		f.clock.Store(trip.Arrival.Add(-time.Minute).Unix())
		_, training := orderTroops(t, f.fixture, f.branch, "obs_shield", "g17-local-training", 2)
		if !training.Order.Finish.After(trip.Arrival) {
			t.Fatal(training)
		}
		f.clock.Store(trip.Arrival.Unix())
		if err := f.s.HandleWake(ctx, g17Wake(t, f, trip, transferArrivalEvent)); err != nil {
			t.Fatal(err)
		}
		trips, err := f.s.TroopTransfers(ctx, f.owner)
		if err != nil || len(trips) != 1 || trips[0].Status != "returning" || trips[0].Reason != "insufficient_crop" ||
			trips[0].Return == nil || !trips[0].Return.Equal(trip.Arrival.Add(18*time.Minute)) {
			t.Fatal(trips, err)
		}
		f.clock.Store(trips[0].Return.Unix())
		wake := g17Wake(t, f, trip, transferReturnEvent)
		for range 2 {
			if err := f.s.HandleWake(ctx, wake); err != nil {
				t.Fatal(err)
			}
		}
		if cavalry := scalar(t, db, `SELECT COALESCE(SUM(g.quantity),0) FROM city_troop g
 JOIN cfg_troop t ON t.id=g.troop_type_id WHERE g.city_id=? AND t.code='obs_light_cav'`, f.owner.City); cavalry != 5 ||
			scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", f.owner.City) != q.SourceNet ||
			scalar(t, db, "SELECT COUNT(*) FROM mist_troop_transfer WHERE status='returned' AND active_member_id IS NULL") != 1 {
			t.Fatal("return did not restore the original roster or end the transfer")
		}
	})
}

type g17Version30FS struct{ fs.FS }

func (src g17Version30FS) Open(name string) (fs.File, error) {
	if name == "000031_mist_troop_transfer.up.sql" {
		return nil, fs.ErrNotExist
	}
	return src.FS.Open(name)
}

// The current service seeds legacy data while its new read projection sees an
// empty view. Drop the view before applying DDL to the actual legacy schema.
const emptyTransferView = `CREATE OR REPLACE VIEW mist_troop_transfer AS
 SELECT CAST(NULL AS UNSIGNED) AS world_id, CAST(NULL AS UNSIGNED) AS source_city_id,
 CAST(NULL AS UNSIGNED) AS upkeep, CAST(NULL AS DATETIME) AS settled_at WHERE FALSE`

func TestMySQLG17Upgrade(t *testing.T) {
	ctx := t.Context()
	source := os.DirFS("../migrations")
	base := mistFixtureWithMigrations(t, func(db *sql.DB) error {
		if err := settings.MigrateFS(ctx, db, g17Version30FS{source}); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		_, err := db.Exec(emptyTransferView)
		return err
	})
	f := prepareAidCities(t, base, governanceTarget(base))
	f.clock.Add(24 * 3600)
	cmd, quote := f.quote(t, f.a, 2)
	cmd.Quote = quote.Version
	team, err := f.s.ChangeReinforcement(ctx, f.a, cmd)
	if err != nil {
		t.Fatal(err)
	}
	db := f.s.DB
	if n := scalar(t, db, "SELECT MAX(version) FROM schema_migration"); n != 30 {
		t.Fatal(n)
	}
	exec(t, db, "DROP VIEW mist_troop_transfer")
	for range 2 {
		if err := settings.MigrateFS(ctx, db, source); err != nil {
			t.Fatal(err)
		}
	}
	if n := scalar(t, db, "SELECT MAX(version) FROM schema_migration"); n != settings.SchemaVersion {
		t.Fatal(n)
	}
	f.clock.Store(team.Return.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM city_reinforcement WHERE id=? AND settled_at=?", team.ID, team.Return); n != 1 {
		t.Fatal(n)
	}
}
