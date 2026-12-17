package baseline

import (
	"context"
	"my-clan-wars/config"
	"my-clan-wars/worker"
	"testing"
	"time"
)

func TestWorkerDrainTimeout(t *testing.T) {
	d := newDataset(t, 1, time.Now().UTC().Add(-5*time.Minute).Truncate(time.Second))
	var err error
	d.cities[0].order, err = d.build(t.Context(), 0)
	must(t, err)
	d.game.Now = time.Now
	o := &drainObserver{recorder: newRecorder(), entered: make(chan struct{}), release: make(chan struct{})}
	d.game.Observer = o
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.Run(ctx, d.game, config.Config{ScanWorkers: 1, ShutdownTimeout: 30 * time.Millisecond})
	}()
	select {
	case <-o.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("no in-flight transaction")
	}
	cancel()
	time.Sleep(80 * time.Millisecond)
	close(o.release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("drain timeout")
	}
	if d.completed(t) != 0 {
		t.Fatal("committed after deadline")
	}
	d.game.Observer = nil
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)
}
