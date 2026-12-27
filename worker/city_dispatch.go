package worker

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/config"
	"my-clan-wars/services"
)

// One ready token per city key, including in-flight deliveries. A busy key
// goes to the back after each delivery. The old shard number is only a
// metric dimension. MySQL still determines which event is allowed to commit.
func dispatchCities(intake, work context.Context, group *sync.WaitGroup, cfg config.Config, consumer pulsar.Consumer, obs services.Observer, handle func(context.Context, pulsar.Message)) error {
	limit := cfg.Shards * (cfg.QueueDepth + 1)
	ready := make(chan string, limit)
	queues := make(map[string][]queued)
	var mu sync.Mutex
	pending := 0
	draining := false
	defer func() {
		mu.Lock()
		draining = true
		if pending == 0 {
			close(ready)
		}
		mu.Unlock()
	}()
	for range cfg.Consumers {
		group.Go(func() {
			for {
				var key string
				select {
				case <-work.Done():
					return
				case k, ok := <-ready:
					if !ok {
						return
					}
					key = k
				}
				if work.Err() != nil {
					return
				}
				mu.Lock()
				item := queues[key][0]
				mu.Unlock()
				if obs != nil {
					i := strconv.Itoa(shard(key, cfg.Shards))
					obs.Count("shard_started_" + i)
					obs.Duration("shard_wait_"+i, time.Since(item.arrival))
				}
				handle(work, item.msg)
				mu.Lock()
				q := queues[key]
				q[0] = queued{}
				pending--
				if len(q) == 1 {
					delete(queues, key)
				} else {
					queues[key] = q[1:]
					ready <- key
				}
				if draining && pending == 0 {
					close(ready)
				}
				mu.Unlock()
			}
		})
	}
	for intake.Err() == nil {
		msg, err := consumer.Receive(intake)
		if err != nil {
			return err
		}
		if intake.Err() != nil {
			return intake.Err()
		}
		key := msg.Key()
		mu.Lock()
		q := queues[key]
		if pending >= limit || len(q) >= cfg.QueueDepth+1 {
			mu.Unlock()
			consumer.Nack(msg)
			if obs != nil {
				obs.Count("queue_full")
				obs.Count("nack")
			}
			continue
		}
		queues[key] = append(q, queued{msg, time.Now()})
		pending++
		if len(q) == 0 {
			ready <- key
		}
		mu.Unlock()
		if obs != nil {
			obs.Count("shard_queued_" + strconv.Itoa(shard(key, cfg.Shards)))
		}
	}
	return intake.Err()
}
