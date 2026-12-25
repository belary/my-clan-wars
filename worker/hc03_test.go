//go:build hc03

package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
	"my-clan-wars/config"
	"my-clan-wars/controllers"
	"my-clan-wars/internal/citycache"
	"my-clan-wars/internal/health"
	"my-clan-wars/models"
	"my-clan-wars/services"
	"my-clan-wars/settings"
)

// Run only from the HC03 parent. Each role owns its own connection pool.
// A test binary keeps the launch path and the local identity list out of
// deployed executables.
func TestHC03Node(t *testing.T) {
	raw := os.Getenv("HC03_NODE")
	if raw == "" {
		t.Skip("child only")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var c services.HCConfig
	must(json.Unmarshal([]byte(raw), &c))
	dsn := os.Getenv("HC03_DSN")
	cfg, err := mysql.ParseDSN(dsn)
	must(err)
	if cfg.Net != "tcp" || cfg.Addr != "127.0.0.1:23491" || !strings.HasPrefix(cfg.DBName, "slg_test_") || !filepath.IsAbs(c.Dir) || filepath.Base(c.Role) != c.Role {
		t.Fatal("not an isolated test")
	}
	db, err := settings.Open(dsn)
	must(err)
	defer db.Close()
	var uuid string
	must(db.QueryRow("SELECT @@server_uuid").Scan(&uuid))
	if uuid != os.Getenv("HC03_UUID") || uuid == "" {
		t.Fatal("server mismatch")
	}
	r := &services.HCRecord{Role: c.Role}
	defer func() { must(r.Save(filepath.Join(c.Dir, c.Role+".json"), db)) }()
	clock := &health.Clock{}
	g := &services.GameService{Now: time.Now, DB: db, CheckUTC: clock.Check, MaxCatchup: 64, Observer: r}
	if c.Redis != "" {
		g.CityCache, err = citycache.New(c.Binding, c.Redis, os.Getenv("HC03_PASSWORD"), false)
		must(err)
		defer g.CityCache.Close()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 55*time.Second)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(filepath.Join(c.Dir, "stop")); err == nil {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if !time.Now().Before(c.Start) {
		t.Fatal("missed start")
	}
	r.Count("ready")
	switch c.Role {
	case "w1", "w2":
		must(services.HCScan(ctx, g, r, c.Start.Add(100*time.Millisecond), time.Second))
	case "broker":
		if !strings.HasPrefix(c.Topic, "persistent://public/default/hc03-") {
			t.Fatal("invalid test topic")
		}
		conf := config.Config{PulsarURL: "pulsar://127.0.0.1:26691", PulsarTopic: c.Topic, PulsarSubscription: "hc03"}.WorkerDefaults()
		// Keep the normal 30 second fallback period, with the first pass before
		// the due instant. Run the real publisher, sharded dispatch and ACK path.
		scan := make(chan error, 1)
		go func() { scan <- services.HCScan(ctx, g, r, time.Now(), 30*time.Second) }()
		err = ServeBroker(ctx, g, conf)
		if ctx.Err() == nil {
			cancel()
			t.Fatal("broker returned early", err)
		}
		must(<-scan)
		for _, k := range []string{"broker_connected", "received", "ack"} {
			found := false
			for _, p := range r.Points {
				if p.Name == k {
					found = true
					break
				}
			}
			if !found {
				t.Fatal("missing broker metric", k)
			}
		}
	case "api1", "api2", "read":
		gin.SetMode(gin.ReleaseMode)
		allow := filepath.Join(c.Dir, "allow")
		engine, err := controllers.DeploymentAPI(g, allow)
		must(err)
		var handler http.Handler = engine
		if c.Redis != "" {
			cc := &health.CityClock{State: &health.State{Clock: clock}, Drift: 3 * time.Millisecond}
			handler, err = controllers.CityBoundary(handler, g, allow, cc, true, 12, time.Second)
			must(err)
			go cc.Run(ctx, db, c.Binding)
		}
		srv := httptest.NewServer(handler)
		defer srv.Close()
		client := srv.Client()
		client.Timeout = 15 * time.Second
		call := func(i int, write bool) error {
			actor := c.Actors[i]
			path := fmt.Sprintf("%s/api/v1/worlds/%d/cities/%d", srv.URL, actor.World, actor.City)
			verb, body := "GET", ""
			if write {
				// A valid schema with a non-adjacent level exercises synchronous
				// catch-up but cannot create an unrelated new order.
				verb = "POST"
				path += "/buildings"
				body = fmt.Sprintf(`{"slot":2,"code":"crop","target_level":2,"request_id":"probe-%s"}`, c.Role)
			}
			req, err := http.NewRequestWithContext(ctx, verb, path, strings.NewReader(body))
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+c.Tokens[i])
			req.Header.Set("Content-Type", "application/json")
			start := time.Now()
			res, err := client.Do(req)
			if err != nil {
				return err
			}
			defer res.Body.Close()
			b, err := io.ReadAll(res.Body)
			if err != nil {
				return err
			}
			if write {
				r.Duration("command", time.Since(start))
				if res.StatusCode == 409 && strings.Contains(string(b), "invalid_site") {
					r.Count("expected_reject")
					return nil
				}
				if res.StatusCode == 503 && strings.Contains(string(b), "queue_backlog") {
					r.Count("backlog")
					return nil
				}
				return fmt.Errorf("unexpected command status %d %.120s", res.StatusCode, b)
			}
			elapsed := time.Since(start)
			var out struct{ Data models.City }
			if res.StatusCode != 200 || json.Unmarshal(b, &out) != nil || out.Data.ID != actor.City || out.Data.ReadRevision <= 0 {
				return fmt.Errorf("bad city response %d %.120s", res.StatusCode, b)
			}
			r.Duration(fmt.Sprintf("read_%d", i), elapsed)
			r.Point(fmt.Sprintf("rev_%d", i), out.Data.ReadRevision)
			return nil
		}
		if c.Role != "read" {
			time.Sleep(time.Until(c.Start.Add(100 * time.Millisecond)))
			must(call(0, true))
			return
		}
		// Open-loop, round-robin defender, attacker, independent city.
		if c.Reads == 0 {
			return
		}
		var wg sync.WaitGroup
		errs := make(chan error, c.Reads*3)
		for i := range c.Reads * 3 {
			at := c.Start.Add(time.Duration(i) * time.Second / time.Duration(c.Reads))
			time.Sleep(time.Until(at))
			wg.Go(func() {
				r.Duration("read_schedule_lag", time.Since(at))
				if err := call(i%3, false); err != nil {
					errs <- err
				}
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
	default:
		t.Fatal("unknown role")
	}
}
