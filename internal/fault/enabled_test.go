//go:build d6fault

package fault

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestGateAndChainedRelease(t *testing.T) {
	c := &control{ctx: context.Background(), point: "publish_claim", next: "publish_confirmed", release: make(chan struct{}), counts: map[string]int64{}}
	var group sync.WaitGroup
	group.Add(1)
	go func() { defer group.Done(); c.hit("publish_claim"); c.hit("publish_confirmed") }()
	wait := func(point string) {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			c.mu.Lock()
			ok := c.entered && c.point == point
			c.mu.Unlock()
			if ok {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("gate not entered")
	}
	wait("publish_claim")
	c.releaseGate()
	wait("publish_confirmed")
	c.releaseGate()
	group.Wait()
	if c.counts["publish_claim"] != 1 || c.counts["publish_confirmed"] != 1 {
		t.Fatal("wrong callbacks")
	}
}
func TestProcessClockOnly(t *testing.T) {
	c := &control{}
	c.offset.Store(300000)
	if c.now().Sub(time.Now()) < 4*time.Minute {
		t.Fatal("fast clock missing")
	}
	c.offset.Store(-300000)
	if time.Now().Sub(c.now()) < 4*time.Minute {
		t.Fatal("slow clock missing")
	}
	c.offset.Store(0)
	c.rollback.Store(true)
	a, b := c.now(), c.now()
	if !b.Before(a) {
		t.Fatal("rollback not injected")
	}
	c.rollback.Store(false)
	if c.now().Sub(time.Now()).Abs() > time.Second {
		t.Fatal("clock not restored")
	}
}
