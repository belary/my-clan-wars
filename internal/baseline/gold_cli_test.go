package baseline

import (
	"my-clan-wars/controllers"
	"my-clan-wars/models"
	"my-clan-wars/settings"
	"net/http/httptest"
	"reflect"

	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"my-clan-wars/services"
)

func TestGoldCLI(t *testing.T) {
	d := newDataset(t, 3, time.Now().UTC().Truncate(time.Second))
	bin := filepath.Join(t.TempDir(), "gold.exe")
	cfg := filepath.Join(t.TempDir(), "test.yaml")
	must(t, os.WriteFile(cfg, []byte("worker: false\n"), 0600))
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "../..").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	call := func(action string, revision int, wantOK bool) []string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), bin, "-config", cfg, "-action", "gold-"+action, "-world-id", fmt.Sprint(d.world), "-gold-revision", fmt.Sprint(revision), "-page-size", "1")
		cmd.Dir = "../.."
		cmd.Env = append(os.Environ(), "SLG_DSN="+d.dsn)
		out, err := cmd.CombinedOutput()
		if (err == nil) != wantOK {
			t.Fatal(action, err, string(out))
		}
		return strings.Split(strings.TrimSpace(string(out)), "\n")
	}
	lines := call("preview", -1, true)
	var p services.GoldPreview
	must(t, json.Unmarshal([]byte(lines[0]), &p))
	if p.Eligible != 3 || p.PendingCoins != 12 || p.Grant || p.Spend {
		t.Fatal(p)
	}
	ctx := t.Context()
	d.game.Now = func() time.Time { return time.Now().UTC().Truncate(time.Second) }
	first, err := d.build(ctx, 0)
	must(t, err)
	target := services.FinishTarget{World: d.world, Player: d.cities[0].player, City: d.cities[0].city, Order: first.ID}
	q, err := d.game.FinishQuote(ctx, target)
	must(t, err)
	if q.Reason != "finish_disabled" || q.Available || q.Balance != 0 {
		t.Fatal(q)
	}
	call("enable-spend", 0, false)
	call("enable-grants", -1, false)
	call("enable-grants", 0, true)
	call("audit", -1, false)
	call("enable-spend", 1, false)
	call("backfill", 0, false)
	if got := call("backfill", 1, true); len(got) != 5 {
		t.Fatal(got)
	}
	call("backfill", 1, true)
	q, err = d.game.FinishQuote(ctx, target)
	must(t, err)
	if q.Available || q.Balance != 4 || q.Reason != "finish_disabled" {
		t.Fatal(q)
	}
	// Audit problems and a stale policy revision must prevent opening spend.
	_, err = d.game.DB.Exec("UPDATE gold_wallet SET balance=3 WHERE world_id=? AND world_player_id=?", d.world, d.cities[0].member)
	must(t, err)
	call("enable-spend", 1, false)
	_, err = d.game.DB.Exec("UPDATE gold_wallet SET balance=4 WHERE world_id=? AND world_player_id=?", d.world, d.cities[0].member)
	must(t, err)
	call("enable-spend", 1, true)
	const token = "gold-rollout-isolated-token"
	clientFor := func(game *services.GameService) api {
		t.Helper()
		server := httptest.NewServer(controllers.InitController(game, token, target.Player))
		t.Cleanup(server.Close)
		return api{server.URL, token, server.Client()}
	}
	firstAPI := clientFor(d.game)
	cityPath := fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, target.City)
	payPath := func(order int64) string { return fmt.Sprintf("%s/orders/%d/finish-now", cityPath, order) }
	body := finishBody("rollout-first", 4)
	var receipt, replayed services.FinishResult
	firstAPI.check(t, payPath(first.ID), body, 200, &receipt)
	if receipt.Result != "paid" || receipt.Balance == nil || *receipt.Balance != 2 {
		t.Fatal(receipt)
	}
	call("disable-spend", 1, false)
	call("disable-spend", 2, true)
	// New connection pool and router simulate an API restart after closing spend.
	restartDB, err := settings.Open(d.dsn)
	must(t, err)
	defer restartDB.Close()
	restarted := &services.GameService{DB: restartDB, Now: d.game.Now, MaxCatchup: 64}
	secondAPI := clientFor(restarted)
	secondAPI.check(t, payPath(first.ID), body, 200, &replayed)
	if !reflect.DeepEqual(receipt, replayed) {
		t.Fatal(receipt, replayed)
	}
	original, err := d.build(ctx, 0)
	must(t, err)
	if original != first {
		t.Fatal("construction receipt changed")
	}
	var natural, again models.Order
	secondAPI.check(t, cityPath+"/buildings", `{"slot":1,"code":"wood","target_level":1,"request_id":"rollout-natural"}`, 200, &natural)
	denied := payment(secondAPI, payPath(natural.ID), finishBody("after-close", 2))
	if denied.code != 409 || denied.errorCode != "finish_disabled" {
		t.Fatal(denied)
	}
	scanner := &services.GameService{DB: d.game.DB, Now: func() time.Time { return natural.FinishAt }, MaxCatchup: 64}
	must(t, scanner.Tick(ctx))
	secondAPI.check(t, payPath(natural.ID), finishBody("after-close", 2), 200, &replayed)
	if replayed.Result != "completed_naturally" || replayed.Charged != 0 {
		t.Fatal(replayed)
	}
	call("enable-spend", 3, true)
	restarted.Now = scanner.Now
	secondAPI.check(t, cityPath+"/buildings", `{"slot":5,"code":"clay","target_level":1,"request_id":"rollout-reopened"}`, 200, &again)
	secondAPI.check(t, payPath(again.ID), finishBody("rollout-last", 2), 200, &replayed)
	if replayed.Result != "paid" || replayed.Balance == nil || *replayed.Balance != 0 {
		t.Fatal(replayed)
	}
	call("disable-spend", 4, true)
	call("disable-grants", 5, true)
	var result services.GoldAudit
	must(t, json.Unmarshal([]byte(call("audit", -1, true)[0]), &result))
	if result.Balance != 8 || result.Debits != 4 || result.Credits != 12 || result.PendingCoins != 0 || result.OrderMismatches != 0 || result.Wallets != 3 || result.Mismatches != 0 || result.Grant || result.Spend || result.Revision != 6 {
		t.Fatal(result)
	}
}
