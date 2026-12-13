package baseline

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"my-clan-wars/controllers"
)

func TestBrowserRecovery(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("set SLG_TEST_BROWSER=1 with Playwright and Chrome installed")
	}
	start := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	d := newDataset(t, 2, start)
	t.Chdir("../..")
	// The test router keeps a common origin when switching two development identities.
	const tokenA, tokenB = "test-browser-member-a-only", "test-browser-member-b-only"
	a := controllers.InitController(d.game, tokenA, d.cities[0].player)
	b := controllers.InitController(d.game, tokenB, d.cities[1].player)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer "+tokenB {
			b.ServeHTTP(w, r)
			return
		}
		a.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "scripts/check-recovery.js", srv.URL, fmt.Sprint(d.world), fmt.Sprint(d.cities[0].city), fmt.Sprint(d.cities[1].city))
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v %s", err, output)
	}
	t.Log(string(output))
	for i := range d.cities {
		s := &d.cities[i]
		must(t, d.game.DB.QueryRow("SELECT request_id FROM command_request WHERE world_player_id=?", s.member).Scan(&s.request))
		s.order, err = d.build(t.Context(), i)
		must(t, err)
	}
	d.game.Now = func() time.Time { return start.Add(150 * time.Second) }
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)
}
