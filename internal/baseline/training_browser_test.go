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

func TestTrainingBrowser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	for _, stage := range []string{"t13", "t14"} {
		if only := os.Getenv("SLG_TRAINING_BROWSER_STAGE"); only != "" && only != stage {
			continue
		}
		t.Run(stage, func(t *testing.T) {
			d := trainingDataset(t, 2)
			// Both published factions are represented in this isolated fixture.
			var forest int64
			must(t, d.game.DB.QueryRow("SELECT id FROM cfg_faction WHERE code='forest' AND ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?)", d.world).Scan(&forest))
			_, err := d.game.DB.Exec("UPDATE world_player SET faction_id=? WHERE id=?", forest, d.cities[1].member)
			must(t, err)
			_, err = d.game.DB.Exec("UPDATE city_mist_stock SET faction_id=? WHERE city_id=?", forest, d.cities[1].city)
			must(t, err)
			_, err = d.game.DB.Exec("UPDATE cfg_troop SET train_seconds=300")
			must(t, err)
			start := time.Now().UTC().Truncate(time.Second)
			var offset atomic.Int64
			d.game.Now = func() time.Time { return start.Add(time.Duration(offset.Load()) * time.Second) }
			t.Chdir("../..")
			a := controllers.InitController(d.game, "test-browser-member-a-only", d.cities[0].player)
			b := controllers.InitController(d.game, "test-browser-member-b-only", d.cities[1].player)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/__training_test" && r.Method == "POST" && r.Header.Get("Authorization") == "Bearer test-browser-control-only" {
					var input struct {
						Advance int64
						Tick    bool
					}
					if json.NewDecoder(r.Body).Decode(&input) != nil {
						w.WriteHeader(400)
						return
					}
					offset.Add(input.Advance)
					if input.Tick {
						if err := d.game.Tick(r.Context()); err != nil {
							t.Error(err)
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
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", "scripts/check-training.js", server.URL, fmt.Sprint(d.world), fmt.Sprint(d.cities[0].city), fmt.Sprint(d.cities[1].city), stage)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("browser: %v %s", err, out)
			}
			t.Log(string(out))
			for _, actor := range d.cities {
				checkTrainingDetails(t, d, actor.city)
			}
			var n int
			must(t, d.game.DB.QueryRow("SELECT COUNT(*) FROM gold_ledger WHERE reason=3").Scan(&n))
			if n != 0 {
				t.Fatal("training created gold consumption")
			}
		})
	}
}
