package services

import (
	"context"
	"errors"
	"fmt"
	"my-clan-wars/models"
	"sort"
	"sync"
	"testing"
	"time"
)

func TestMySQLDeliveryRecovery(t *testing.T) {
	f := mistFixture(t)
	db := f.s.DB
	order, err := f.order(SiteCommand{2, "crop", 1}, "first")
	if err != nil {
		t.Fatal(err)
	}
	var msg Wake
	failed := errors.New("broker unavailable")
	sender := func(ctx context.Context, w Wake, due time.Time) error {
		if !due.Equal(order.FinishAt) || w.World != f.world || w.City != f.joined.CityID || w.Event <= 0 {
			t.Fatal(w, due)
		}
		msg = w
		return failed
	}
	if sent, err := f.s.PublishOne(testContext, sender); !sent || !errors.Is(err, failed) {
		t.Fatal(sent, err)
	}
	if sent, err := f.s.PublishOne(testContext, sender); sent || err != nil {
		t.Fatal("backoff ignored")
	}
	if err = f.s.HandleWake(testContext, msg); !errors.Is(err, ErrEarly) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE world_event SET publish_after=UTC_TIMESTAMP(3) WHERE id=?", msg.Event)
	// Emulate an accepted send with a lost confirmation.
	ctx, cancel := context.WithCancel(testContext)
	if _, err = f.s.PublishOne(ctx, func(context.Context, Wake, time.Time) error { cancel(); return nil }); err == nil {
		t.Fatal("cancelled sender committed")
	}
	exec(t, db, "UPDATE world_event SET publish_after=UTC_TIMESTAMP(3) WHERE id=?", msg.Event)
	sent, err := f.s.PublishOne(testContext, func(_ context.Context, w Wake, _ time.Time) error {
		if w != msg {
			t.Fatal("changed id on redelivery")
		}
		return nil
	})
	if !sent || err != nil || scalar(t, db, "SELECT publish_attempts FROM world_event WHERE id=? AND published_at IS NOT NULL AND publish_after IS NULL", msg.Event) != 3 {
		t.Fatal(sent, err)
	}
	f.clock.Store(order.FinishAt.Unix())
	// A different queue must never consume this event.
	wrong := msg
	wrong.Event += 999
	if err = f.s.HandleWake(testContext, wrong); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if f.city(t).ActiveOrder == nil {
		t.Fatal("unknown delivery changed state")
	}
	// HTTP catch-up competes with redeliveries and a sweep at the due second.
	var group sync.WaitGroup
	for i := 0; i < 12; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			var e error
			switch i {
			case 0:
				_, e = f.order(SiteCommand{5, "clay", 1}, "next")
			case 1:
				e = f.s.Tick(testContext)
			default:
				e = f.s.HandleWake(testContext, msg)
			}
			if e != nil {
				t.Error(e)
			}
		}()
	}
	group.Wait()
	checkStoredCity(t, f, 4)
	after := f.city(t)
	if after.ActiveOrder == nil || after.ActiveOrder.ID == order.ID || scalar(t, db, "SELECT status FROM game_order WHERE id=?", order.ID) != 1 || after.Economy.Balance.Wood != 600*models.Unit+500000 {
		t.Fatal(after.ActiveOrder, after.Economy)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE source_type=2 AND source_id=?", msg.Event) != 4 {
		t.Fatal("duplicate income")
	}
	f.clock.Add(999)
	if err = f.s.HandleWake(testContext, msg); err != nil || f.city(t).ActiveOrder == nil {
		t.Fatal("old duplicate advanced another event")
	}
	if err = f.s.Tick(testContext); err != nil || f.city(t).ActiveOrder != nil {
		t.Fatal("missing-message recovery failed", err)
	}
}

func TestMySQLCityLockIsolation(t *testing.T) {
	f := mistFixture(t)
	db := f.s.DB
	other, err := f.s.CreateDevPlayer(testContext, "mist-neighbour")
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.s.JoinMist(testContext, f.world, other, f.faction, "邻村")
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.order(SiteCommand{2, "crop", 1}, "first")
	if err != nil {
		t.Fatal(err)
	}
	held, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback()
	if _, err = lockScope(testContext, held, f.world, f.joined.CityID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(testContext, 2*time.Second)
	defer cancel()
	_, err = f.s.Build(ctx, f.world, other, second.CityID, SiteCommand{2, "crop", 1}, "second")
	if err != nil {
		t.Fatal("second city blocked", err)
	}
	held.Rollback()
	f.clock.Store(first.FinishAt.Unix())
	exec(t, db, "UPDATE world_event SET status=2 WHERE city_id=?", f.joined.CityID)
	if _, err = f.order(SiteCommand{5, "clay", 1}, "blocked"); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	if err = f.s.Tick(testContext); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT status FROM game_order WHERE city_id=?", second.CityID) != 1 || f.city(t).ActiveOrder == nil {
		t.Fatal("cross-city blocking")
	}
	// Simulate out-of-order delivery behind a terminal queue head.
	exec(t, db, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,priority,due_at) VALUES(?,?,2,1,99999,20,?)`, f.world, f.joined.CityID, first.FinishAt)
	later := scalar(t, db, "SELECT id FROM world_event WHERE subject_id=99999")
	if err = f.s.HandleWake(testContext, Wake{f.world, f.joined.CityID, later}); !errors.Is(err, ErrBlocked) {
		t.Fatal("terminal head skipped", err)
	}
}

func TestMySQLCityBurst(t *testing.T) {
	f := mistFixture(t)
	const n = 32
	var owners, cities [n]int64
	for i := range cities {
		name := fmt.Sprintf("burst-%d", i)
		p, err := f.s.CreateDevPlayer(testContext, name)
		if err != nil {
			t.Fatal(err)
		}
		joined, err := f.s.JoinMist(testContext, f.world, p, f.faction, name)
		if err != nil {
			t.Fatal(err)
		}
		owners[i], cities[i] = p, joined.CityID
	}
	burst := func(label string, count int, run func(int) error) {
		times := make([]time.Duration, count)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range times {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				begin := time.Now()
				if err := run(i % n); err != nil {
					t.Error(err)
				}
				times[i] = time.Since(begin)
			}()
		}
		begin := time.Now()
		close(start)
		wg.Wait()
		sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
		t.Logf("%s n=%d total=%v p95=%v", label, count, time.Since(begin), times[(95*count+99)/100-1])
	}
	burst("build", n, func(i int) error {
		_, err := f.s.Build(testContext, f.world, owners[i], cities[i], SiteCommand{2, "crop", 1}, "request")
		return err
	})
	var events [n]int64
	for i, id := range cities {
		events[i] = scalar(t, f.s.DB, "SELECT id FROM world_event WHERE city_id=?", id)
	}
	f.clock.Add(150)
	burst("due with triplicate delivery", 3*n, func(i int) error { return f.s.HandleWake(testContext, Wake{f.world, cities[i], events[i]}) })
	for _, query := range []string{
		"SELECT COUNT(*) FROM game_order WHERE world_id=? AND status=1",
		"SELECT COUNT(*) FROM world_event WHERE world_id=? AND status=1",
		"SELECT COUNT(*) FROM resource_ledger WHERE world_id=? AND reason=2 AND resource_type=6",
		"SELECT COUNT(*) FROM resource_ledger WHERE world_id=? AND source_type=2 AND resource_type=6",
	} {
		if got := scalar(t, f.s.DB, query, f.world); got != n {
			t.Fatal(query, got)
		}
	}
}
