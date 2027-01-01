package baseline

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

type marchHTTPReply struct {
	Code      int
	ErrorCode string `json:"error_code"`
	Retryable bool
	Elapsed   time.Duration
	Data      services.MarchReceipt
	Err       error
}

func postMarch(a api, path, body string) marchHTTPReply {
	var out marchHTTPReply
	req, err := http.NewRequest(http.MethodPost, a.url+path, strings.NewReader(body))
	if err != nil {
		out.Err = err
		return out
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		out.Err = err
		return out
	}
	defer res.Body.Close()
	out.Code = res.StatusCode
	out.Err = json.NewDecoder(res.Body).Decode(&out)
	if out.Err == nil && res.StatusCode != out.Code {
		out.Err = fmt.Errorf("HTTP %d body %d", res.StatusCode, out.Code)
	}
	return out
}

func TestMarchTwoAPIs(t *testing.T) {
	d := trainingDatasetAt(t, 4, time.Now().UTC().Truncate(time.Second).Add(-25*time.Hour))
	bin := buildTrainingBinary(t)
	ctx, db := t.Context(), d.game.DB
	tokens := make([]string, len(d.cities))
	var rows strings.Builder
	var longest time.Time
	for i, actor := range d.cities {
		token, row := testCredential(actor.player, time.Now().Add(time.Hour))
		tokens[i] = token
		rows.WriteString(row)
		target := services.TrainingTarget{World: d.world, Player: actor.player, City: actor.city}
		q, err := d.game.TrainingPreview(ctx, target, "obs_shield", 2)
		must(t, err)
		receipt, err := d.game.Train(ctx, target, services.TrainingCommand{
			Request: "march-node-train", Code: "obs_shield", Quantity: 2, Version: q.Version,
		})
		must(t, err)
		if receipt.Order.Finish.After(longest) {
			longest = receipt.Order.Finish
		}
	}
	d.game.Now = func() time.Time { return longest }
	must(t, d.game.Tick(ctx))
	eventually(t, 5*time.Second, func() bool { return !time.Now().Before(longest) })
	d.game.Now = time.Now
	identity := filepath.Join(t.TempDir(), "march-identities")
	must(t, os.WriteFile(identity, []byte(rows.String()), 0600))
	cfg, err := mysql.ParseDSN(d.dsn)
	must(t, err)
	wire := relay(t, cfg.Addr)
	cfg.Addr = wire.Addr().String()
	a := startTestAPI(t, bin, d.dsn, 0, identity)
	b := startTestAPI(t, bin, cfg.FormatDSN(), 0, identity)
	execSQL := func(q string, args ...any) {
		t.Helper()
		_, err := db.Exec(q, args...)
		must(t, err)
	}
	execSQL("UPDATE game_world SET march_enabled=1 WHERE id=?", d.world)
	path := func(i int) string {
		return fmt.Sprintf("/api/v1/worlds/%d/cities/%d/marches", d.world, d.cities[i].city)
	}
	preview := func(i, j int) services.MarchPreview {
		t.Helper()
		var x, y int
		must(t, db.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", d.cities[j].city).Scan(&x, &y))
		var q services.MarchPreview
		qpath := fmt.Sprintf("%s/preview?x=%d&y=%d&troop_code=obs_shield&quantity=1", path(i), x, y)
		a.as(tokens[i]).check(t, qpath, "", 200, &q)
		b.as(tokens[j]).check(t, qpath, "", 403, nil)
		return q
	}
	body := func(q services.MarchPreview, id string) string {
		return fmt.Sprintf(`{"x":%d,"y":%d,"target_city_id":"%d","troop_code":"obs_shield","quantity":"%d","request_id":%q,"quote_version":%q}`,
			q.X, q.Y, q.Target, q.Quantity, id, q.Version)
	}
	qa, qb, qc := preview(0, 1), preview(1, 0), preview(2, 1)
	same := body(qa, "same")
	cases := []struct {
		node api
		city int
		body string
	}{
		{a, 0, same}, {b, 0, same}, {a, 1, body(qb, "one")}, {b, 1, body(qb, "two")}, {a, 2, body(qc, "also-attacks-b")},
	}
	gate := make(chan struct{})
	results := make([]chan marchHTTPReply, len(cases))
	for i, tc := range cases {
		results[i] = make(chan marchHTTPReply, 1)
		go func(out chan marchHTTPReply) {
			<-gate
			start := time.Now()
			reply := postMarch(tc.node.as(tokens[tc.city]), path(tc.city), tc.body)
			reply.Elapsed = time.Since(start)
			out <- reply
		}(results[i])
	}
	close(gate)
	replies := make([]marchHTTPReply, len(cases))
	for i, result := range results {
		replies[i] = <-result
		t.Logf("departure case=%d source=%d http=%d elapsed=%s", i, cases[i].city, replies[i].Code, replies[i].Elapsed)
		if replies[i].Err != nil {
			t.Fatal(replies[i])
		}
	}
	first := replies[0].Data
	if replies[0].Code != 200 || replies[1].Code != 200 || !reflect.DeepEqual(first, replies[1].Data) ||
		!(replies[2].Code == 200 && replies[3].Code == 409 || replies[2].Code == 409 && replies[3].Code == 200) ||
		replies[4].Code != 200 {
		t.Fatal(replies)
	}
	b.as(tokens[0]).check(t, path(0), strings.Replace(same, `"quantity":"1"`, `"quantity":"2"`, 1), 409, nil)
	b.as(tokens[0]).check(t, path(0)+"/result?request_id=march-node-train", "", 409, nil)
	base := strings.TrimSuffix(path(0), "/marches")
	b.as(tokens[0]).check(t, base+"/buildings", `{"slot":2,"code":"crop","target_level":1,"request_id":"same"}`, 409, nil)
	b.as(tokens[1]).check(t, path(0)+"/result?request_id=same", "", 403, nil)
	var city models.City
	b.as(tokens[0]).check(t, base, "", 200, &city)
	if city.ActiveMarch == nil || city.ActiveMarch.ID != first.MarchID || len(city.Garrison) != 1 || city.Garrison[0].Quantity != 1 {
		t.Fatal(city)
	}
	for _, actor := range d.cities[:3] {
		checkTrainingDetails(t, d, actor.city)
	}
	var count int
	must(t, db.QueryRow("SELECT COUNT(*) FROM army_march WHERE target_city_id=? AND world_id=?", d.cities[1].city, d.world).Scan(&count))
	if count != 2 {
		t.Fatal("different sources did not both reach the shared destination queue", count)
	}
	qd := preview(3, 0)
	lost := body(qd, "lost-commit")
	wire.loseCommit.Store(true)
	lostReply := postMarch(b.as(tokens[3]), path(3), lost)
	if lostReply.Err != nil || lostReply.Code != 503 || wire.loseCommit.Load() {
		t.Fatal("commit reply was not intercepted", lostReply)
	}
	var original services.MarchReceipt
	a.as(tokens[3]).check(t, path(3)+"/result?request_id=lost-commit", "", 200, &original)
	var replay services.MarchReceipt
	a.as(tokens[3]).check(t, path(3), lost, 200, &replay)
	if !reflect.DeepEqual(original, replay) || replay.MarchID == 0 {
		t.Fatal(original, replay)
	}
	execSQL("UPDATE game_world SET march_enabled=0 WHERE id=?", d.world)
	// A fixture, not a settlement. Verify the original receipt is independent
	// of current march status and that returning a receipt performs no write.
	execSQL("UPDATE army_march SET status=2,completed_at=arrival_at WHERE id=?", original.MarchID)
	execSQL("UPDATE march_troop SET quantity=0 WHERE march_id=?", original.MarchID)
	a.as(tokens[3]).check(t, path(3), lost, 200, &replay)
	if !reflect.DeepEqual(original, replay) {
		t.Fatal(original, replay)
	}
	must(t, db.QueryRow("SELECT COUNT(*) FROM army_march WHERE world_id=?", d.world).Scan(&count))
	if count != 4 {
		t.Fatal("unexpected unique marches", count)
	}
	t.Log("same ID across nodes, mutually targeted cities, competing IDs, shared target, and lost commit acknowledgement recovered")
}
