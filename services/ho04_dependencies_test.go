//go:build hc03

package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	proc "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/gomodule/redigo/redis"
)

// Use the same dependency graph and immutable serial checks as HC01. The
// workers must reach each expected state before duplicate wakes are replayed.
func TestHO04Dependencies(t *testing.T) {
	root := hcGate(t)
	for _, persisted := range []bool{false, true} {
		name := fmt.Sprintf("persisted-%t", persisted)
		t.Run(name, func(t *testing.T) { ho04Chain(t, filepath.Join(root, name), persisted) })
	}
}

func ho04Chain(t *testing.T, root string, persisted bool) {
	hcMust(t, os.Mkdir(root, 0700))
	var a *arena
	var prefix, completed string
	hcDependencyRun(t, false, func(f *fixture, stage string) {
		if a == nil {
			var id, schema string
			hcMust(t, f.s.DB.QueryRow("SELECT @@server_uuid,DATABASE()").Scan(&id, &schema))
			if id != os.Getenv("HC03_UUID") || !strings.HasPrefix(schema, "slg_test_") {
				t.Fatal("wrong database")
			}
			cfg, err := mysql.ParseDSN(os.Getenv("SLG_TEST_DSN"))
			hcMust(t, err)
			cfg.DBName = schema
			a = &arena{fixture: f, dsn: cfg.FormatDSN()}
			prefix = a.hoRedis(t)
		}
		if stage == "released" {
			a.unknownArrival(t, persisted)
		}
		dir := filepath.Join(root, stage)
		hcMust(t, os.Mkdir(dir, 0700))
		server := a.scan.server
		start := time.Now().Add(500 * time.Millisecond)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		var nodes []*proc.Cmd
		defer func() {
			cancel()
			for _, cmd := range nodes {
				if cmd.ProcessState == nil {
					cmd.Wait()
				}
			}
		}()
		for _, role := range []string{"w1", "w2"} {
			c := HCConfig{Role: role, Dir: dir, World: f.world, Start: start, ScanMode: "coord", ScanAddr: server.Address, ScanEnv: a.scan.env, DependencyTime: f.clock.Load()}
			payload, err := json.Marshal(c)
			hcMust(t, err)
			cmd := proc.CommandContext(ctx, os.Getenv("HC03_BIN"), "-test.run=^TestHC03Node$", "-test.v")
			cmd.Env = append(os.Environ(), "HC03_NODE="+string(payload), "HC03_DSN="+a.dsn, "HC03_SCAN_PASSWORD="+server.Password)
			log, err := os.Create(filepath.Join(dir, role+".log"))
			hcMust(t, err)
			defer log.Close()
			cmd.Stdout, cmd.Stderr = log, log
			hcMust(t, cmd.Start())
			nodes = append(nodes, cmd)
		}
		for {
			if ctx.Err() != nil {
				t.Fatal("no completed page", stage)
			}
			state, err := redis.StringMap(server.Root.Do("HGETALL", prefix+"{mist}:progress"))
			hcMust(t, err)
			if state["completed"] != "" && state["completed"] != completed {
				completed = state["completed"]
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		hcMust(t, os.WriteFile(filepath.Join(dir, "stop"), nil, 0600))
		counts := map[string]int{}
		for i, cmd := range nodes {
			hcMust(t, cmd.Wait())
			var node HCRecord
			raw, err := os.ReadFile(filepath.Join(dir, []string{"w1.json", "w2.json"}[i]))
			hcMust(t, err)
			hcMust(t, json.Unmarshal(raw, &node))
			for _, p := range node.Points {
				counts[p.Name]++
			}
		}
		expected := map[string]int{"retry": 2, "terminal": 2, "released": 5, "return": 5}
		reports := scalar(t, f.s.DB, "SELECT COUNT(*) FROM battle_report")
		pending := scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event WHERE status<>1")
		if counts["redis_scan_completed"] != 1 || counts["redis_scan_fallback"] != 0 || reports != int64(expected[stage]) ||
			((stage == "retry" || stage == "terminal") && counts["scan_blocked"] == 0) || (stage == "return" && pending != 0) {
			t.Fatal(stage, reports, pending, counts)
		}
		t.Logf("phase=%s reports=%d pending=%d blocked=%d", stage, reports, pending, counts["scan_blocked"])
	})
}

// Reuse the HC02 transport shim on the earliest arrival of the chain. The
// old wake is replayed by HC01 only after coordinated recovery has finished.
func (a *arena) unknownArrival(t *testing.T, persisted bool) {
	cfg, err := mysql.ParseDSN(a.dsn)
	hcMust(t, err)
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	connector, err := mysql.NewConnector(cfg)
	hcMust(t, err)
	pool := sql.OpenDB(arrivalConnector{connector, persisted})
	defer pool.Close()
	g := &GameService{DB: pool, Now: a.s.Now, MaxCatchup: 64}
	obs := recordArrivals(g)
	var w Wake
	hcMust(t, a.s.DB.QueryRow("SELECT world_id,city_id,id FROM world_event WHERE status=0 AND event_type=3 ORDER BY due_at,priority,id LIMIT 1").Scan(&w.World, &w.City, &w.Event))
	start := time.Now()
	err = g.HandleWake(t.Context(), w)
	if !errors.Is(err, io.ErrUnexpectedEOF) || len(obs.samples) != 1 || obs.samples[0].Outcome != "commit_unknown" || obs.counts["event_committed"] != 0 {
		t.Fatal(err, obs.counts)
	}
	reports := scalar(t, a.s.DB, "SELECT COUNT(*) FROM battle_report")
	if (persisted && reports != 3) || (!persisted && reports != 2) {
		t.Fatal("unreconciled commit", reports)
	}
	t.Logf("event=%d commit_unknown persisted=%t reconciled reports=%d elapsed=%s", w.Event, persisted, reports, time.Since(start))
}
