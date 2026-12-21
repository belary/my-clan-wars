package services

import (
	"reflect"
	"testing"
	"time"
)

// Bracket the detail read by revisions to avoid comparing different commits.
func shadowCity(t *testing.T, f *fixture, rev int64) {
	t.Helper()
	ctx, id := t.Context(), f.joined.CityID
	for range 3 {
		v := scalar(t, f.s.DB, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", id)
		second := f.s.now()
		details, err := f.s.cityDetails(ctx, f.world, f.player, id, true)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := f.s.readCityState(ctx, f.world, f.player, id)
		if err != nil {
			t.Fatal(err)
		}
		if v != stored.ReadRevision || !second.Equal(f.s.now()) {
			continue
		}
		details.ReadRevision = v
		if v != rev || !reflect.DeepEqual(details, stored) {
			t.Fatalf("V%d: detail=%+v stored=%+v", v, details, stored)
		}
		return
	}
	t.Fatal("unable to compare the same revision and second")
}

func TestCityStateShadow(t *testing.T) {
	f := paidFixture(t)
	shadowCity(t, f, 1)
	o, err := f.order(SiteCommand{2, "crop", 1}, "farm")
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Add(90)
	shadowCity(t, f, 2)
	exec(t, f.s.DB, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority,retry_after,status)
 VALUES(?,0,2,1,987654320,?,20,?,2)`, f.world, o.StartAt.Add(30*time.Second), o.FinishAt)
	shadowCity(t, f, 2)
	exec(t, f.s.DB, "DELETE FROM world_event WHERE subject_id=987654320")
	tx, p := f.stagedDebit(t, o)
	if err = f.s.commitPaidCompletion(t.Context(), tx, p); err != nil {
		t.Fatal(err)
	}
	shadowCity(t, f, 3)
	f.clock.Add(2)
	newBuild, err := f.order(SiteCommand{30, "rally", 1}, "rally")
	if err != nil {
		t.Fatal(err)
	}
	shadowCity(t, f, 4)
	f.clock.Store(newBuild.FinishAt.Unix())
	shadowCity(t, f, 4)
	if err = f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	shadowCity(t, f, 5)
}
