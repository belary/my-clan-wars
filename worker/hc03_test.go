//go:build hc03

package worker

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

var recordBrokerPeak func(*testing.T, *services.HCRecord)

func hcScanConfig(t *testing.T, c services.HCConfig) config.RedisConfig {
	t.Helper()
	if !strings.HasPrefix(c.ScanAddr, "127.0.0.1:") || c.ScanAddr == "127.0.0.1:6379" || c.Redis == c.ScanAddr || !strings.HasPrefix(c.ScanEnv, "ho02-") {
		t.Fatal("invalid scan endpoint")
	}
	return config.RedisConfig{Addr: c.ScanAddr, Environment: c.ScanEnv, Username: "scanner", Password: os.Getenv("HC03_SCAN_PASSWORD"), Enabled: c.ScanMode == "probe" || c.ScanMode == "coord", ScanEnabled: c.ScanMode == "coord"}
}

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
	if len(c.Legal) > 0 {
		t.Setenv("SLG_SQL_STATS", "1")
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
	g := &services.GameService{CityActors: os.Getenv("HC_CITY_ACTORS") == "1", Now: time.Now, DB: db, CheckUTC: clock.Check, MaxCatchup: 64, Observer: r}
	if os.Getenv("HC_ACTOR_FENCING") == "1" {
		g.FenceChecks = true
		g.ActorOwner = rand.Text()
	}
	if c.Trial == "bare" || c.Trial == "idlebare" {
		g.Observer = nil
	}
	if (c.Trial != "" || (c.Role == "broker" && c.ScanMode != "")) && recordBrokerPeak != nil {
		defer recordBrokerPeak(t, r)
	}
	if c.Redis != "" {
		g.CityCache, err = citycache.New(c.Binding, c.Redis, os.Getenv("HC03_PASSWORD"), false)
		must(err)
		defer g.CityCache.Close()
	}
	timeout := 55 * time.Second
	if c.LongWindow {
		timeout = 6 * time.Minute
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	go func() {
		signaled := false
		for ctx.Err() == nil {
			if !signaled && c.Role == "broker" && c.ExpectedAcks > 0 && r.CountValue("ack") >= c.ExpectedAcks {
				if err := os.WriteFile(filepath.Join(c.Dir, "broker.acks"), nil, 0600); err == nil {
					signaled = true
				}
			}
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
		if c.ScanMode != "" {
			cfg := config.Config{DSN: dsn, Redis: hcScanConfig(t, c), CityActors: g.CityActors, ScanBurst: os.Getenv("HC_SCAN_BURST") == "1", ScanDynamic: os.Getenv("HC_SCAN_DYNAMIC") == "1"}
			must(cfg.ValidateWorker())
			if c.DependencyTime != 0 {
				// Same fixed business instant as the HC01 serial reference.
				g.Now = func() time.Time { return time.Unix(c.DependencyTime, 0).UTC() }
				g.CheckUTC = nil
			}
			if c.ScanCrash != "" {
				if !cfg.Redis.ScanEnabled || c.Role != "w1" {
					t.Fatal("invalid crash mode")
				}
				g.Observer = &hoCrash{HCRecord: r, point: c.ScanCrash}
			}
			r.TrackPages = true
			time.Sleep(time.Until(c.Start.Add(100 * time.Millisecond)))
			r.Count("worker_start")
			Run(ctx, g, cfg)
			return
		}
		must(services.HCScan(ctx, g, r, c.Start.Add(100*time.Millisecond), time.Second))
	case "broker":
		if !strings.HasPrefix(c.Topic, "persistent://public/default/hc03-") {
			t.Fatal("invalid test topic")
		}
		conf := config.Config{PulsarURL: "pulsar://127.0.0.1:26691", PulsarTopic: c.Topic, PulsarSubscription: "hc03"}.WorkerDefaults()
		switch os.Getenv("HC04_CANDIDATE_DEPTH") {
		case "":
		case "32":
			conf.QueueDepth = 32
		default:
			t.Fatal("invalid HC04 candidate")
		}
		must(conf.ValidateWorker())
		r.Point("queue_depth", int64(conf.QueueDepth))
		if c.ScanMode != "" {
			conf.CityActors = g.CityActors
			conf.ActorFencing = g.ActorOwner != ""
			conf.ScanBurst = os.Getenv("HC_SCAN_BURST") == "1"
			conf.ScanDynamic = os.Getenv("HC_SCAN_DYNAMIC") == "1"
			conf.Redis = hcScanConfig(t, c)
			conf.DSN = dsn
			must(conf.ValidateWorker())
			Run(ctx, g, conf)
			return
		}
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
		if recordBrokerPeak != nil {
			recordBrokerPeak(t, r)
		}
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
		if len(c.Legal) > 0 {
			handler = hoSQL(handler, r)
		}
		if c.YieldMS != 0 {
			next := handler
			handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				ctx := services.WithHCYield(req.Context(), c.YieldMS, c.Role+"/"+req.Header.Get("X-HO-Operation"), r)
				next.ServeHTTP(w, req.WithContext(ctx))
			})
		}
		srv := httptest.NewServer(handler)
		defer srv.Close()
		client := srv.Client()
		client.Timeout = 15 * time.Second
		if len(c.Legal) > 0 {
			runHOCommands(t, c, client, srv.URL, r)
			return
		}
		var revisions [3]atomic.Int64
		var refresh [3]atomic.Bool
		call := func(index int, write bool) error {
			i := index % 3
			actor := c.Actors[i]
			path := fmt.Sprintf("%s/api/v1/worlds/%d/cities/%d", srv.URL, actor.World, actor.City)
			verb, body := "GET", ""
			resource := "city"
			reject := false
			if c.PrivateReads {
				switch (index / 3) % 4 {
				case 1:
					resource = "marches"
				case 3:
					resource = "reports"
				}
				reject = index == 5 || index == 11
				if reject {
					path = fmt.Sprintf("%s/api/v1/worlds/%d/cities/%d", srv.URL, actor.World, c.Actors[0].City)
				}
				if resource != "city" {
					path += "/" + resource + "?limit=10"
				} else if refresh[i].Swap(false) {
					r.Count("version_refresh")
				}
			}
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
			if c.PrivateReads && resource != "city" {
				if reject {
					if res.StatusCode != 404 || !strings.Contains(string(b), "private_record_unavailable") {
						return fmt.Errorf("third-party read %d", res.StatusCode)
					}
					r.Count("denied")
					return nil
				}
				var page struct {
					Data services.PrivatePage[json.RawMessage]
				}
				if res.StatusCode != 200 || json.Unmarshal(b, &page) != nil || page.Data.Items == nil || page.Data.Revision <= 0 || len(page.Data.Items) > 10 {
					return fmt.Errorf("private read %s %d %.100s", resource, res.StatusCode, b)
				}
				for _, row := range page.Data.Items {
					var fields map[string]any
					if json.Unmarshal(row, &fields) != nil || fields["kind"] == "incoming" && len(fields) != 4 || fields["role"] == "defender" && fields["march_id"] != nil || fields["stock"] != nil {
						return fmt.Errorf("unexpected projection")
					}
				}
				if revisions[i].Load() != page.Data.Revision {
					refresh[i].Store(true)
					r.Count("version_miss")
				}
				r.Duration(resource, elapsed)
				return nil
			}
			var out struct{ Data models.City }
			if res.StatusCode != 200 || json.Unmarshal(b, &out) != nil || out.Data.ID != actor.City || out.Data.ReadRevision <= 0 {
				return fmt.Errorf("bad city response %d %.120s", res.StatusCode, b)
			}
			revisions[i].Store(out.Data.ReadRevision)
			r.Duration(fmt.Sprintf("read_%d", i), elapsed)
			r.Point(fmt.Sprintf("rev_%d", i), out.Data.ReadRevision)
			return nil
		}
		if c.Role != "read" {
			offset := 100 * time.Millisecond
			if c.Trial == "early" {
				offset = 0
			}
			if c.Trial == "late" {
				offset = 250 * time.Millisecond
			}
			time.Sleep(time.Until(c.Start.Add(offset)))
			r.Count("probe_start")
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
				if err := call(i, false); err != nil {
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
