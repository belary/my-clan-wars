package worker

import (
	"context"
	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/config"
	"testing"
	"time"
)

func TestDispatchDrainDeadline(t *testing.T) {
	b := newInbox(1)
	ctx, cancel := context.WithCancel(t.Context())
	entered, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		dispatch(ctx, config.Config{Direct: true, Consumers: 1, ShutdownTimeout: 30 * time.Millisecond}, b, nil, func(work context.Context, m pulsar.Message) { close(entered); <-work.Done() })
	}()
	b.input <- sampleMsg{key: "1:1"}
	<-entered
	start := time.Now()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("unbounded drain")
	}
	if time.Since(start) < 25*time.Millisecond || len(b.ack) != 0 {
		t.Fatal("early exit or ACK")
	}
}
