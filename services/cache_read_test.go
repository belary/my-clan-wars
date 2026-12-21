package services

import (
	"errors"
	"reflect"
	"testing"

	"my-clan-wars/internal/testredis"
)

func TestCityCacheShadow(t *testing.T) {
	f := paidFixture(t)
	r := testredis.Start(t)
	b := testBinding(t, f, r)
	ctx, db, id := t.Context(), f.s.DB, f.joined.CityID
	a := testCache(t, b, r, true)
	if err := a.Enable(ctx, db, ""); err != nil {
		t.Fatal(err)
	}
	f.s.CityCache = testCache(t, b, r, false)
	shadow := func(rev int64) {
		t.Helper()
		_, hit, miss := f.s.CachedCity(ctx, f.player, id, f.s.now())
		if hit || !miss {
			t.Fatal("expected absence after commit", rev)
		}
		current, e := f.s.City(OnCityMiss(ctx), f.world, f.player, id)
		if e != nil {
			t.Fatal(e)
		}
		for range 2 {
			expected, e := f.s.City(ctx, f.world, f.player, id)
			got, hit, _ := f.s.CachedCity(ctx, f.player, id, f.s.now())
			if e != nil || current.ReadRevision != rev || !hit || !reflect.DeepEqual(got, expected) {
				t.Fatalf("shadow v%d hit=%t got=%+v want=%+v err=%v", rev, hit, got, expected, e)
			}
			f.clock.Add(1)
		}
		checkStoredCity(t, f, rev)
	}
	shadow(1)
	if _, hit, _ := f.s.CachedCity(ctx, f.player+100, id, f.s.now()); hit {
		t.Fatal("foreign hit")
	}
	o, e := f.order(SiteCommand{2, "crop", 1}, "farm")
	if e != nil {
		t.Fatal(e)
	}
	shadow(2)
	tx, p := f.stagedDebit(t, o)
	if e = f.s.commitPaidCompletion(ctx, tx, p); e != nil {
		t.Fatal(e)
	}
	shadow(3)
	o, e = f.order(SiteCommand{30, "rally", 1}, "rally")
	if e != nil {
		t.Fatal(e)
	}
	shadow(4)
	f.clock.Store(o.FinishAt.Unix())
	if e = f.s.Tick(ctx); e != nil {
		t.Fatal(e)
	}
	shadow(5)
	o, e = f.order(SiteCommand{5, "clay", 1}, "clay")
	if e != nil {
		t.Fatal(e)
	}
	shadow(6)
	f.clock.Store(o.FinishAt.Unix())
	o, e = f.order(SiteCommand{1, "wood", 1}, "catch")
	if e != nil {
		t.Fatal(e)
	}
	shadow(8)
	f.clock.Store(o.FinishAt.Unix())
	wake := Wake{World: f.world, City: id, Event: scalar(t, db, "SELECT id FROM world_event WHERE city_id=? AND status=0", id)}
	if e = f.s.HandleWake(ctx, wake); e != nil {
		t.Fatal(e)
	}
	shadow(9)
	if e = a.Disable(ctx, db); e != nil {
		t.Fatal(e)
	}
	if _, hit, _ := f.s.CachedCity(ctx, f.player, id, f.s.now()); hit {
		t.Fatal("hit after close")
	}
}

func TestCityCacheWriteBarrier(t *testing.T) {
	f := paidFixture(t)
	r := testredis.Start(t)
	b := testBinding(t, f, r)
	ctx, db, id := t.Context(), f.s.DB, f.joined.CityID
	a := testCache(t, b, r, true)
	if err := a.Enable(ctx, db, ""); err != nil {
		t.Fatal(err)
	}
	p, e := f.s.CreateDevPlayer(ctx, "blocked-join")
	if e != nil {
		t.Fatal(e)
	}
	if _, err := f.s.JoinMist(ctx, f.world, p, f.faction, "new"); !errors.Is(err, ErrCacheGuard) {
		t.Fatal(err)
	}
	if _, err := f.order(SiteCommand{2, "crop", 1}, "guard"); !errors.Is(err, ErrCacheGuard) {
		t.Fatal(err)
	}
	checkStoredCity(t, f, 1)
	f.s.CityCache = testCache(t, b, r, false)
	if _, err := f.s.JoinMist(ctx, f.world, p, f.faction, "new"); err != nil {
		t.Fatal(err)
	}
	// A ticket cannot publish an old snapshot past an uncommitted writer.
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	if _, e = tx.Exec("UPDATE city SET name=name WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	if _, ok := f.s.rebuildCity(ctx, f.world, f.player, id); ok {
		t.Fatal("published past lock")
	}
	tx.Rollback()
	if _, ok := f.s.rebuildCity(ctx, f.world, f.player, id); !ok {
		t.Fatal("rebuild after unlock")
	}
	o, e := f.order(SiteCommand{2, "crop", 1}, "guard")
	if e != nil {
		t.Fatal(e)
	}
	r.Stop()
	f.clock.Add(10)
	debit, paid := f.stagedDebit(t, o)
	if e = f.s.commitPaidCompletion(ctx, debit, paid); !Transient(e) {
		t.Fatal(e)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM gold_ledger WHERE reason=3") != 0 {
		t.Fatal("debit committed")
	}
	f.clock.Store(o.FinishAt.Unix())
	for range 4 {
		if _, e = f.s.ProcessOne(ctx, f.world); !Transient(e) {
			t.Fatal(e)
		}
	}
	if scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE city_id=? AND status=0 AND retry_count=0", id) != 1 {
		t.Fatal("consumed retries")
	}
	checkStoredCity(t, f, 2)
}
