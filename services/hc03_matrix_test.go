//go:build hc03

package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	proc "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-clan-wars/internal/citycache"
)

type campaign struct {
	name, layout string
	n            int
	modes        []string
}

func TestHC03Matrix(t *testing.T) {
	root := hcGate(t)
	groups := []campaign{
		{"multi-spread", "spread", 100, []string{"two", "api"}},
		{"multi-low", "low", 100, []string{"two", "api"}},
		{"multi-high", "high", 100, []string{"two", "api"}},
		{"broker", "high", 20, []string{"pulsar"}},
		{"broker-swap", "swap", 20, []string{"pulsar"}},
		{"mix", "high", 50, []string{"db0", "db20", "db100", "guard0", "guard20", "guard100"}},
		{"sustained20", "stream", 100, []string{"scan"}},
		{"sustained50", "stream50", 100, []string{"scan"}},
	}
	for _, group := range groups {
		t.Run(group.name, func(t *testing.T) {
			controls := group.name == "mix" || strings.HasPrefix(group.name, "broker")
			a := newArena(t, group.n, group.layout, controls)
			for _, mode := range group.modes {
				for round := 0; round < 4; round++ {
					label := fmt.Sprintf("%s-%s-%d", group.name, mode, round)
					dir := filepath.Join(root, label)
					t.Run(label, func(t *testing.T) { a.runNodes(t, mode, dir) })
					if t.Failed() {
						return
					}
				}
			}
		})
		if t.Failed() {
			return
		}
	}
}

func (a *arena) runNodes(t *testing.T, mode, dir string) {
	a.runWithFault(t, mode, dir, nil)
}

