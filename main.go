package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"my-clan-wars/config"
	"my-clan-wars/controllers"
	"my-clan-wars/services"
	"my-clan-wars/settings"
	"my-clan-wars/worker"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

func main() {
	if err := run(); err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	configPath := flag.String("config", "env/local/config.yaml", "YAML configuration")
	action := flag.String("action", "serve", "migrate | init | migrate-mist | init-mist | serve | api | worker | gold-preview | gold-enable-grants | gold-disable-grants | gold-backfill | gold-audit")
	worldName := flag.String("world", "dev-world", "development world name")
	uid := flag.String("player", "dev-player", "local player identifier")
	playerID := flag.Int64("player-id", 0, "development token is bound to this player")
	worldID := flag.Int64("world-id", 0, "numeric world ID for gold operations")
	revision := flag.Int64("gold-revision", -1, "expected policy revision from gold-preview")
	pageSize := flag.Int("page-size", 50, "number of members per gold backfill transaction (1..200)")
	flag.Parse()
	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}
	db, err := settings.InitDb(cfg.DSN)
	if err != nil {
		return fmt.Errorf("database initialization failed (check local DSN)")
	}
	pool, err := db.DB()
	if err != nil {
		return err
	}
	defer pool.Close()
	game, err := services.New(db)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	switch *action {
	case "serve", "worker", "api", "gold-preview", "gold-enable-grants", "gold-disable-grants", "gold-backfill", "gold-audit":
		var version int
		if err = pool.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM schema_migration").Scan(&version); err != nil || version < 8 {
			return fmt.Errorf("game services require migration 8; run -action migrate before starting services")
		}
	}
	switch *action {
	case "gold-preview", "gold-enable-grants", "gold-disable-grants", "gold-backfill", "gold-audit":
		return runGold(ctx, game, *action, *worldID, *revision, *pageSize, json.NewEncoder(os.Stdout))
	case "migrate", "migrate-mist":
		return settings.MigrateMist(ctx, pool, "migrations")
	case "init", "init-mist":
		var world int64
		if *action == "init-mist" {
			world, err = game.CreateMistWorld(ctx, *worldName, 42, os.DirFS("docs/design"))
		} else {
			world, err = game.CreateDevWorld(ctx, *worldName, 42)
		}
		if err != nil {
			return err
		}
		player, err := game.CreateDevPlayer(ctx, *uid)
		if err != nil {
			return err
		}
		var faction int64
		if err = pool.QueryRowContext(ctx, `SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code='obsidian'`, world).Scan(&faction); err != nil {
			return err
		}
		out := map[string]string{"world_id": fmt.Sprint(world), "player_id": fmt.Sprint(player), "faction_id": fmt.Sprint(faction)}
		return json.NewEncoder(os.Stdout).Encode(out)
	case "worker":
		worker.Run(ctx, game, cfg)
		return nil
	case "serve", "api":
		if len(cfg.DevToken) < 24 || *playerID <= 0 {
			return fmt.Errorf("serve requires SLG_DEV_TOKEN (at least 24 characters) and -player-id")
		}
	default:
		return fmt.Errorf("unknown action %q", *action)
	}
	server := &http.Server{Addr: cfg.Addr, Handler: controllers.InitController(game, cfg.DevToken, *playerID), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second}
	var workers sync.WaitGroup
	if cfg.Worker && *action == "serve" {
		workers.Add(1)
		go func() {
			defer workers.Done()
			worker.Run(ctx, game, cfg)
		}()
	}
	failures := make(chan error, 1)
	go func() { failures <- server.ListenAndServe() }()
	slog.Info("development server started", "address", cfg.Addr)
	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-failures:
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	err = server.Shutdown(shutdown)
	workers.Wait()
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	return err
}
