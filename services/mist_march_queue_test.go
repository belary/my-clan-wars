package services

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

func addMarchCity(t *testing.T, f *fixture, name string) TrainingTarget {
	t.Helper()
	p, err := f.s.CreateDevPlayer(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.s.JoinMist(t.Context(), f.world, p, f.faction, name)
	if err != nil {
		t.Fatal(err)
	}
	return TrainingTarget{f.world, p, c.CityID}
}

func fixtureArrival(t *testing.T, db *sql.DB, world, city, peer, subject int64, at time.Time) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO world_event(world_id,city_id,peer_city_id,event_type,subject_type,subject_id,due_at,priority)
 VALUES(?,?,?,3,2,?,?,40)`, world, city, peer, subject, at)
	if err != nil {
		t.Fatal(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func rebuildMarchHeads(t *testing.T, f *fixture, cities ...int64) {
	t.Helper()
	ctx := t.Context()
	for _, id := range cities {
		tx, err := f.s.DB.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		w, err := lockScope(ctx, tx, f.world, id)
		if err == nil {
			err = w.State.Save(ctx, tx, id, false)
		}
		if err == nil {
			s, e := citystate.Derive(ctx, tx, id, w.State.Economy)
			err = e
			if err == nil {
				var stored time.Time
				err = tx.QueryRowContext(ctx, "SELECT next_event_at FROM city_mist_stock WHERE city_id=?", id).Scan(&stored)
				if err == nil && (!s.Due.Valid || !stored.Equal(s.Due.Time)) {
					err = ErrTime
				}
			}
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
	}
}

func TestMySQLMarchQueue(t *testing.T) {
	f := mistFixture(t)
	f.s.CityActors = true
	db, a := f.s.DB, f.joined.CityID
	b := addMarchCity(t, f, "queue-b")
	c := addMarchCity(t, f, "queue-c")
	d := addMarchCity(t, f, "queue-d")
	build := trainingBuild(t, f, c, SiteCommand{2, "crop", 1})
	at := build.FinishAt
	first := fixtureArrival(t, db, f.world, b.City, c.City, 100001, at)
	second := fixtureArrival(t, db, f.world, a, b.City, 100002, at)
	rebuildMarchHeads(t, f, a, b.City, c.City)
	readHead := func(city int64) event {
		t.Helper()
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		h, err := head(t.Context(), tx, f.world, city, MistRuleset)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	if ha, hb, hc := readHead(a), readHead(b.City), readHead(c.City); ha.ID != second || hb.ID != first ||
		hb.Global || hc.Type != 1 || hb.Peer != c.City {
		t.Fatal(ha, hb, hc)
	}
	f.clock.Store(at.Add(10 * time.Second).Unix())
	if !f.city(t).PendingEvents || !f.city(t).EstimatedAt.Equal(at) {
		t.Fatal("city projection crossed paired head")
	}
	if progressed, err := f.s.processHead(t.Context(), f.world, a, second, "test-wake"); err != nil || !progressed {
		t.Fatal("could not reach earlier build through two arrivals", progressed, err)
	}
	if h := readHead(c.City); h.ID != first || h.Global {
		t.Fatal(h)
	}
	// The arrival remains a barrier in B. Synthetic training and return
	// events at the same second let us verify their relative priority.
	for _, row := range [][3]int{{4, 2, 30}, {2, 1, 20}} {
		exec(t, db, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority)
 VALUES(?,?,?,?,100005,?,?)`, f.world, b.City, row[0], row[1], at, row[2])
		if h := readHead(b.City); h.Type != row[0] {
			t.Fatal(h)
		}
	}
	exec(t, db, "DELETE FROM world_event WHERE world_id=? AND subject_id=100005", f.world)
	stale := readHead(b.City)
	for _, status := range []int{0, 2} {
		exec(t, db, "UPDATE world_event SET status=?,retry_after=? WHERE id=?", status, at.Add(time.Hour), first)
		if _, err := f.s.processHead(t.Context(), f.world, a, 0, "test"); !errors.Is(err, ErrBlocked) {
			t.Fatalf("arrival dependency status %d: %v", status, err)
		}
		visit := &scanVisit{next: stale}
		if _, err := f.s.processHead(context.WithValue(t.Context(), scanVisitKey{}, visit), f.world, b.City, 0, "scan"); !errors.Is(err, ErrBlocked) || visit.next.ID != 0 {
			t.Fatal("stale scan hint crossed barrier", err)
		}
	}
	if _, err := f.order(SiteCommand{2, "crop", 1}, "barrier-new-build"); !errors.Is(err, ErrBlocked) {
		t.Fatal("new order crossed paired head", err)
	}
	if _, err := f.s.Build(t.Context(), d.World, d.Player, d.City, SiteCommand{2, "crop", 1}, "unrelated"); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, db, "SELECT COUNT(*) FROM city_mist_stock WHERE city_id IN (?,?) AND settled_at<=?", a, b.City, at); got != 2 {
		t.Fatal("paired watermark advanced", got)
	}
	exec(t, db, "UPDATE world_event SET status=0,retry_after=NULL WHERE id=?", first)
	exec(t, db, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority)
 VALUES(?,0,1,1,100006,?,10)`, f.world, at)
	if h := readHead(c.City); !h.Global || h.Type != 1 {
		t.Fatal(h)
	}
	if _, err := f.s.processHead(t.Context(), f.world, a, second, "wake"); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
}

func TestMySQLMarchFutureHeadPayment(t *testing.T) {
	f := paidFixture(t)
	db, city := f.s.DB, f.joined.CityID
	other := addMarchCity(t, f, "gold-peer")
	order, err := f.order(SiteCommand{2, "crop", 1}, "gold-with-march")
	if err != nil {
		t.Fatal(err)
	}
	// Source city only participates as the peer. The future arrival may
	// be ahead of the queued building without blocking legal payment now.
	eventID := fixtureArrival(t, db, f.world, other.City, city, 100010, order.StartAt.Add(time.Second))
	rebuildMarchHeads(t, f, city, other.City)
	target := FinishTarget{World: f.world, Player: f.player, City: city, Order: order.ID}
	q, err := f.s.FinishQuote(t.Context(), target)
	if err != nil || !q.Available {
		t.Fatal(q, err)
	}
	if _, err = f.s.FinishNow(t.Context(), target, FinishCommand{Request: "future-arrival-gold", Price: q.Price, Balance: q.Balance, Version: q.Version}); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT status FROM world_event WHERE id=?", eventID) != 0 {
		t.Fatal("payment advanced the future arrival")
	}
	f.clock.Add(1)
	cityState, err := f.s.City(context.Background(), f.world, f.player, city)
	if err != nil || !cityState.PendingEvents || cityState.ActiveOrder != (*models.Order)(nil) {
		t.Fatal(cityState, err)
	}
}

// Compare both status branches against an independent full ordering in
// the same snapshot. A global blocker must not replace a city boundary.
func TestMySQLMarchDeepHead(t *testing.T) {
	f := mistFixture(t)
	ctx, db := t.Context(), f.s.DB
	c, w := f.joined.CityID, f.world
	p := addMarchCity(t, f, "deep-peer").City
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	insert := func(q string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(q, args...); e != nil {
			t.Fatal(e)
		}
	}
	verify := func(city int64) {
		t.Helper()
		h, gotErr := head(ctx, tx, w, city, MistRuleset)
		var want event
		err := tx.QueryRow(`SELECT city_id,peer_city_id,id,subject_id,event_type,subject_type,priority,status,retry_count,due_at,retry_after FROM world_event WHERE world_id=? AND status IN (0,2) AND (city_id IN (0,?) OR peer_city_id=? AND peer_city_id>0) ORDER BY due_at,priority,id LIMIT 1`, w, city, city).Scan(&want.City, &want.Peer, &want.ID, &want.Subject, &want.Type, &want.SubjectType, &want.Priority, &want.Status, &want.Retries, &want.Due, &want.Retry)
		want.Global = err == nil && want.City == 0 && city != 0
		if err != gotErr || h != want {
			t.Fatal("head mismatch", h, want, gotErr, err)
		}
		var s citystate.State
		s.World = w
		if err = s.RefreshBoundary(ctx, tx, city); err != nil {
			t.Fatal(err)
		}
		var due sql.NullTime
		if err = tx.QueryRow("SELECT MIN(due_at) FROM world_event WHERE world_id=? AND status IN (0,2) AND (city_id=? OR peer_city_id=? AND peer_city_id>0)", w, city, city).Scan(&due); err != nil || due != s.Due {
			t.Fatal("boundary mismatch", err)
		}
	}
	verify(c)
	insert(`INSERT INTO world_event(world_id,city_id,peer_city_id,event_type,subject_type,subject_id,due_at,priority)
 SELECT ?,?,?,3,2,900000+id,'2027-01-01',40 FROM map_tile WHERE world_id=? ORDER BY id LIMIT 3000`, w, c, p, w)
	verify(c)
	verify(p)
	insert("UPDATE world_event SET status=2,retry_after='2028-01-01' WHERE world_id=? ORDER BY id LIMIT 1", w)
	verify(c)
	verify(p)
	insert("INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority) VALUES(?,0,1,1,888888,'2026-12-30',10)", w)
	verify(c)
	verify(0)
}
