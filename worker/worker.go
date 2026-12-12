// Package worker owns delivery and acknowledgement. Business handlers never
// receive a broker client or acknowledge a message themselves.
package worker

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/config"
	"my-clan-wars/services"
)

func report(err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Warn("event worker", "error", err)
	}
}

func Run(ctx context.Context, game *services.GameService, cfg config.Config) {
	if cfg.PulsarURL == "" {
		game.RunWorker(ctx, report)
		return
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for ctx.Err() == nil {
			report(connect(ctx, game, cfg))
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
	}()
	// Recovery remains independent of broker connectivity and publishing.
	legacy := time.NewTicker(time.Second)
	recovery := time.NewTicker(30 * time.Second)
	defer legacy.Stop()
	defer recovery.Stop()
	report(game.Tick(ctx))
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-legacy.C:
			report(game.TickLegacy(ctx))
		case <-recovery.C:
			report(game.Tick(ctx))
		}
	}
}

func connect(ctx context.Context, game *services.GameService, cfg config.Config) error {
	opts := pulsar.ClientOptions{URL: cfg.PulsarURL, OperationTimeout: 6 * time.Second, ConnectionTimeout: 3 * time.Second}
	if cfg.PulsarToken != "" {
		opts.Authentication = pulsar.NewAuthenticationToken(cfg.PulsarToken)
	}
	client, err := pulsar.NewClient(opts)
	if err != nil {
		return err
	}
	defer client.Close()
	consumer, err := client.Subscribe(pulsar.ConsumerOptions{
		Topic: cfg.PulsarTopic, SubscriptionName: "mist-city-worker-v1", Type: pulsar.KeyShared,
		SubscriptionInitialPosition: pulsar.SubscriptionPositionEarliest,
		ReceiverQueueSize:           64, NackRedeliveryDelay: 2 * time.Second,
	})
	if err != nil {
		return err
	}
	defer consumer.Close()
	producer, err := client.CreateProducer(pulsar.ProducerOptions{
		Topic: cfg.PulsarTopic, DisableBatching: true, SendTimeout: 6 * time.Second,
	})
	if err != nil {
		return err
	}
	defer producer.Close()
	slog.Info("city delivery connected", "topic", cfg.PulsarTopic)
	return runDelivery(ctx, game, producer, consumer)
}

func runDelivery(ctx context.Context, game *services.GameService, producer pulsar.Producer, consumer pulsar.Consumer) error {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	// Bound parallelism locally. Delivery order (including redelivery) cannot
	// override the order enforced by the locked MySQL queue.
	failures := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				msg, err := consumer.Receive(ctx)
				if err != nil {
					failures <- err
					return
				}
				if err = deliver(ctx, game, consumer, msg); err != nil {
					report(err)
				}
			}
		}()
	}
	send := func(ctx context.Context, w services.Wake, due time.Time) error {
		payload, err := json.Marshal(w)
		if err != nil {
			return err
		}
		_, err = producer.Send(ctx, &pulsar.ProducerMessage{Key: w.Key(), Payload: payload, DeliverAt: due})
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-failures:
			return err
		default:
		}
		sent, err := game.PublishOne(ctx, send)
		if err == nil && sent {
			continue
		}
		report(err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-failures:
			return err
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func deliver(ctx context.Context, game *services.GameService, consumer pulsar.Consumer, msg pulsar.Message) error {
	var w services.Wake
	err := json.Unmarshal(msg.Payload(), &w)
	if err != nil || msg.Key() != w.Key() {
		err = services.ErrInvalid
	} else {
		err = game.HandleWake(ctx, w)
	}
	if err != nil && !errors.Is(err, services.ErrInvalid) {
		consumer.Nack(msg)
		return err
	}
	// Invalid envelopes cannot identify an event. Log and discard them.
	// Persisted events are independently recoverable via the sweep.
	if err != nil {
		slog.Warn("invalid city wake", "message_id", msg.ID().String())
	}
	return consumer.Ack(msg)
}
