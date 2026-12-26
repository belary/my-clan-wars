package baseline

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"my-clan-wars/services"
	"my-clan-wars/worker"
)

func pending(t *testing.T, n int, due time.Time) *dataset {
	return pendingAt(t, n, func() time.Time { return due })
}

// For early delivery probes start the lead time after migrations, which
// can exceed the entire early window on a busy disk.
func pendingAt(t *testing.T, n int, deadline func() time.Time) *dataset {
	g, dsn := migratedGame(t)
	due := deadline()
	start := due.UTC().Truncate(time.Second).Add(-150 * time.Second)
	d := seedDataset(t, g, dsn, n, start)
	for i := range d.cities {
		o, err := d.build(t.Context(), i)
		must(t, err)
		d.cities[i].order = o
	}
	d.game.Now = time.Now
	return d
}

func eventually(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	end := time.Now().Add(timeout)
	for !check() {
		if time.Now().After(end) {
			t.Fatal("condition not met within", timeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (d *dataset) published(t *testing.T) int {
	var n int
	must(t, d.game.DB.QueryRow("SELECT COUNT(*) FROM world_event WHERE world_id=? AND published_at IS NOT NULL", d.world).Scan(&n))
	return n
}

func TestSlowPublishers(t *testing.T) {
	const events = 16
	d := pending(t, events, time.Now())
	for _, slots := range []int{1, 2, 4} {
		_, err := d.game.DB.Exec("UPDATE world_event SET published_at=NULL,publish_after=UTC_TIMESTAMP(3) WHERE world_id=?", d.world)
		must(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		var mu sync.Mutex
		seen := map[int64]int{}
		active, peak, inUse := 0, 0, -1
		ready := make(chan struct{})
		send := func(ctx context.Context, w services.Wake, _ time.Time) error {
			mu.Lock()
			active++
			seen[w.Event]++
			if active == slots && peak < slots {
				inUse = d.game.DB.Stats().InUse
				close(ready)
			}
			peak = max(peak, active)
			mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ready:
			}
			time.Sleep(30 * time.Millisecond)
			mu.Lock()
			active--
			mu.Unlock()
			return nil
		}
		start := time.Now()
		var wg sync.WaitGroup
		wg.Go(func() { worker.RunPublishers(ctx, d.game, send, slots) })
		select {
		case <-ctx.Done():
			cancel()
			wg.Wait()
			t.Fatal("slots not occupied")
		case <-ready:
		}
		eventually(t, 4*time.Second, func() bool { return d.published(t) == events })
		cancel()
		wg.Wait()
		t.Logf("slots=%d elapsed=%v peak=%d held=%d", slots, time.Since(start), peak, inUse)
		if len(seen) != events || peak != slots || inUse != 0 {
			t.Fatal(seen, peak, inUse)
		}
		for _, n := range seen {
			if n != 1 {
				t.Fatal("duplicate send")
			}
		}
	}
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)
}

func TestStaleReceipt(t *testing.T) {
	d := pending(t, 1, time.Now())
	ctx := t.Context()
	late := errors.New("late failure")
	_, err := d.game.PublishOne(ctx, func(ctx context.Context, w services.Wake, _ time.Time) error {
		_, err := d.game.DB.Exec("UPDATE world_event SET publish_after=UTC_TIMESTAMP(3) WHERE id=?", w.Event)
		must(t, err)
		sent, err := d.game.PublishOne(ctx, func(context.Context, services.Wake, time.Time) error { return nil })
		must(t, err)
		if !sent {
			t.Fatal("no takeover")
		}
		return late
	})
	if !errors.Is(err, late) {
		t.Fatal(err)
	}
	var ok bool
	must(t, d.game.DB.QueryRow("SELECT published_at IS NOT NULL AND publish_after IS NULL AND publish_attempts=2 FROM world_event WHERE world_id=?", d.world).Scan(&ok))
	if !ok {
		t.Fatal("stale receipt overwrote new attempt")
	}
	must(t, d.game.Tick(ctx))
	d.reconcile(t)
}

// A synthetic lease expiry isolates the successful-send CAS predicate. The
// two-node D6 rehearsal separately waits for the real 30-second lease.
func TestStaleSuccessfulReceipt(t *testing.T) {
	d := pending(t, 1, time.Now())
	r := newRecorder()
	d.game.Observer = r
	var newer time.Time
	_, err := d.game.PublishOne(t.Context(), func(ctx context.Context, w services.Wake, _ time.Time) error {
		_, err := d.game.DB.Exec("UPDATE world_event SET publish_after=UTC_TIMESTAMP(3) WHERE id=?", w.Event)
		must(t, err)
		sent, err := d.game.PublishOne(ctx, func(context.Context, services.Wake, time.Time) error { return nil })
		must(t, err)
		if !sent {
			t.Fatal("no newer send")
		}
		must(t, d.game.DB.QueryRow("SELECT published_at FROM world_event WHERE id=?", w.Event).Scan(&newer))
		// Ensure an unguarded late success would visibly change the millisecond receipt.
		time.Sleep(10 * time.Millisecond)
		return nil
	})
	must(t, err)
	var published time.Time
	var attempts int
	must(t, d.game.DB.QueryRow("SELECT published_at,publish_attempts FROM world_event WHERE world_id=?", d.world).Scan(&published, &attempts))
	if attempts != 2 || !published.Equal(newer) || r.count("publish_stale_receipt") != 1 || r.count("publish_receipt") != 1 {
		t.Fatal("late success overwrote newer receipt", attempts, r.count("publish_stale_receipt"))
	}
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)
}
