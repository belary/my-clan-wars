package baseline

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/services"
)

type trainingReply struct {
	Code      int
	ErrorCode string `json:"error_code"`
	Data      services.TrainingReceipt
}

func trainingHTTP(t *testing.T, a api, method, path, body string) trainingReply {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, a.url+path, strings.NewReader(body))
	must(t, err)
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	rr, err := a.client.Do(req)
	must(t, err)
	defer rr.Body.Close()
	var out trainingReply
	must(t, json.NewDecoder(rr.Body).Decode(&out))
	if out.Code != rr.StatusCode {
		t.Fatalf("inconsistent HTTP status: %d %+v", rr.StatusCode, out)
	}
	return out
}

func TestTrainingNodes(t *testing.T) {
	d := newDataset(t, 2, time.Now().UTC().Truncate(time.Second).Add(-3*time.Hour))
	ctx := t.Context()
	_, err := d.game.DB.ExecContext(ctx, "UPDATE game_world SET training_enabled=1 WHERE id=?", d.world)
	must(t, err)
	opening := d.game.Now
	for _, actor := range d.cities {
		d.game.Now = opening
		for i, c := range []services.SiteCommand{
			{Slot: 29, Code: "main", TargetLevel: 2}, {Slot: 29, Code: "main", TargetLevel: 3},
			{Slot: 30, Code: "rally", TargetLevel: 1}, {Slot: 19, Code: "barracks", TargetLevel: 1},
		} {
			o, err := d.game.Build(ctx, d.world, actor.player, actor.city, c, fmt.Sprintf("training-node-build-%d", i))
			must(t, err)
			d.game.Now = func() time.Time { return o.FinishAt }
			must(t, d.game.Tick(ctx))
		}
	}
	d.game.Now = time.Now
	actor := d.cities[0]
	quote, err := d.game.TrainingPreview(ctx, services.TrainingTarget{World: d.world, City: actor.city, Player: actor.player}, "obs_shield", 3)
	must(t, err)
	if quote.Max < 3 {
		t.Fatal(quote)
	}

	bin := filepath.Join(t.TempDir(), "training-api.exe")
	if result, err := exec.CommandContext(ctx, "go", "build", "-o", bin, "../..").CombinedOutput(); err != nil {
		t.Fatalf("build API: %v: %s", err, result)
	}
	cfg, err := mysql.ParseDSN(d.dsn)
	must(t, err)
	proxy := relay(t, cfg.Addr)
	cfg.Addr = proxy.Addr().String()
	a, b := startAPI(t, bin, cfg.FormatDSN(), actor.player), startAPI(t, bin, d.dsn, actor.player)
	path := fmt.Sprintf("/api/v1/worlds/%d/cities/%d/training", d.world, actor.city)
	body := fmt.Sprintf(`{"request_id":"lost-training","troop_code":"obs_shield","quantity":3,"quote_version":%q}`, quote.Version)
	proxy.loseCommit.Store(true)
	if lost := trainingHTTP(t, a, http.MethodPost, path, body); lost.Code != 503 || lost.ErrorCode != "training_uncertain" || proxy.loseCommit.Load() {
		t.Fatal("COMMIT reply loss was not exercised", lost)
	}
	original := trainingHTTP(t, b, http.MethodGet, path+"/result?request_id=lost-training", "")
	if original.Code != 200 || original.Data.Order.ID <= 0 || original.Data.Order.Quantity != 3 {
		t.Fatal(original)
	}

	// Both nodes can replay the same key under concurrent requests. Assert
	// that both HTTP responses match the first committed receipt.
	type answer struct {
		code    int
		receipt services.TrainingReceipt
		err     error
	}
	results := make(chan answer, 2)
	for _, node := range []api{a, b} {
		go func() {
			req, e := http.NewRequestWithContext(ctx, http.MethodPost, node.url+path, strings.NewReader(body))
			if e != nil {
				results <- answer{err: e}
				return
			}
			req.Header.Set("Authorization", "Bearer "+node.token)
			req.Header.Set("Content-Type", "application/json")
			resp, e := node.client.Do(req)
			if e != nil {
				results <- answer{err: e}
				return
			}
			defer resp.Body.Close()
			var out trainingReply
			e = json.NewDecoder(resp.Body).Decode(&out)
			results <- answer{resp.StatusCode, out.Data, e}
		}()
	}
	for range 2 {
		r := <-results
		if r.err != nil || r.code != 200 || r.receipt != original.Data {
			t.Fatal(r, original)
		}
	}

	var commands, orders, debits, events int
	err = d.game.DB.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM command_request WHERE world_id=? AND command_type=3),
 (SELECT COUNT(*) FROM game_order WHERE city_id=? AND queue_type=2),
 (SELECT COUNT(*) FROM resource_ledger l JOIN command_request c ON c.id=l.source_id
  WHERE l.source_type=1 AND c.command_type=3 AND l.city_id=? AND l.line_no=2 AND l.reason=2),
 (SELECT COUNT(*) FROM world_event WHERE city_id=? AND event_type=2)`, d.world, actor.city, actor.city, actor.city).
		Scan(&commands, &orders, &debits, &events)
	must(t, err)
	if commands != 1 || orders != 1 || debits != 4 || events != 1 {
		t.Fatal(commands, orders, debits, events)
	}

	second := d.cities[1]
	secondTarget := services.TrainingTarget{World: d.world, City: second.city, Player: second.player}
	quote, err = d.game.TrainingPreview(ctx, secondTarget, "obs_shield", 1)
	must(t, err)
	path = fmt.Sprintf("/api/v1/worlds/%d/cities/%d/training", d.world, second.city)
	body = fmt.Sprintf(`{"request_id":"race-training","troop_code":"obs_shield","quantity":1,"quote_version":%q}`, quote.Version)
	c, e := startAPI(t, bin, d.dsn, second.player), startAPI(t, bin, d.dsn, second.player)
	ready := make(chan struct{})
	for _, node := range []api{c, e} {
		go func() {
			<-ready
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, node.url+path, strings.NewReader(body))
			if err != nil {
				results <- answer{err: err}
				return
			}
			req.Header.Set("Authorization", "Bearer "+node.token)
			req.Header.Set("Content-Type", "application/json")
			resp, err := node.client.Do(req)
			if err != nil {
				results <- answer{err: err}
				return
			}
			defer resp.Body.Close()
			var out trainingReply
			err = json.NewDecoder(resp.Body).Decode(&out)
			results <- answer{resp.StatusCode, out.Data, err}
		}()
	}
	close(ready)
	first, again := <-results, <-results
	if first.err != nil || again.err != nil || first.code != 200 || again.code != 200 ||
		first.receipt.Order.ID <= 0 || first.receipt != again.receipt {
		t.Fatal("fresh key race", first, again)
	}
	err = d.game.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM game_order WHERE city_id=? AND queue_type=2", second.city).Scan(&orders)
	must(t, err)
	if orders != 1 {
		t.Fatal("fresh key written twice", orders)
	}
}
