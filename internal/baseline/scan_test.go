package baseline

import (
	"my-clan-wars/services"
	"testing"
	"time"
)

func TestScanPages(t *testing.T) {
	ctx := t.Context()
	d := pending(t, 6, time.Now())
	g := d.game
	scanner := services.NewScanner(g, 2, 1, 2)
	first := d.cities[0]
	// Hold the smallest queue outside the first page until the cursor passes it.
	change := func(at time.Time) {
		_, err := g.DB.Exec("UPDATE world_event SET due_at=? WHERE city_id=?", at, first.city)
		must(t, err)
	}
	change(first.order.FinishAt.Add(time.Hour))
	check := func(n int) {
		var got int
		must(t, g.DB.QueryRow("SELECT COUNT(*) FROM world_event WHERE world_id=? AND status=1", d.world).Scan(&got))
		if got != n {
			t.Fatalf("completed %d, expected %d", got, n)
		}
	}
	must(t, scanner.Legacy(ctx))
	check(0)
	must(t, scanner.Cities(ctx))
	check(2)
	change(first.order.FinishAt)
	must(t, scanner.Cities(ctx))
	check(4)
	must(t, scanner.Cities(ctx))
	check(5)
	must(t, scanner.Cities(ctx))
	check(6)
	d.reconcile(t)
}
