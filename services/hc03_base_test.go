//go:build hc03

package services

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/go-sql-driver/mysql"
	"my-clan-wars/internal/health"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func hcGate(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("HC03_OUT")
	if dir == "" || os.Getenv("HC03_UUID") == "" {
		t.Skip("requires HC03 isolated runner")
	}
	cfg, err := mysql.ParseDSN(os.Getenv("SLG_TEST_DSN"))
	hcMust(t, err)
	if cfg.Addr != "127.0.0.1:23491" || cfg.DBName != "" || cfg.Net != "tcp" || !filepath.IsAbs(dir) {
		t.Fatal("HC03 requires a dedicated instance and result directory")
	}
	return dir
}

func TestHC03Base(t *testing.T) {
	root := hcGate(t)
	for _, n := range []int{1, 10, 50, 100, 63, 64, 65} {
		for _, layout := range []string{"spread", "low"} {
			name := fmt.Sprintf("%s-%d", layout, n)
			t.Run(name, func(t *testing.T) {
				a := newArena(t, n, layout, false)
				for i := 0; i < 4; i++ {
					dir := filepath.Join(root, fmt.Sprintf("%s-%d", name, i))
					hcMust(t, os.Mkdir(dir, 0700))
					a.restore(t)
					due := time.Now().UTC().Truncate(time.Second).Add(2 * time.Second)
					a.shift(t, due)
					r := &HCRecord{Role: "w1"}
					game := &GameService{DB: a.s.DB, Now: time.Now, CheckUTC: (&health.Clock{}).Check, MaxCatchup: 64, Observer: r}
					ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
					done := make(chan error, 1)
					if !time.Now().Before(due) {
						cancel()
						t.Fatal("late fixture")
					}
					go func() { done <- HCScan(ctx, game, r, due.Add(100*time.Millisecond), time.Second) }()
					for {
						r.mu.Lock()
						remaining := n
						for _, b := range r.Battles {
							if b.Outcome == "committed" {
								remaining--
							}
						}
						r.mu.Unlock()
						if remaining == 0 || ctx.Err() != nil {
							break
						}
						select {
						case err := <-done:
							cancel()
							t.Fatal("scan terminated", err)
						case <-time.After(10 * time.Millisecond):
						}
					}
					// Let the current page finish before stopping.
					for ctx.Err() == nil {
						r.mu.Lock()
						closed := 0
						for _, p := range r.Points {
							if p.Name == "scan_start" {
								closed++
							}
							if p.Name == "scan_stop" {
								closed--
							}
						}
						r.mu.Unlock()
						if closed == 0 {
							break
						}
						time.Sleep(time.Millisecond)
					}
					cancel()
					err := <-done
					hcMust(t, r.Save(filepath.Join(dir, "w1.json"), game.DB))
					hcMust(t, err)
					a.check(t, dir, due)
				}
			})
			if t.Failed() {
				return
			}
		}
	}
}

type hcSummary struct {
	Due                                         time.Time
	Attempts, Unique                            int
	FirstMS, P50MS, P95MS, P99MS, LastMS, GapMS float64
}

func (a *arena) check(t *testing.T, dir string, due time.Time) {
	t.Helper()
	var summary hcSummary
	summary.Due = due
	nodes, err := filepath.Glob(filepath.Join(dir, "*.json"))
	hcMust(t, err)
	seen := map[int64]bool{}
	var delays []time.Duration
	db := a.s.DB
	for _, node := range nodes {
		var r HCRecord
		raw, err := os.ReadFile(node)
		hcMust(t, err)
		hcMust(t, json.Unmarshal(raw, &r))
		for _, b := range r.Battles {
			summary.Attempts++
			if b.Outcome == "duplicate" || b.Outcome == "dependency" {
				continue
			}
			if b.Outcome != "committed" || !b.ClockValid || b.End.Before(b.Due) || seen[b.Event] || b.World != a.world {
				t.Fatal("invalid commit", b)
			}
			if scalar(t, db, `SELECT COUNT(*) FROM world_event e JOIN battle_report b ON b.world_id=e.world_id AND b.march_id=e.subject_id
 WHERE e.id=? AND e.event_type=3 AND e.status=1 AND e.subject_id=? AND b.attacker_city_id=? AND b.defender_city_id=? AND b.battle_at=?`, b.Event, b.March, b.Attacker, b.Defender, b.Due) != 1 {
				t.Fatal("unmatched report")
			}
			seen[b.Event] = true
			delays = append(delays, b.End.Sub(b.Due))
		}
	}
	if len(seen) != a.count {
		t.Fatal("wrong number of commits", len(seen), a.count)
	}
	summary.Unique = len(seen)
	sort.Slice(delays, func(i, j int) bool { return delays[i] < delays[j] })
	ms := func(d time.Duration) float64 { return float64(d) / 1e6 }
	at := func(p int) float64 { return ms(delays[(p*len(delays)+99)/100-1]) }
	summary.FirstMS = ms(delays[0])
	summary.P50MS = at(50)
	summary.P95MS = at(95)
	summary.P99MS = at(99)
	summary.LastMS = at(100)
	if a.count >= 65 {
		summary.GapMS = ms(delays[64] - delays[63])
	}
	hcCompare(t, a.ref[1], a.snapshot(t, due.Sub(a.due)))
	a.returns(t, due)
	hcCompare(t, a.ref[2], a.snapshot(t, due.Sub(a.due)))
	raw, err := json.Marshal(summary)
	hcMust(t, err)
	hcMust(t, os.WriteFile(filepath.Join(dir, "verified.txt"), raw, 0600))
	t.Logf("verified %s n=%d attempts=%d first=%.1f last=%.1f gap=%.1f", filepath.Base(dir), a.count, summary.Attempts, summary.FirstMS, summary.LastMS, summary.GapMS)
}
