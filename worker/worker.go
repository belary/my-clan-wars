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
	"my-clan-wars/internal/fault"
	"my-clan-wars/internal/health"
	"my-clan-wars/services"
)

func report(err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Warn("event worker", "error", err)
	}
}

func Run(ctx context.Context, game *services.GameService, cfg config.Config) {
	RunManaged(ctx, game, cfg, nil)
}
func RunManaged(ctx context.Context, game *services.GameService, cfg config.Config, state *health.State) {
	timeout := cfg.ShutdownTimeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	ctx, finish := services.DrainContext(ctx, timeout)
	defer finish()
	if err := cfg.ValidateWorker(); err != nil {
		report(err)
		return
	}
	cfg = cfg.WorkerDefaults()
	scan := services.NewScanner(game, cfg.ScanPage, cfg.ScanEvents, cfg.ScanWorkers)
	scan.Burst = cfg.ScanBurst
	scan.Dynamic = cfg.ScanDynamic
	var wg sync.WaitGroup
	client := newRedisClient(cfg.Redis)
	if client != nil {
		defer client.pool.Close()
		client.observer = game.Observer
		wg.Go(func() { poll(ctx, 5*time.Second, client.probe) })
	}
	interval := time.Second
	if cfg.PulsarURL != "" {
		interval = 30 * time.Second
		wg.Go(func() {
			for ctx.Err() == nil {
				report(serveBroker(ctx, game, cfg, state))
				select {
				case <-ctx.Done():
					return
				case <-time.After(5 * time.Second):
				}
			}
		})
	}
	if game.ActorOwner != "" {
		interval = min(interval, time.Second)
	}
	wg.Go(func() {
		poll(ctx, time.Second, func(call context.Context) error {
			if fault.SkipScan() {
				return nil
			}
			return errors.Join(scan.Legacy(call), game.CloseDueMistSeasons(call))
		})
	})
	if cfg.Redis.ScanEnabled {
		store, err := newScanLeaseStore(client, cfg)
		if err != nil {
			report(err)
		} else {
			coordinator := cityCoordinator{store: store, interval: interval, scanner: scan}
			if state != nil {
				coordinator.onResult = func(err error) {
					if !errors.Is(err, errLeaseLost) && !errors.Is(err, context.Canceled) {
						state.ScanFailed.Store(err != nil)
					}
				}
			}
			coordinator.run(ctx)
		}
	} else {
		poll(ctx, interval, func(call context.Context) error {
			if fault.SkipScan() {
				return nil
			}
			err := scan.Cities(call)
			if state != nil {
				state.ScanFailed.Store(err != nil && call.Err() == nil)
			}
			return err
		})
	}
	wg.Wait()
}

func poll(ctx context.Context, every time.Duration, scan func(context.Context) error) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for ctx.Err() == nil {
		report(scan(services.WorkContext(ctx)))
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// ServeBroker runs a single broker session without HTTP or fallback scans.
func ServeBroker(ctx context.Context, game *services.GameService, cfg config.Config) error {
	return serveBroker(ctx, game, cfg, nil)
}
func serveBroker(ctx context.Context, game *services.GameService, cfg config.Config, state *health.State) error {
	if err := cfg.ValidateWorker(); err != nil {
		return err
	}
	// The client's protocol handshake uses the heartbeat deadline even
	// after a TCP dial succeeds. Bound it for silent peers during shutdown.
	opts := pulsar.ClientOptions{
		URL: cfg.PulsarURL, OperationTimeout: 6 * time.Second,
		ConnectionTimeout: 3 * time.Second, KeepAliveInterval: 4 * time.Second,
	}
	if cfg.PulsarToken != "" {
		opts.Authentication = pulsar.NewAuthenticationToken(cfg.PulsarToken)
	}
	client, err := pulsar.NewClient(opts)
	if err != nil {
		return err
	}
	defer client.Close()
	co, po := options(cfg)
	consumer, err := client.Subscribe(co)
	if err != nil {
		return err
	}
	defer consumer.Close()
	producer, err := client.CreateProducer(po)
	if err != nil {
		return err
	}
	defer producer.Close()
	if state != nil {
		state.Broker.Store(true)
		defer state.Broker.Store(false)
	}
	if game.Observer != nil {
		game.Observer.Count("broker_connected")
	}
	slog.Info("city delivery connected", "topic", cfg.PulsarTopic)
	return runDelivery(ctx, game, producer, consumer, cfg)
}

func runDelivery(ctx context.Context, game *services.GameService, producer pulsar.Producer, consumer pulsar.Consumer, cfg config.Config) error {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	send := func(ctx context.Context, w services.Wake, due time.Time) error {
		payload, err := json.Marshal(w)
		if err != nil {
			return err
		}
		_, err = producer.Send(ctx, &pulsar.ProducerMessage{Key: w.Key(), Payload: payload, DeliverAt: due})
		return err
	}
	wg.Go(func() { RunPublishers(ctx, game, send, cfg.Publishers) })
	var afterAck func(services.Wake)
	if cfg.CityActors && !cfg.Direct {
		afterAck = func(w services.Wake) {
			if ctx.Err() == nil {
				report(game.AdvanceWakeQueue(ctx, w))
			}
		}
	}
	return dispatch(ctx, cfg, consumer, game.Observer, func(work context.Context, msg pulsar.Message) { report(deliver(work, game, consumer, msg, afterAck)) })
}

// RunPublishers leases an event only when a sender is free. Each slot waits
// for its receipt to be recorded before claiming another lease.
func RunPublishers(ctx context.Context, game *services.GameService, send services.Publish, slots int) {
	var group sync.WaitGroup
	for range min(4, max(1, slots)) {
		group.Go(func() {
			for ctx.Err() == nil {
				sent, err := game.PublishOne(services.WorkContext(ctx), send)
				if sent && err == nil {
					continue
				}
				report(err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(250 * time.Millisecond):
				}
			}
		})
	}
	group.Wait()
}
