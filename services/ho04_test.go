//go:build hc03

package services

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
)

// Independently check dispatch, not just a successful final snapshot.
func (a *arena) ho04Check(t *testing.T, dir, prefix string, saved string) string {
	t.Helper()
	counts := map[string]int{}
	for _, role := range []string{"w1", "w2"} {
		var node HCRecord
		data, err := os.ReadFile(filepath.Join(dir, role+".json"))
		hcMust(t, err)
		hcMust(t, json.Unmarshal(data, &node))
		if node.Role != role || !node.TrackPages || node.Pool.MaxOpenConnections != 12 {
			t.Fatal("wrong worker", role)
		}
		for _, p := range node.Points {
			counts[p.Name]++
		}
	}
	root := a.scan.server.Root
	key := prefix + "{mist}:progress"
	cursor, err := redis.StringMap(root.Do("HGETALL", key))
	hcMust(t, err)
	owner, err := redis.Int(root.Do("EXISTS", prefix+"{mist}:owner"))
	hcMust(t, err)
	if owner != 0 || counts["redis_scan_fallback"] != 0 || counts["redis_lease_lost"] != 0 || counts["worker_start"] != 2 {
		t.Fatal("unexpected fallback or incomplete shutdown", counts)
	}
	if a.scan.mode == "coord" {
		if cursor["completed"] == "" || counts["redis_scan_completed"] == 0 || counts["redis_lease_acquired"] == 0 {
			t.Fatal("missing coordination", counts)
		}
	} else if cursor["completed"] != saved || counts["redis_lease_acquired"] != 0 || counts["redis_scan_started"] != 0 {
		t.Fatal("local worker changed shared cursor")
	}
	if scalar(t, a.s.DB, "SELECT COUNT(*) FROM world_event WHERE status<>1") != 0 {
		t.Fatal("unfinished events")
	}
	data, err := json.Marshal(map[string]any{"mode": a.scan.mode, "run": a.scan.server.RunID, "cursor": cursor, "counts": counts})
	hcMust(t, err)
	hcMust(t, os.WriteFile(filepath.Join(dir, "coord.txt"), data, 0600))
	return cursor["completed"]
}

func TestHO04InnoDB(t *testing.T) {
	root := hcGate(t)
	a := newArena(t, 20, "low", false)
	for _, fault := range []string{"timeout", "deadlock", "disconnect"} {
		t.Run(fault, func(t *testing.T) {
			prefix := a.hoRedis(t)
			a.scan.mode = "coord"
			dir := filepath.Join(root, fault)
			var start time.Time
			a.runWithFault(t, "api", dir, func() { a.breakPair(t, fault); start = time.Now() })
			a.ho04Check(t, dir, prefix, "")
			t.Logf("fault released through serial return verification including process launch %s", time.Since(start))
		})
	}
}

