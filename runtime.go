package main

import (
	"context"
	"errors"
	"my-clan-wars/config"
	"my-clan-wars/internal/health"
	"my-clan-wars/services"
	"my-clan-wars/worker"
	"net/http"
	"time"
)

func runWorker(ctx context.Context, cancel context.CancelFunc, g *services.GameService, cfg config.Config, state *health.State) error {
	var monitor *http.Server
	failures := make(chan error, 1)
	if cfg.HealthAddr != "" {
		monitor = &http.Server{Addr: cfg.HealthAddr, Handler: state, ReadHeaderTimeout: time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second}
		go func() { failures <- monitor.ListenAndServe() }()
	}
	done := make(chan struct{})
	go func() { defer close(done); worker.RunManaged(ctx, g, cfg, state) }()
	var err error
	select {
	case <-ctx.Done():
	case err = <-failures:
		cancel()
	case <-done:
	}
	state.Draining.Store(true)
	cancel()
	timeout, stop := context.WithTimeout(context.Background(), cfg.ShutdownTimeout+time.Second)
	defer stop()
	select {
	case <-done:
	case <-timeout.Done():
		err = timeout.Err()
	}
	if monitor != nil {
		if e := monitor.Shutdown(timeout); e != nil {
			monitor.Close()
			if err == nil {
				err = e
			}
		}
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
