package baseline

import (
	"context"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/worker"
	"testing"
	"time"
)

func TestBrokerGracefulDrain(t *testing.T) {
	cfg := testdb.Pulsar(t)
	cfg.ShutdownTimeout = 2 * time.Second
	d := newDataset(t, 1, time.Now().UTC().Add(-5*time.Minute).Truncate(time.Second))
	var err error
	d.cities[0].order, err = d.build(t.Context(), 0)
	must(t, err)
	d.game.Now = time.Now
	o := &drainObserver{recorder: newRecorder(), entered: make(chan struct{}), release: make(chan struct{})}
	d.game.Observer = o
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- worker.ServeBroker(ctx, d.game, cfg) }()
	eventually(t, 8*time.Second, func() bool { return o.count("broker_connected") == 1 })
	send := d.notify(t, cfg)
	send(d.wake(t, 0))
	select {
	case <-o.entered:
	case <-time.After(8 * time.Second):
		t.Fatal("message not processing")
	}
	cancel()
	if o.count("ack") != 0 {
		t.Fatal("ack before commit")
	}
	close(o.release)
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("broker drain exceeded deadline")
	}
	if o.count("ack") < 1 || d.completed(t) != 1 {
		t.Fatal("unconfirmed committed event", o.count("ack"), d.completed(t))
	}
	t.Logf("completed=1 ack=%d (duplicate notifications may also be acknowledged)", o.count("ack"))
	d.game.Observer = nil
	d.reconcile(t)
}
