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
	"net/http"
	"os"
	"os/signal"
	"sync"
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
	action := flag.String("action", "serve", "migrate | init | serve")
	worldName := flag.String("world", "dev-world", "development world name")
	uid := flag.String("player", "dev-player", "local player identifier")
	playerID := flag.Int64("player-id", 0, "development token is bound to this player")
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
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	switch *action {
	case "migrate":
		return settings.Migrate(ctx, pool, "migrations/000001_init.up.sql")
	case "init":
		world, err := game.CreateDevWorld(ctx, *worldName, 42)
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
	case "serve":
		if len(cfg.DevToken) < 24 || *playerID <= 0 {
			return fmt.Errorf("serve requires SLG_DEV_TOKEN (at least 24 characters) and -player-id")
		}
	default:
		return fmt.Errorf("unknown action %q", *action)
	}
	server := &http.Server{Addr: cfg.Addr, Handler: controllers.InitController(game, cfg.DevToken, *playerID), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second}
	var workers sync.WaitGroup
	if cfg.Worker {
		workers.Add(1)
		go func() {
			defer workers.Done()
			game.RunWorker(ctx, func(err error) { slog.Warn("event worker", "error", err) })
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
