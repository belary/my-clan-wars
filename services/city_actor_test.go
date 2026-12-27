package services

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
)

func TestCityActorTurns(t *testing.T) {
	s := GameService{CityActors: true}
	ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
	defer stop()
	enter := func(city, peer int64) *actorTurn {
		t.Helper()
		turn, err := s.enterCities(ctx, 1, city, peer)
		if err != nil {
			t.Fatal(err)
		}
		return turn
	}
	first := enter(1, 2)
	other := enter(3, 4)
	other.finish(true)
	wait, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if _, err := s.enterCities(wait, 1, 2, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("reverse pair admitted", err)
	}
	first.finish(true)
	second := enter(2, 1)
	second.finish(false)
	for i := int64(5); i < maxCityActors+10; i++ {
		enter(i, 0).finish(false)
	}
	if len(s.actors.cities) != maxCityActors || s.actors.idle.Len() != maxCityActors {
		t.Fatal("idle leak")
	}
}

func TestMySQLCityActor(t *testing.T) {
	f, from, to, _, r, wake := marchBattleFixture(t)
	f.s.CityActors = true
	f.clock.Store(r.Preview.Arrival.Unix())
	if err := f.s.HandleWake(t.Context(), wake); err != nil {
		t.Fatal(err)
	}
	pair, err := f.s.enterCities(t.Context(), f.world, to.City, from.City)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{from.City, to.City} {
		if *pair.memory(id) == (citystate.Memory{}) {
			t.Fatal("missing committed state", id)
		}
	}
	pair.finish(false)
	next, err := f.s.enterCities(t.Context(), f.world, from.City, to.City)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{from.City, to.City} {
		if *next.memory(id) != (citystate.Memory{}) {
			t.Fatal("failed pair retained", id)
		}
	}
	next.finish(false)
	if err = f.s.HandleWake(t.Context(), wake); err != nil {
		t.Fatal(err)
	}
}

func TestCityActorDrainAndLease(t *testing.T) {
	s := GameService{CityActors: true}
	ctx := t.Context()
	active, err := s.enterCities(ctx, 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer active.finish(false)
	parent, stop := context.WithCancel(ctx)
	drain, cleanup := DrainContext(parent, time.Second)
	defer cleanup()
	stop()
	if _, err = s.enterCities(WorkContext(drain), 1, 1, 2); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	lost := errors.New("lost lease")
	visit := &scanVisit{admit: func() error { return lost }}
	if _, err = s.enterCities(context.WithValue(ctx, scanVisitKey{}, visit), 1, 2, 3); err != lost {
		t.Fatal(err)
	}
}

func TestMySQLCityActorWarmAuthority(t *testing.T) {
	f, _, to, _, r, wake := marchBattleFixture(t)
	f.s.CityActors = true
	third := addMarchAttacker(t, f, to.City, 4)
	sel := marchSelectionFor(t, f, to.City, 4)
	p, err := f.s.MarchPreview(t.Context(), MarchTarget(third), sel)
	if err != nil || !p.Arrival.Equal(r.Preview.Arrival) {
		t.Fatal(p, err)
	}
	second, err := f.s.March(t.Context(), MarchTarget(third), MarchCommand{MarchSelection: sel, Target: to.City, Request: "actor-authority", Version: p.Version})
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(r.Preview.Arrival.Unix())
	if err = f.s.HandleWake(t.Context(), wake); err != nil {
		t.Fatal(err)
	}
	db := f.s.DB
	rev := scalar(t, db, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", to.City)
	if scalar(t, db, "SELECT COUNT(*) FROM city_troop WHERE city_id=?", to.City) != 0 {
		t.Fatal("expected empty defender")
	}
	// Corrupt an underlying asset WITHOUT changing projection or version.
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,1 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='for_spear'`, to.City, f.world)
	secondWake := Wake{World: f.world, City: to.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE event_type=3 AND subject_id=?", second.MarchID)}
	if err = f.s.HandleWake(t.Context(), secondWake); err == nil {
		t.Fatal("warm Actor accepted corrupt authority")
	}
	if scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id=?", second.MarchID) != 0 || scalar(t, db, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", to.City) != rev {
		t.Fatal("partial commit")
	}
	exec(t, db, "DELETE FROM city_troop WHERE city_id=?", to.City)
	f.clock.Add(1)
	if err = f.s.HandleWake(t.Context(), secondWake); err != nil {
		t.Fatal("repair and re-read", err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id=?", second.MarchID) != 1 {
		t.Fatal("missing repaired battle")
	}
}

func TestMySQLCityActorMaterialVersion(t *testing.T) {
	f, _, to, _, r, _ := marchBattleFixture(t)
	ctx, db := t.Context(), f.s.DB
	var m citystate.Memory
	check := func(expectMismatch bool) {
		t.Helper()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		w, err := lockWorld(ctx, tx, f.world, true)
		if err != nil {
			t.Fatal(err)
		}
		state, err := lockMistRecord(ctx, tx, w, f.world, to.City, true, &m)
		if err != nil {
			t.Fatal(err)
		}
		err = verifyBattleCity(ctx, tx, to.City, state, r.Preview.Arrival, &m)
		if (err != nil) != expectMismatch {
			t.Fatalf("material mismatch=%v: %v", expectMismatch, err)
		}
		if err == nil {
			if err = tx.Commit(); err != nil {
				t.Fatal(err)
			}
		}
	}
	check(false)
	check(false)
	rev := scalar(t, db, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", to.City)
	version := scalar(t, db, "SELECT revision FROM city_actor_material_revision WHERE city_id=?", to.City)
	exec(t, db, "UPDATE city_building SET level=level+1 WHERE city_id=? AND slot_no=1", to.City)
	if scalar(t, db, "SELECT revision FROM city_actor_material_revision WHERE city_id=?", to.City) <= version ||
		scalar(t, db, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", to.City) != rev {
		t.Fatal("independent material version missing")
	}
	check(true)
	exec(t, db, "UPDATE city_building SET level=level-1 WHERE city_id=? AND slot_no=1", to.City)
	check(false)
}