func (a *arena) runWithFault(t *testing.T, mode, dir string, inject func()) {
	hcMust(t, os.Mkdir(dir, 0700))
	a.restore(t)
	timeout := 60 * time.Second
	if a.window > 5 {
		timeout = 6 * time.Minute
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	db := a.s.DB
	var allow strings.Builder
	c := HCConfig{LongWindow: a.window > 5, Dir: dir, World: a.world, Actors: []MarchTarget{a.target, a.home}}
	if a.cold.City != 0 {
		c.Actors = append(c.Actors, a.cold)
	}
	c.PrivateReads = strings.Contains(mode, "private")
	c.Legal = a.legal
	c.Actors = append(c.Actors, a.extra...)
	for _, actor := range c.Actors {
		var secret [32]byte
		_, err := rand.Read(secret[:])
		hcMust(t, err)
		token := fmt.Sprintf("%x", secret)
		c.Tokens = append(c.Tokens, token)
		fmt.Fprintf(&allow, "%x %d %d\n", sha256.Sum256([]byte(token)), actor.Player, time.Now().Unix()+600)
	}
	allowFile := filepath.Join(dir, "allow")
	hcMust(t, os.WriteFile(allowFile, []byte(allow.String()), 0600))
	defer os.Remove(allowFile)
	var roles []string
	lead := 2
	switch mode {
	case "legal1", "legal2", "retry1", "retry2", "alone", "idle", "idlebare":
		roles = []string{"api1"}
		if mode != "alone" {
			roles = append(roles, "w1", "w2")
		}
		if strings.HasSuffix(mode, "2") {
			roles = append(roles, "api2")
		}
	case "two":
		roles = []string{"w1", "w2"}
	case "oneapi":
		roles = []string{"w1", "w2", "api1"}
	case "early", "late", "bare", "api":
		roles = []string{"w1", "w2", "api1", "api2"}
	case "pulsar":
		lead = 4
		roles = []string{"broker"}
		c.Topic = fmt.Sprintf("persistent://public/default/hc03-%x", []byte(rand.Text()))
	case "scan":
		roles = []string{"w1"}
	default:
		roles = []string{"w1", "read"}
		if a.scan != nil {
			roles = []string{"w1", "w2", "read"}
		}
		if strings.HasSuffix(mode, "20") {
			c.Reads = 20
		} else if strings.HasSuffix(mode, "100") {
			c.Reads = 100
		}
	}
	if strings.HasPrefix(filepath.Base(dir), "ho-") {
		c.Trial = mode
		c.YieldMS = a.yieldMS
	}
	var password, scanPassword string
	if a.scan != nil {
		c.ScanAddr, c.ScanEnv, c.ScanMode = a.scan.server.Address, a.scan.env, a.scan.mode
		scanPassword = a.scan.server.Password
	}
	var admin *citycache.Client
	if strings.HasPrefix(mode, "guard") {
		var rule int64
		var published time.Time
		var gen string
		hcMust(t, db.QueryRow("SELECT r.id,r.published_at,w.cache_gen FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE w.id=?", a.world).Scan(&rule, &published, &gen))
		var id [16]byte
		_, err := rand.Read(id[:])
		hcMust(t, err)
		redis := hcRedis(t, a.world, fmt.Sprintf("%x", id))
		c.Redis, password = redis.Address, redis.Password
		c.Binding = citycache.Binding{World: a.world, Dataset: "hc03", Generation: fmt.Sprintf("%x", id), RunID: redis.RunID, Identity: fmt.Sprintf("%x", sha256.Sum256([]byte(allow.String()))), Rule: citycache.Revision(rule, published)}
		admin, err = citycache.New(c.Binding, c.Redis, redis.Admin, true)
		hcMust(t, err)
		defer admin.Close()
		hcMust(t, admin.Enable(ctx, db, gen))
	}
	if c.LongWindow {
		lead = 10
	}
	start := func() time.Time { return time.Now().UTC().Truncate(time.Second).Add(time.Duration(lead) * time.Second) }
	due := start()
	if inject != nil {
		due = time.Now().UTC().Truncate(time.Second)
	}
	a.shift(t, due)
	c.Start = due
	if inject != nil {
		inject()
		hcCompare(t, a.ref[0], a.snapshot(t, due.Sub(a.due)))
		c.Start = start()
	}
	// The controls were prepared before the marches. Publish all wakeups
	// in a stable order, with unrelated work at the back of this burst.
	if mode == "pulsar" {
		if os.Getenv("HC_CITY_ACTORS") == "1" {
			c.ExpectedAcks = a.count + 2
		}
		exec(t, db, "UPDATE world_event SET publish_after=TIMESTAMPADD(MICROSECOND,IF(event_type=3,0,1000),UTC_TIMESTAMP(3)-INTERVAL 1 SECOND) WHERE status=0")
	}
	var processes []*proc.Cmd
	for _, role := range roles {
		c.Role = role
		payload, err := json.Marshal(c)
		hcMust(t, err)
		cmd := proc.CommandContext(ctx, os.Getenv("HC03_BIN"), "-test.run=^TestHC03Node$", "-test.v")
		cmd.Env = append(os.Environ(), "HC03_NODE="+string(payload), "HC03_DSN="+a.dsn, "HC03_PASSWORD="+password, "HC03_SCAN_PASSWORD="+scanPassword)
		log, err := os.Create(filepath.Join(dir, role+".log"))
		hcMust(t, err)
		defer log.Close()
		cmd.Stdout, cmd.Stderr = log, log
		hcMust(t, cmd.Start())
		processes = append(processes, cmd)
	}
	deadline := c.Start.Add(45 * time.Second)
	if c.LongWindow {
		deadline = c.Start.Add(5 * time.Minute)
	}
	watch := &HCRecord{Role: "monitor"}
	watch.Point("target_shard", int64(HCShard(a.target)))
	if a.cold.City != 0 {
		watch.Point("build_shard", int64(HCShard(a.cold)))
		watch.Point("training_shard", int64(HCShard(a.train)))
	}
	var cutoff int64
	if len(c.Legal) > 0 {
		cutoff = scalar(t, db, "SELECT COALESCE(MAX(id),0) FROM world_event")
		if cutoff == 0 {
			t.Fatal("missing legal fixture history")
		}
	}
	var measured *hoMonitor
	if c.Trial != "" {
		measured = hoStart(t, db, watch)
	}
	time.Sleep(time.Until(c.Start))
	// A first visible commit is an upper bound: record the polling timestamp
	// independently of processed_at, which is sampled before the writes.
	var build, train bool
	for {
		var pending, building, training, waiting int
		query := `SELECT COUNT(*),COALESCE(SUM(event_type=1),0),COALESCE(SUM(event_type=2),0),
 (SELECT COUNT(*) FROM performance_schema.data_lock_waits w JOIN performance_schema.data_locks l ON l.ENGINE=w.ENGINE AND l.ENGINE_LOCK_ID=w.REQUESTING_ENGINE_LOCK_ID WHERE l.OBJECT_SCHEMA=DATABASE())
 FROM world_event WHERE status<>1 AND event_type IN (1,2,3) `
		if cutoff != 0 {
			query += fmt.Sprintf("AND id<=%d", cutoff)
		}
		hcMust(t, db.QueryRowContext(ctx, query).Scan(&pending, &building, &training, &waiting))
		if measured != nil && waiting > 0 {
			measured.sample(t)
		}
		watch.Point("pending", int64(pending))
		watch.Point("waits", int64(waiting))
		if a.cold.City != 0 {
			if !build && building == 0 {
				watch.Count("build_visible")
				build = true
			}
			if !train && training == 0 {
				watch.Count("train_visible")
				train = true
			}
		}
		if pending == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Allow pending HTTP probes and message acknowledgements to drain.
	// Actor catch-up may finish the business work ahead of a NACK replay.
	// Keep the same ACK assertion, while measuring game and ACK timing separately.
	if c.ExpectedAcks > 0 {
		until := time.Now().Add(15 * time.Second)
		for {
			if _, err := os.Stat(filepath.Join(dir, "broker.acks")); err == nil {
				break
			}
			if time.Now().After(until) {
				t.Error("broker acknowledgements not drained")
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	if strings.HasPrefix(mode, "db") || strings.HasPrefix(mode, "guard") {
		time.Sleep(time.Until(c.Start.Add(3200 * time.Millisecond)))
	}
	if len(c.Legal) > 0 {
		for _, role := range roles {
			if !strings.HasPrefix(role, "api") {
				continue
			}
			for {
				if _, err := os.Stat(filepath.Join(dir, role+".done")); err == nil {
					break
				}
				if time.Now().After(c.Start.Add(12 * time.Second)) {
					t.Errorf("missing completion %s", role)
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
		}
	}
	time.Sleep(180 * time.Millisecond)
	if measured != nil {
		measured.finish(t)
	}
	hcMust(t, watch.Save(filepath.Join(dir, "monitor.json"), db))
	hcMust(t, os.WriteFile(filepath.Join(dir, "stop"), nil, 0600))
	for _, cmd := range processes {
		if err := cmd.Wait(); err != nil {
			t.Errorf("node %d: %v (see %s)", cmd.Process.Pid, err, dir)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	if mode == "pulsar" && a.scan != nil {
		a.ho04Claims(t, dir)
	}
	if admin != nil {
		hcMust(t, admin.Disable(ctx, db))
	}
	if len(c.Legal) > 0 {
		a.checkLegal(t, dir, due, mode)
		return
	}
	if mode == "bare" {
		hcCompare(t, a.ref[1], a.snapshot(t, due.Sub(a.due)))
		a.returns(t, due)
		hcCompare(t, a.ref[2], a.snapshot(t, due.Sub(a.due)))
		hcMust(t, os.WriteFile(filepath.Join(dir, "bare.txt"), []byte(due.Format(time.RFC3339)), 0600))
		return
	}
	a.check(t, dir, due)
}

func TestHC03Preflight(t *testing.T) {
	root := hcGate(t)
	a := newArena(t, 3, "high", true)
	for _, mode := range []string{"api", "pulsar", "db20", "guard20"} {
		t.Run(mode, func(t *testing.T) { a.runNodes(t, mode, filepath.Join(root, mode)) })
	}
}
