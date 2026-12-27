package worker

import (
	"context"
	"hash/fnv"
	"strconv"
	"sync"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/config"
	"my-clan-wars/services"
)

func shard(key string, n int) int {
	h := fnv.New32a()
	h.Write([]byte(key))
	return int(h.Sum32() % uint32(n))
}

type queued struct {
	msg     pulsar.Message
	arrival time.Time
}

// Stop intake first. Keep the subscription open during drain. Closing it
// releases anything still unacknowledged when the drain deadline expires.
func dispatch(parent context.Context, cfg config.Config, consumer pulsar.Consumer, obs services.Observer, handle func(context.Context, pulsar.Message)) error {
	cfg = cfg.WorkerDefaults()
	intake, stop := context.WithCancel(parent)
	work, cancel := context.WithCancel(context.WithoutCancel(parent))
	var group sync.WaitGroup
	defer func() {
		stop()
		timeout := cfg.ShutdownTimeout
		if timeout == 0 {
			timeout = 8 * time.Second
		}
		timer := time.AfterFunc(timeout, cancel)
		group.Wait()
		timer.Stop()
		cancel()
	}()
	if cfg.Direct {
		failures := make(chan error, cfg.Consumers)
		for range cfg.Consumers {
			group.Go(func() {
				for {
					msg, err := consumer.Receive(intake)
					if err != nil {
						failures <- err
						return
					}
					if intake.Err() != nil {
						failures <- intake.Err()
						return
					}
					handle(work, msg)
				}
			})
		}
		select {
		case err := <-failures:
			return err
		case <-intake.Done():
			return intake.Err()
		}
	}
	if cfg.CityActors {
		return dispatchCities(intake, work, &group, cfg, consumer, obs, handle)
	}
	// One reader preserves receive order even when two cities hash to the same shard.
	slots := make(chan struct{}, cfg.Consumers)
	queues := make([]chan queued, cfg.Shards)
	for i := range queues {
		q := make(chan queued, cfg.QueueDepth)
		queues[i] = q
		group.Go(func() {
			for item := range q {
				select {
				case slots <- struct{}{}:
				case <-work.Done():
					return
				}
				if work.Err() != nil {
					<-slots
					return
				}
				if obs != nil {
					obs.Count("shard_started_" + strconv.Itoa(i))
					obs.Duration("shard_wait_"+strconv.Itoa(i), time.Since(item.arrival))
				}
				handle(work, item.msg)
				<-slots
			}
		})
	}
	defer func() {
		for _, q := range queues {
			close(q)
		}
	}()
	for intake.Err() == nil {
		msg, err := consumer.Receive(intake)
		if err != nil {
			return err
		}
		i := shard(msg.Key(), len(queues))
		select {
		case queues[i] <- queued{msg, time.Now()}:
			if obs != nil {
				obs.Count("shard_queued_" + strconv.Itoa(i))
			}
		default:
			consumer.Nack(msg)
			if obs != nil {
				obs.Count("queue_full")
				obs.Count("nack")
			}
		}
	}
	return intake.Err()
}
