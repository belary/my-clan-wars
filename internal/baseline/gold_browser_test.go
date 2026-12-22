package baseline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"my-clan-wars/controllers"
)

func TestGoldBrowser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	stages := []string{"e1", "e2", "e3", "e4"}
	if stage := os.Getenv("SLG_GOLD_BROWSER_STAGE"); stage != "" {
		stages = []string{stage}
	}
	for _, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			start := time.Now().UTC().Truncate(time.Second)
			d := newDataset(t, 2, start)
			d.enableTestGold(t)
			var offset atomic.Int64
			d.game.Now = func() time.Time { return start.Add(time.Duration(offset.Load()) * time.Second) }
			t.Chdir("../..")
			a := controllers.InitController(d.game, "test-browser-member-a-only", d.cities[0].player)
			b := controllers.InitController(d.game, "test-browser-member-b-only", d.cities[1].player)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/__gold_test" && r.Method == "POST" && r.Header.Get("Authorization") == "Bearer test-browser-control-only" {
					var input struct {
						Advance int64
						Tick    bool
						Spend   *bool
					}
					if json.NewDecoder(r.Body).Decode(&input) != nil {
						w.WriteHeader(400)
						return
					}
					offset.Add(input.Advance)
					if input.Spend != nil {
						_, e := d.game.DB.ExecContext(r.Context(), `INSERT INTO world_gold_policy(world_id,revision,grant_enabled,spend_enabled,grant_batch,quote_version)
 SELECT world_id,revision+1,grant_enabled,?,grant_batch,quote_version FROM world_gold_policy WHERE world_id=? ORDER BY revision DESC LIMIT 1`, *input.Spend, d.world)
						if e != nil {
							t.Error(e)
							w.WriteHeader(500)
							return
						}
					}
					if input.Tick {
						if e := d.game.Tick(r.Context()); e != nil {
							t.Error(e)
							w.WriteHeader(500)
							return
						}
					}
					w.WriteHeader(204)
					return
				}
				if r.Header.Get("Authorization") == "Bearer test-browser-member-b-only" {
					b.ServeHTTP(w, r)
				} else {
					a.ServeHTTP(w, r)
				}
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", "scripts/check-gold.js", srv.URL, fmt.Sprint(d.world), fmt.Sprint(d.cities[0].city), fmt.Sprint(d.cities[1].city), stage)
			out, e := cmd.CombinedOutput()
			if e != nil {
				t.Fatalf("%v %s", e, out)
			}
			t.Log(string(out))
			audit, e := d.game.AuditGold(t.Context(), d.world)
			must(t, e)
			if audit.Mismatches+audit.OrderMismatches != 0 {
				t.Fatal(audit)
			}
		})
	}
}
