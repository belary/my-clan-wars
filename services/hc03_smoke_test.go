//go:build hc03

package services

import (
	"testing"
	"time"
)

func TestHC03Smoke(t *testing.T) {
	hcGate(t)
	for _, control := range []bool{false, true} {
		a := newArena(t, 2, "high", control)
		a.restore(t)
		due := time.Now().UTC().Truncate(time.Second).Add(time.Second * 2)
		a.shift(t, due)
		hcCompare(t, a.ref[0], a.snapshot(t, due.Sub(a.due)))
		a.clock.Store(due.Unix())
		hcMust(t, a.s.Tick(t.Context()))
		hcCompare(t, a.ref[1], a.snapshot(t, due.Sub(a.due)))
		a.returns(t, due)
		hcCompare(t, a.ref[2], a.snapshot(t, due.Sub(a.due)))
	}
}
