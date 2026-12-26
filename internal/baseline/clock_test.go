package baseline

import (
	"context"
	"errors"
	"my-clan-wars/internal/health"
	"my-clan-wars/models"
	"my-clan-wars/services"
	"os"
	"testing"
	"time"
)

func TestClockBrokerUTC(t *testing.T) {
	if os.Getenv("SLG_TEST_PULSAR_URL") != "pulsar://127.0.0.1:6650" {
		t.Skip("requires local standalone Pulsar")
	}
	d := newDataset(t, 1, time.Now().UTC().Truncate(time.Second))
	c := &health.Clock{}
	c.ProbeBroker(t.Context(), d.game.DB, "http://127.0.0.1:8080/admin/v2/brokers/health")
	must(t, health.DatabaseWithClock(d.game.DB, c)(t.Context()))
	n, b, blocked := c.Snapshot()
	t.Logf("node=%+v broker=%+v", n, b)
	if blocked || b.State != "ok" || n.State != "ok" {
		t.Fatal("expected calibrated clocks")
	}
}
func TestClockSettlement(t *testing.T) {
	ctx := t.Context()
	d := pending(t, 1, time.Now().Add(-time.Minute))
	g, s := d.game, d.cities[0]
	c := &health.Clock{}
	g.CheckUTC = c.Check
	wake := services.Wake{World: d.world, City: s.city}
	must(t, g.DB.QueryRow("SELECT id FROM world_event WHERE city_id=?", s.city).Scan(&wake.Event))
	for _, shift := range []time.Duration{5 * time.Minute, -5 * time.Minute} {
		g.Now = func() time.Time { return time.Now().Add(shift) }
		if !errors.Is(g.HandleWake(ctx, wake), services.ErrClock) {
			t.Fatal("skew accepted")
		}
		if _, err := g.PublishOne(ctx, func(_ context.Context, _ services.Wake, _ time.Time) error { t.Fatal("published"); return nil }); !errors.Is(err, services.ErrClock) {
			t.Fatal(err)
		}
	}
	calls := 0
	g.Now = func() time.Time {
		calls++
		if calls > 2 {
			return time.Now().Add(-time.Minute)
		}
		return time.Now()
	}
	if !errors.Is(g.HandleWake(ctx, wake), services.ErrClock) {
		t.Fatal("precommit rollback missed")
	}
	var at time.Time
	var status, retries, claims int
	must(t, g.DB.QueryRow("SELECT settled_at,status,retry_count,publish_attempts FROM city_mist_stock JOIN world_event USING(city_id) WHERE city_id=?", s.city).Scan(&at, &status, &retries, &claims))
	if !at.Equal(s.order.StartAt) || status != 0 || retries != 0 || claims != 0 {
		t.Fatal(at, status, retries, claims)
	}
	g.Now = time.Now
	must(t, g.HandleWake(ctx, wake))
	must(t, g.HandleWake(ctx, wake))
	d.reconcile(t)
}

type skewAfterLock struct {
	*recorder
	shifted bool
}

func (r *skewAfterLock) Duration(name string, d time.Duration) {
	if name == "lock_queries" {
		r.shifted = true
	}
	r.recorder.Duration(name, d)
}

func TestClockCommand(t *testing.T) {
	ctx := t.Context()
	d := newDataset(t, 1, time.Now().UTC().Truncate(time.Second).Add(-time.Minute))
	g, s := d.game, d.cities[0]
	c := &health.Clock{}
	g.CheckUTC = c.Check
	observer := &skewAfterLock{recorder: newRecorder()}
	g.Observer = observer
	g.Now = func() time.Time {
		if observer.shifted {
			return time.Now().Add(5 * time.Second)
		}
		return time.Now()
	}
	if _, err := d.build(ctx, 0); !errors.Is(err, services.ErrClock) || !observer.shifted {
		t.Fatal("lock boundary", err)
	}
	g.Observer = nil
	calls := 0
	g.Now = func() time.Time {
		calls++
		if calls >= 3 {
			return time.Now().Add(time.Minute)
		}
		return time.Now()
	}
	if _, err := d.build(ctx, 0); !errors.Is(err, services.ErrClock) {
		t.Fatal(err)
	}
	var stock models.Goods
	must(t, g.DB.QueryRow("SELECT wood,clay,iron,crop FROM city_mist_stock WHERE city_id=?", s.city).Scan(&stock.Wood, &stock.Clay, &stock.Iron, &stock.Crop))
	if stock != s.opening {
		t.Fatal(stock)
	}
	g.Now = time.Now
	o, err := d.build(ctx, 0)
	must(t, err)
	// Simulate a database clock behind a previously committed watermark.
	future := o.StartAt.Add(time.Minute)
	_, err = g.DB.Exec("UPDATE city_mist_stock SET settled_at=? WHERE city_id=?", future, s.city)
	must(t, err)
	d.cities[0].request = "after-regression"
	if _, err = d.build(ctx, 0); !errors.Is(err, services.ErrTime) {
		t.Fatal(err)
	}
	var after time.Time
	must(t, g.DB.QueryRow("SELECT settled_at FROM city_mist_stock WHERE city_id=?", s.city).Scan(&after))
	if !after.Equal(future) {
		t.Fatal(after)
	}
}

func TestClockEarlyWake(t *testing.T) {
	d := pendingAt(t, 1, func() time.Time { return time.Now().Add(9 * time.Second) })
	g, s := d.game, d.cities[0]
	c := &health.Clock{}
	g.CheckUTC = c.Check
	w := services.Wake{World: d.world, City: s.city}
	must(t, g.DB.QueryRow("SELECT id FROM world_event WHERE city_id=?", s.city).Scan(&w.Event))
	time.Sleep(time.Until(s.order.FinishAt.Add(-time.Second)))
	g.Now = func() time.Time { return time.Now().Add(1500 * time.Millisecond) }
	if !g.Now().After(s.order.FinishAt) || !errors.Is(g.HandleWake(t.Context(), w), services.ErrEarly) {
		t.Fatal("fast node crossed due time")
	}
	time.Sleep(time.Until(s.order.FinishAt.Add(100 * time.Millisecond)))
	g.Now = time.Now
	must(t, g.HandleWake(t.Context(), w))
	d.reconcile(t)
}
