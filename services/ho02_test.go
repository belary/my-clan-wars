//go:build hc03

package services

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	proc "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/config"
	"my-clan-wars/internal/testredis"
)

type hoScan struct {
	server    *testredis.Server
	env, mode string
}

func hoStats(t *testing.T, s *testredis.Server) map[string]int64 {
	raw, err := redis.String(s.Root.Do("INFO", "commandstats"))
	hcMust(t, err)
	counts := map[string]int64{}
	for _, line := range strings.Split(raw, "\r\n") {
		name, rest, ok := strings.Cut(line, ":calls=")
		if !ok {
			continue
		}
		var calls int64
		_, err = fmt.Sscan(strings.Split(rest, ",")[0], &calls)
		hcMust(t, err)
		counts[strings.TrimPrefix(name, "cmdstat_")] = calls
	}
	return counts
}

func TestHO02Matrix(t *testing.T) {
	root := hcGate(t)
	for _, item := range []struct {
		layout   string
		n        int
		controls bool
	}{
		{"low", 100, false}, {"high", 100, false}, {"spread", 100, false}, {"low", 100, true}, {"spread", 129, true}, {"legal", 100, false},
	} {
		group := fmt.Sprintf("%s-%d-%t", item.layout, item.n, item.controls)
		t.Run(group, func(t *testing.T) {
			a := newArena(t, item.n, item.layout, item.controls)
			for round := 0; round <= 5; round++ {
				t.Run(fmt.Sprint(round), func(t *testing.T) {
					prefix := a.hoRedis(t)
					s := a.scan.server
					var saved string
					for _, mode := range []string{"local", "probe", "coord", "back"} {
						a.scan.mode = mode
						t.Run(mode, func(t *testing.T) {
							parent := filepath.Join(root, mode)
							hcMust(t, os.MkdirAll(parent, 0700))
							name, trial := group+"-two", "two"
							if item.layout == "legal" {
								name, trial = "legal-100-legal2", "legal2"
							}
							dir := filepath.Join(parent, fmt.Sprintf("ho-%s-%d", name, round))
							before := hoStats(t, s)
							a.runNodes(t, trial, dir)
							after := hoStats(t, s)
							for k, n := range before {
								after[k] -= n
							}
							progress, err := redis.StringMap(s.Root.Do("HGETALL", prefix+"{mist}:progress"))
							hcMust(t, err)
							owner, err := redis.Int(s.Root.Do("EXISTS", prefix+"{mist}:owner"))
							hcMust(t, err)
							if owner != 0 {
								t.Fatal("owner survived shutdown")
							}
							if mode == "coord" {
								if progress["completed"] == "" || after["eval"] == 0 || after["hset"] == 0 {
									t.Fatal("missing shared progress", after)
								}
								saved = progress["completed"]
							} else if progress["completed"] != saved || after["eval"] != 0 {
								t.Fatal("unexpected coordination")
							}
							if (mode == "probe" || mode == "coord") && after["ping"] < 2 {
								t.Fatal("missing probes")
							}
							delete(progress, "completed")
							data, err := json.Marshal(map[string]any{"mode": mode, "run": s.RunID, "commands": after, "cursor": progress})
							hcMust(t, err)
							hcMust(t, os.WriteFile(filepath.Join(dir, "scan.txt"), data, 0600))
						})
						if t.Failed() {
							return
						}
					}
				})
				if t.Failed() {
					return
				}
			}
		})
		if t.Failed() {
			return
		}
	}
}

func (a *arena) hoRedis(t *testing.T) string {
	s := testredis.Start(t)
	a.scan = &hoScan{server: s, env: "ho02-" + rand.Text()}
	prefix, err := (config.RedisConfig{Environment: a.scan.env}).ScanPrefix(a.dsn)
	hcMust(t, err)
	_, err = s.Root.Do("ACL", "SETUSER", "scanner", "on", ">"+s.Password, "~"+prefix+"*", "+ping", "+set", "+get", "+del", "+hset", "+hmget", "+eval", "+time", "+expire", "+pexpire")
	hcMust(t, err)
	return prefix
}

