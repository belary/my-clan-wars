package worker

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/config"
)

type sampleMsg struct {
	pulsar.Message
	key string
}

func (m sampleMsg) Key() string { return m.key }

type inbox struct {
	pulsar.Consumer
	input, ack, nack chan pulsar.Message
}

func newInbox(n int) *inbox {
	return &inbox{input: make(chan pulsar.Message, n), ack: make(chan pulsar.Message, n), nack: make(chan pulsar.Message, n)}
}
func (b *inbox) Receive(ctx context.Context) (pulsar.Message, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case m := <-b.input:
		return m, nil
	}
}
func (b *inbox) Ack(m pulsar.Message) error { b.ack <- m; return nil }
func (b *inbox) Nack(m pulsar.Message)      { b.nack <- m }

func TestDispatchPressure(t *testing.T) {
	cfg := config.Config{Consumers: 2, Shards: 2, QueueDepth: 2}
	b := newInbox(8)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	gate, started, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		dispatch(ctx, cfg, b, nil, func(work context.Context, m pulsar.Message) {
			if m.Key() == "1:1" {
				select {
				case <-started:
				default:
					close(started)
				}
				select {
				case <-gate:
				case <-work.Done():
					return
				}
			}
			b.Ack(m)
		})
	}()
	put := func(key string) { b.input <- sampleMsg{key: key} }
	take := func(ch chan pulsar.Message, want string) {
		t.Helper()
		select {
		case msg := <-ch:
			if msg.Key() != want {
				t.Fatalf("got %s want %s", msg.Key(), want)
			}
		case <-ctx.Done():
			t.Fatal("timeout", want)
		}
	}
	put("1:1")
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	put("1:3") // collides with 1:1
	put("1:1")
	put("1:5") // full
	put("1:2")
	take(b.nack, "1:5")
	take(b.ack, "1:2")
	if len(b.ack) != 0 {
		t.Fatal("early ack")
	}
	cancel()
	close(gate)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("drain timeout")
	}
	for _, want := range []string{"1:1", "1:3", "1:1"} {
		if len(b.ack) == 0 || (<-b.ack).Key() != want {
			t.Fatal("lost or reordered work", want)
		}
	}
}

func TestDispatchModes(t *testing.T) {
	for _, n := range []int{0, 16, 32, 64} {
		cfg := config.Config{Direct: n == 0, Shards: n, QueueDepth: 64}
		b := newInbox(128)
		for i := range 128 {
			b.input <- sampleMsg{key: fmt.Sprint("1:", i%32+1)}
		}
		var active, peak atomic.Int32
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		start := time.Now()
		done := make(chan struct{})
		go func() {
			defer close(done)
			dispatch(ctx, cfg, b, nil, func(_ context.Context, m pulsar.Message) {
				a := active.Add(1)
				for old := peak.Load(); a > old && !peak.CompareAndSwap(old, a); old = peak.Load() {
				}
				time.Sleep(time.Millisecond)
				active.Add(-1)
				b.Ack(m)
			})
		}()
		for range 128 {
			select {
			case <-b.ack:
			case <-ctx.Done():
				cancel()
				t.Fatal("dispatch timed out")
			}
		}
		cancel()
		<-done
		t.Logf("shards=%d peak=%d elapsed=%s", n, peak.Load(), time.Since(start))
		if peak.Load() > 4 || peak.Load() < 2 || len(b.nack) != 0 {
			t.Fatal("unexpected pressure")
		}
	}
}

func TestWorkerBudget(t *testing.T) {
	for _, bad := range []config.Config{{Publishers: 5}, {Prefetch: -1}, {Shards: 65}, {QueueDepth: 65}, {Consumers: 8, Publishers: 4}, {ScanPage: 1025}, {ScanWorkers: -1}} {
		if bad.ValidateWorker() == nil {
			t.Fatal("accepted", bad)
		}
	}
}