func TestHO04Mix(t *testing.T) {
	root := hcGate(t)
	for _, mode := range []string{"db100", "guard100", "legal2", "retry2"} {
		t.Run(mode, func(t *testing.T) {
			mixed := strings.HasSuffix(mode, "100")
			layout, n := "legal", 100
			if mixed {
				layout, n = "high", 50
			}
			a := newArena(t, n, layout, mixed)
			for i := 0; i <= 3; i++ {
				t.Run(fmt.Sprint(i), func(t *testing.T) {
					prefix := a.hoRedis(t)
					var saved string
					for _, variant := range []string{"local", "coord", "back"} {
						t.Run(variant, func(t *testing.T) {
							a.scan.mode = "local"
							if variant == "coord" {
								a.scan.mode = "coord"
							}
							parent := filepath.Join(root, variant)
							hcMust(t, os.MkdirAll(parent, 0700))
							dir := filepath.Join(parent, fmt.Sprintf("ho-%s-%d-%s-%d", layout, n, mode, i))
							a.runNodes(t, mode, dir)
							saved = a.ho04Check(t, dir, prefix, saved)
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

// Capture the exact outbox state after all publishers exit, before the
// synthetic fixture clock advances to the returns.
func (a *arena) ho04Claims(t *testing.T, dir string) {
	t.Helper()
	var node HCRecord
	raw, err := os.ReadFile(filepath.Join(dir, "broker.json"))
	hcMust(t, err)
	hcMust(t, json.Unmarshal(raw, &node))
	counts := map[string]int{}
	for _, p := range node.Points {
		counts[p.Name]++
		if p.Name == "queue_depth" && p.Value != 8 {
			t.Fatal("depth changed")
		}
	}
	if counts["queue_depth"] != 1 || counts["ack"] != a.count+2 || counts["received"] != counts["ack"] || counts["queue_full"] != counts["nack"] || counts["invalid_wake"] != 0 || counts["redis_scan_fallback"] != 0 || (counts["redis_scan_completed"] > 0) != (a.scan.mode == "coord") {
		t.Fatal("unexpected broker metrics", counts)
	}
	for _, b := range node.Battles {
		if b.Source != "consumer" || b.Outcome != "committed" {
			t.Fatal("unexpected battle", b.Source, b.Outcome)
		}
	}
	rows, err := a.s.DB.Query("SELECT id,event_type,status,publish_attempts,published_at IS NOT NULL FROM world_event WHERE world_id=? AND (event_type IN (3,4) OR publish_attempts>0) ORDER BY id", a.world)
	hcMust(t, err)
	defer rows.Close()
	type claim struct {
		ID                     int64
		Kind, Status, Attempts int
		Published              bool
	}
	var events []claim
	var attempts, receipts, open int
	for rows.Next() {
		var e claim
		hcMust(t, rows.Scan(&e.ID, &e.Kind, &e.Status, &e.Attempts, &e.Published))
		attempts += e.Attempts
		if e.Published {
			receipts++
		}
		if e.Kind != 4 && (e.Status != 1 || !e.Published) {
			t.Errorf("missing delivery %+v", e)
		}
		if e.Attempts > 0 && !e.Published {
			open++
			t.Logf("unconfirmed %+v", e)
		}
		events = append(events, e)
	}
	hcMust(t, rows.Err())
	raw, err = json.Marshal(events)
	hcMust(t, err)
	hcMust(t, os.WriteFile(filepath.Join(dir, "claims.txt"), raw, 0600))
	t.Logf("claims=%d receipts=%d failed=%d open=%d ack=%d", attempts, receipts, counts["publish_failed"], open, counts["ack"])
	if attempts != counts["publish_claim"] || receipts != counts["publish_receipt"] || attempts != receipts+open || open != counts["publish_failed"] {
		t.Fatal("unmatched outbox", counts)
	}
}

func TestHO04Shutdown(t *testing.T) { hoShutdown(t, 3) }

func hoShutdown(t *testing.T, rounds int) {
	root := hcGate(t)
	a := newArena(t, 20, "swap", true)
	for i := 0; i <= rounds; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			prefix := a.hoRedis(t)
			var saved string
			for _, mode := range []string{"local", "coord", "back"} {
				t.Run(mode, func(t *testing.T) {
					a.scan.mode = mode
					if mode == "back" {
						a.scan.mode = "local"
					}
					parent := filepath.Join(root, mode)
					hcMust(t, os.MkdirAll(parent, 0700))
					dir := filepath.Join(parent, fmt.Sprintf("broker-swap-pulsar-%d", i))
					a.runNodes(t, "pulsar", dir)
					if scalar(t, a.s.DB, "SELECT COUNT(*) FROM world_event WHERE status<>1") != 0 {
						t.Fatal("pending returns")
					}
					state, err := redis.StringMap(a.scan.server.Root.Do("HGETALL", prefix+"{mist}:progress"))
					hcMust(t, err)
					if mode == "coord" {
						saved = state["completed"]
						if saved == "" {
							t.Fatal("no shared progress")
						}
					} else if state["completed"] != saved {
						t.Fatal("changed progress")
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
