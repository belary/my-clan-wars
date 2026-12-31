package baseline

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"my-clan-wars/controllers"
	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

func TestG11Browser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	start := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)
	d := newDataset(t, 1, start)
	home := d.cities[0]
	ctx := t.Context()
	tx, err := d.game.DB.BeginTx(ctx, nil)
	must(t, err)
	defer tx.Rollback()
	_, err = tx.Exec(`UPDATE city_building cb JOIN cfg_building b ON b.id=cb.building_type_id
 SET cb.level=5 WHERE cb.city_id=? AND b.code='main'`, home.city)
	must(t, err)
	stock, err := models.LoadMist(ctx, tx, home.city)
	must(t, err)
	state, err := citystate.Derive(ctx, tx, home.city, stock)
	must(t, err)
	must(t, tx.QueryRow("SELECT read_rev FROM city_mist_stock WHERE city_id=?", home.city).Scan(&state.Revision))
	must(t, state.Save(ctx, tx, home.city, true))
	must(t, tx.Commit())
	var clock atomic.Int64
	clock.Store(start.Unix())
	d.game.Now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	const token = "test-g11-browser-local-only"
	router := controllers.InitController(d.game, token, home.player)
	t.Chdir("../..")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__g11_clock" && r.Method == http.MethodPost && r.Header.Get("Authorization") == "Bearer "+token {
			sec, err := strconv.ParseInt(r.URL.Query().Get("at"), 10, 64)
			if err != nil || sec < clock.Load() || sec > start.Add(28*time.Hour).Unix() {
				w.WriteHeader(400)
				return
			}
			clock.Store(sec)
			if err = d.game.Tick(r.Context()); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(204)
			return
		}
		router.ServeHTTP(w, r)
	}))
	defer srv.Close()
	deadline, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	out, err := exec.CommandContext(deadline, "node", "scripts/check-g11.js", srv.URL, fmt.Sprint(d.world), fmt.Sprint(home.city), token).CombinedOutput()
	if err != nil {
		t.Fatalf("Chrome: %v %s", err, out)
	}
	t.Log(string(out))
}
