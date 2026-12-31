package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"my-clan-wars/config"
	"my-clan-wars/controllers"
	"my-clan-wars/internal/citycache"
	"my-clan-wars/internal/fault"
	"my-clan-wars/internal/health"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/services"
	"my-clan-wars/settings"
	"my-clan-wars/worker"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"sync"
	"syscall"
	"time"
)

// Set by scripts/package.ps1. An ordinary source build keeps local commands.
var version = "dev"
var release = "no"

//go:embed migrations/*.up.sql
var embeddedSQL embed.FS

func main() {
	if err := run(); err != nil {
		slog.Error("stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	showVersion := flag.Bool("version", false, "print build version and platform, then exit")
	configPath := flag.String("config", "env/local/config.yaml", "YAML configuration")
	action := flag.String("action", "serve", "migrate | init | migrate-mist | init-mist | serve | api | worker | gold-preview | gold-enable-grants | gold-disable-grants | gold-enable-spend | gold-disable-spend | gold-backfill | gold-audit")
	worldName := flag.String("world", "dev-world", "development world name")
	seasonHours := flag.Int("season-hours", 0, "init-mist season duration in game hours, zero for a standard world")
	harborVP := flag.Int("season-harbor-vp", 10, "harbor points per game hour")
	fortressVP := flag.Int("season-fortress-vp", 12, "fortress points per game hour")
	templeVP := flag.Int("season-temple-vp", 16, "temple points per game hour")
	uid := flag.String("player", "dev-player", "local player identifier")
	playerID := flag.Int64("player-id", 0, "development token is bound to this player")
	worldID := flag.Int64("world-id", 0, "numeric world ID for gold operations")
	revision := flag.Int64("gold-revision", -1, "expected policy revision from gold-preview")
	pageSize := flag.Int("page-size", 50, "number of members per gold backfill transaction (1..200)")
	flag.Parse()
	if *showVersion {
		fmt.Printf("my-clan-wars %s %s/%s\n", version, runtime.GOOS, runtime.GOARCH)
		return nil
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		if release == "yes" {
			return fmt.Errorf("cannot load release configuration (check YAML and environment)")
		}
		return err
	}
	if release == "yes" {
		if err := cfg.ValidateRelease(); err != nil {
			return err
		}
	}
	if err := cfg.ValidateAction(*action, *playerID); err != nil {
		return err
	}
	var noticeKey []byte
	if cfg.WorldNoticesEnabled && (*action == "api" || *action == "serve") {
		noticeKey, err = hex.DecodeString(os.Getenv("SLG_WORLD_NOTICE_KEY"))
		if err != nil || len(noticeKey) != 32 {
			return fmt.Errorf("world_notices_enabled requires SLG_WORLD_NOTICE_KEY (32 bytes in hex)")
		}
	}
	if cfg.InstanceID == "" {
		cfg.InstanceID = fmt.Sprintf("local-%d", os.Getpid())
	}
	slog.SetDefault(slog.Default().With("version", version, "role", *action, "instance", cfg.InstanceID))
	if cfg.MaxProcs > 0 {
		runtime.GOMAXPROCS(cfg.MaxProcs)
	}
	if cfg.MemoryMiB > 0 {
		debug.SetMemoryLimit(int64(cfg.MemoryMiB) << 20)
	}
	if cfg.AuthMode == config.Deployment {
		slog.Info("starting", "max_procs", runtime.GOMAXPROCS(0), "memory_bytes", debug.SetMemoryLimit(-1))
	}
	db, err := settings.InitDbPool(cfg.DSN, cfg.Database)
	if err != nil {
		return fmt.Errorf("database initialization failed (check local DSN)")
	}
	pool, err := db.DB()
	if err != nil {
		return err
	}
	defer pool.Close()
	if cfg.ConnectionBudget.Limit > 0 {
		var actual int
		if err := pool.QueryRow("SELECT @@max_connections").Scan(&actual); err != nil {
			return fmt.Errorf("cannot check database connection budget")
		}
		if cfg.ConnectionBudget.Limit > actual {
			return fmt.Errorf("connection_budget limit exceeds MySQL max_connections")
		}
		slog.Info("database budget", "max_open", cfg.Database.Defaults().MaxOpen, "total", cfg.ConnectionBudget.Total(), "limit", cfg.ConnectionBudget.Limit)
	}
	game, err := services.New(db)
	if err != nil {
		return err
	}
	if key := os.Getenv("SLG_MARCH_CURSOR_KEY"); key != "" && (*action == "api" || *action == "serve") {
		if err := game.ConfigureFeedKey(key); err != nil {
			return err
		}
	}
	if *action == "api" || *action == "serve" {
		game.EncyclopediaEnabled = cfg.EncyclopediaEnabled
		if noticeKey != nil {
			game.WorldNotices, err = services.NewNoticeReader(pool, noticeKey)
			if err != nil {
				return err
			}
		}
	}
	game.DatabaseTimeout = cfg.Database.Defaults().Timeout
	game.CityActors = cfg.CityActors
	game.FenceChecks = true
	if cfg.ActorFencing {
		game.ActorOwner = rand.Text()
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	state := &health.State{Probe: health.Database(pool), Stop: cancel, Token: cfg.ControlToken}
	if *action == "worker" || *action == "serve" || *action == "api" {
		state.Clock = &health.Clock{}
		game.CheckUTC = state.Clock.Check
		state.Probe = health.DatabaseWithClock(pool, state.Clock)
	}
	state.BrokerEnabled = cfg.PulsarURL != "" && (*action == "worker" || *action == "serve")
	if state.BrokerEnabled {
		u, _ := url.Parse(cfg.PulsarURL)
		endpoint := os.Getenv("SLG_BROKER_CLOCK_URL")
		if endpoint == "" {
			endpoint = "http://" + net.JoinHostPort(u.Hostname(), "8080") + "/admin/v2/brokers/health"
		}
		state.Clock.ProbeBroker(ctx, pool, endpoint)
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					state.Clock.ProbeBroker(ctx, pool, endpoint)
				}
			}
		}()
		state.BrokerProbe = func(call context.Context) bool {
			probe, stop := context.WithTimeout(call, 300*time.Millisecond)
			defer stop()
			conn, err := (&net.Dialer{}).DialContext(probe, "tcp", u.Host)
			if err != nil {
				return false
			}
			conn.Close()
			return true
		}
	}
	game.Ready = func(call context.Context) error {
		probe, stop := context.WithTimeout(call, 500*time.Millisecond)
		defer stop()
		if err := state.Probe(probe); err != nil {
			if err == health.ErrClock {
				return services.ErrClock
			}
			return services.ErrUnavailable
		}
		return nil
	}
	if err = fault.Attach(ctx, game, state); err != nil {
		return err
	}
	switch *action {
	case "serve", "worker", "api", "gold-preview", "gold-enable-grants", "gold-disable-grants", "gold-enable-spend", "gold-disable-spend", "gold-backfill", "gold-audit":
		var schemaVersion int
		if err = pool.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM schema_migration").Scan(&schemaVersion); err != nil || schemaVersion != settings.SchemaVersion {
			return fmt.Errorf("game services require migration %d; run -action migrate before starting services", settings.SchemaVersion)
		}
	}
	if *action == "serve" || *action == "worker" || *action == "api" {
		local := release != "yes" && *action == "serve" && cfg.AuthMode != config.Deployment && cfg.Worker && !state.BrokerEnabled
		if err = game.ConfigurePlayClock(ctx, local); err != nil {
			return err
		}
	}
	var cacheConfig citycache.File
	if path := os.Getenv("SLG_CITY_CACHE_FILE"); path != "" && (*action == "api" || *action == "worker") {
		if cfg.AuthMode != config.Deployment {
			return fmt.Errorf("city cache requires isolated api/worker roles")
		}
		cacheConfig, game.CityCache, err = citycache.Load(path, os.Getenv("SLG_CITY_PASSWORD"), false)
		if err != nil {
			return err
		}
		defer game.CityCache.Close()
		if cfg.Redis.Addr != "" && cfg.Redis.Addr == cacheConfig.Address {
			return fmt.Errorf("city cache requires a separate Redis server")
		}
	}
	var handler http.Handler
	switch *action {
	case "gold-preview", "gold-enable-grants", "gold-disable-grants", "gold-enable-spend", "gold-disable-spend", "gold-backfill", "gold-audit":
		return runGold(ctx, game, *action, *worldID, *revision, *pageSize, json.NewEncoder(os.Stdout))
	case "migrate", "migrate-mist":
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, cfg.Database.Defaults().Timeout)
		defer stop()
		if release == "yes" {
			source, err := fs.Sub(embeddedSQL, "migrations")
			if err != nil {
				return err
			}
			return settings.MigrateFS(ctx, pool, source)
		}
		return settings.MigrateMist(ctx, pool, "migrations")
	case "init", "init-mist":
		var world int64
		if *action == "init-mist" {
			if *seasonHours != 0 {
				world, err = game.CreateMistSeasonWorld(ctx, *worldName, 42, os.DirFS("docs/design"), services.MistSeasonConfig{
					DurationHours: *seasonHours, Rates: [3]int{*harborVP, *fortressVP, *templeVP},
				})
			} else {
				world, err = game.CreateMistWorld(ctx, *worldName, 42, os.DirFS("docs/design"))
			}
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
		return runWorker(ctx, cancel, game, cfg, state)
	case "serve", "api":
		if cfg.AuthMode == config.Deployment {
			handler, err = controllers.DeploymentAPI(game, cfg.IdentitiesFile)
			if err != nil {
				return err
			}
		} else {
			handler = controllers.InitController(game, cfg.DevToken, *playerID)
		}
	default:
		return fmt.Errorf("unknown action %q", *action)
	}
	concurrency := cfg.APIConcurrency
	if concurrency == 0 && cfg.Role == "api" {
		concurrency = cfg.Database.Defaults().MaxOpen
	}
	handler = state.Wrap(handler)
	handler = controllers.DatabaseBoundary(handler, concurrency, cfg.Database.Defaults().Timeout)
	if game.CityCache != nil {
		sampler := &health.CityClock{State: state, Drift: time.Duration(cacheConfig.DriftMS) * time.Millisecond}
		handler, err = controllers.CityBoundary(handler, game, cfg.IdentitiesFile, sampler, cacheConfig.Fast, concurrency, cfg.Database.Defaults().Timeout)
		if err != nil {
			return err
		}
		go sampler.Run(ctx, pool, game.CityCache.Binding())
	}
	if os.Getenv("SLG_SQL_STATS") == "1" {
		handler = sqlstats.HTTP(handler, slog.Default())
		go sqlstats.Pool(ctx, pool, slog.Default())
	}
	server := &http.Server{Addr: cfg.Addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second}
	var workers sync.WaitGroup
	if cfg.Worker && *action == "serve" {
		workers.Add(1)
		go func() {
			defer workers.Done()
			worker.RunManaged(ctx, game, cfg, state)
		}()
	}
	failures := make(chan error, 1)
	go func() { failures <- server.ListenAndServe() }()
	slog.Info("HTTP server starting", "address", cfg.Addr, "auth_mode", cfg.AuthMode)
	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-failures:
	}
	state.Draining.Store(true)
	shutdown, stop := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer stop()
	err = server.Shutdown(shutdown)
	if err != nil {
		server.Close()
	}
	cancel()
	done := make(chan struct{})
	go func() { workers.Wait(); close(done) }()
	select {
	case <-done:
	case <-shutdown.Done():
		return shutdown.Err()
	}
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	return err
}
