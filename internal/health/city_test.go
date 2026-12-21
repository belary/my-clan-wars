package health

import (
	"context"
	"testing"
	"time"
)

func TestCityClockBoundaries(t *testing.T) {
	base := time.Unix(1900000000, 400000000).UTC()
	now := base.Add(10 * time.Millisecond)
	clock := &Clock{Now: func() time.Time { return now }}
	if clock.Check(base, base, base) != nil {
		t.Fatal("clock rejected")
	}
	c := &CityClock{State: &State{Clock: clock}, Drift: time.Millisecond}
	sample := &citySample{start: base, end: base.Add(time.Millisecond), utc: base}
	c.latest.Store(sample)
	end := base.Unix() + 10
	check := func(want bool) {
		t.Helper()
		_, valid := c.Window(end)
		if (valid != nil) != want {
			t.Fatal("wrong time decision at", now)
		}
	}
	check(true)
	if _, ok := c.Window(base.Unix()); ok != nil {
		t.Fatal("credential expired")
	}
	_, valid := c.Window(end)
	now = base.Add(600 * time.Millisecond)
	check(false)
	now = base.Add(610 * time.Millisecond)
	if valid() {
		t.Fatal("accepted Redis across UTC seconds")
	}
	check(true)
	now = base.Add(1100 * time.Millisecond)
	check(false)
	now = base.Add(-time.Millisecond)
	check(false)
	now = base.Add(40 * time.Millisecond)
	c.State.Draining.Store(true)
	check(false)
	c.State.Draining.Store(false)
	c.State.Probe = func(context.Context) error { return context.Canceled }
	if c.State.Ready(t.Context()) {
		t.Fatal("ready after failed probe")
	}
	check(false)
	c.latest.Store(nil)
	check(false)
}
