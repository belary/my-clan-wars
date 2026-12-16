package baseline

import (
	"my-clan-wars/services"
	"testing"
	"time"
)

// Time actual full pages of due orders, excluding fixture creation and audit.
func TestLeasePageTiming(t *testing.T) {
	d := pending(t, 3*64, time.Now())
	scanner := services.NewScanner(d.game, 64, 64, 2)
	for page := 1; page <= 3; page++ {
		start := time.Now()
		must(t, scanner.Cities(t.Context()))
		t.Logf("64-city page %d duration=%v", page, time.Since(start))
		if got := d.completed(t); got != page*64 {
			t.Fatalf("completed %d", got)
		}
	}
	d.reconcile(t)
}