// Exercise real paired arrivals, not just the standalone lease API.
func TestHO02Crash(t *testing.T) {
	root := hcGate(t)
	a := newArena(t, 20, "low", false)
	for _, point := range []string{"mid", "cursor"} {
		t.Run(point, func(t *testing.T) {
			a.restore(t)
			prefix := a.hoRedis(t)
			s := a.scan.server
			dir := filepath.Join(root, point)
			hcMust(t, os.Mkdir(dir, 0700))
			due := time.Now().UTC().Truncate(time.Second).Add(2 * time.Second)
			a.shift(t, due)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			child := func(role, crash string, at time.Time) *proc.Cmd {
				cfg := HCConfig{Role: role, Dir: dir, World: a.world, Start: at, ScanEnv: a.scan.env, ScanMode: "coord", ScanAddr: s.Address, ScanCrash: crash}
				raw, err := json.Marshal(cfg)
				hcMust(t, err)
				cmd := proc.CommandContext(ctx, os.Getenv("HC03_BIN"), "-test.run=^TestHC03Node$", "-test.v")
				cmd.Env = append(os.Environ(), "HC03_NODE="+string(raw), "HC03_DSN="+a.dsn, "HC03_SCAN_PASSWORD="+s.Password)
				return cmd
			}
			first := child("w1", point, due)
			out, err := first.CombinedOutput()
			if err == nil || first.ProcessState == nil || first.ProcessState.ExitCode() != 73 {
				t.Fatalf("owner: %v %s", err, out)
			}
			start := time.Now()
			n := scalar(t, a.s.DB, "SELECT COUNT(*) FROM battle_report WHERE world_id=?", a.world)
			if (point == "mid" && n != 1) || (point == "cursor" && n != 20) {
				t.Fatalf("wrong crash point %d", n)
			}
			ttl, err := redis.Int(s.Root.Do("PTTL", prefix+"{mist}:owner"))
			hcMust(t, err)
			exists, err := redis.Int(s.Root.Do("EXISTS", prefix+"{mist}:progress"))
			hcMust(t, err)
			if ttl <= 0 || exists != 0 {
				t.Fatal("missing owner or premature progress")
			}
			next := child("w2", "", time.Now().Add(400*time.Millisecond))
			hcMust(t, next.Start())
			defer func() {
				if next.ProcessState == nil {
					cancel()
					next.Wait()
				}
			}()
			for {
				if time.Since(start) > 9*time.Second {
					t.Fatal("no takeover")
				}
				done, err := redis.Int(s.Root.Do("HEXISTS", prefix+"{mist}:progress", "completed"))
				hcMust(t, err)
				if done == 1 {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			hcMust(t, os.WriteFile(filepath.Join(dir, "stop"), nil, 0600))
			hcMust(t, next.Wait())
			var record HCRecord
			data, err := os.ReadFile(filepath.Join(dir, "w2.json"))
			hcMust(t, err)
			hcMust(t, json.Unmarshal(data, &record))
			busy, completed := 0, 0
			for _, p := range record.Points {
				switch p.Name {
				case "redis_lease_busy":
					busy++
				case "redis_scan_completed":
					completed++
				case "redis_scan_fallback":
					t.Fatal("unexpected fallback")
				}
			}
			if busy == 0 || completed == 0 || len(record.Battles) != 20-int(n) {
				t.Fatal("takeover mismatch", busy, completed, len(record.Battles))
			}
			t.Logf("committed before exit=%d ttl=%dms takeover and drain=%v", n, ttl, time.Since(start))
			hcCompare(t, a.ref[1], a.snapshot(t, due.Sub(a.due)))
			a.returns(t, due)
			hcCompare(t, a.ref[2], a.snapshot(t, due.Sub(a.due)))
		})
	}
}

// Existing lease tests use anonymous loopback connections. Restrict those
// connections to the test scan namespace on a newly created child only.
func TestHO02FaultSuite(t *testing.T) {
	hcGate(t)
	if os.Getenv("SLG_TEST_PULSAR_URL") != "pulsar://127.0.0.1:26691" {
		t.Fatal("dedicated broker required")
	}
	s := testredis.Start(t)
	_, err := s.Root.Do("ACL", "SETUSER", "default", "reset", "on", "nopass", "~my-clan-wars:test:*", "+ping", "+set", "+get", "+del", "+hset", "+hmget", "+eval", "+time", "+expire", "+pexpire", "+exists", "+pttl")
	hcMust(t, err)
	t.Setenv("SLG_TEST_REDIS_ADDR", s.Address)
	t.Setenv("SLG_TEST_REDIS_SERVER", os.Getenv("SLG_CITY_TEST_SERVER"))
	t.Setenv("SLG_SCAN_CHILD", "")
	t.Setenv("SLG_LEASE_EXIT_CHILD", "")
	t.Log("isolated Redis", s.Address, s.RunID)
	for _, spec := range []struct{ pkg, pattern string }{
		{"worker", "^Test(Lease.*|ScanQueryFailure|HO02ReplyLoss)$"},
		{"internal/baseline", "^Test(ScanSharedPages|ScanPageAbort|ScanRound|ScanCrash|ScanScaleRollback|ScanLostLease|ScanOutages|ScanUncertainCursor|HO02SlowPage)$"},
	} {
		cmd := proc.CommandContext(t.Context(), "go", "test", "-tags", "hc03", "-count=1", "-timeout", "8m", "-v", "./"+spec.pkg, "-run", spec.pattern)
		cmd.Dir = ".."
		out, err := cmd.CombinedOutput()
		t.Log(string(out))
		hcMust(t, err)
		if strings.Contains(string(out), "--- SKIP:") || !strings.Contains(string(out), "--- PASS: TestHO02") {
			t.Fatal("incomplete fault coverage")
		}
	}
}
