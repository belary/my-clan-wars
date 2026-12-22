package baseline

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

func finishBody(id string, balance int64) string {
	return fmt.Sprintf(`{"request_id":%q,"quote_version":"mist-finish-v1","expected_price":"2","expected_balance":%q}`, id, fmt.Sprint(balance))
}

func goldCity(t *testing.T, a api, path string, rev int64, active bool) {
	t.Helper()
	var c models.City
	a.check(t, path, "", 200, &c)
	if c.ReadRevision != rev || (c.ActiveOrder != nil) != active {
		t.Fatal(c.ReadRevision, c.ActiveOrder, rev, active)
	}
}

type paymentReply struct {
	code      int
	result    services.FinishResult
	errorCode string
}

func payment(a api, path, body string) paymentReply {
	req, _ := http.NewRequest("POST", a.url+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	res, e := a.client.Do(req)
	if e != nil {
		return paymentReply{}
	}
	defer res.Body.Close()
	var out struct {
		Data      services.FinishResult
		ErrorCode string `json:"error_code"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	return paymentReply{res.StatusCode, out.Data, out.ErrorCode}
}
func (d *cacheTrial) goldCheck(t *testing.T, paid int64) {
	t.Helper()
	a, e := d.game.AuditGold(t.Context(), d.world)
	must(t, e)
	if a.Mismatches+a.OrderMismatches != 0 || a.Debits != paid*2 {
		t.Fatal(a)
	}
	var n int64
	must(t, d.game.DB.QueryRow(`SELECT COUNT(*) FROM game_order o JOIN world_event e ON e.world_id=o.world_id AND e.city_id=o.city_id AND e.subject_id=o.id
 JOIN city_building b ON b.id=o.building_id WHERE o.world_id=? AND o.gold_ledger_id IS NOT NULL
 AND o.status=1 AND e.status=1 AND b.level=o.target_level AND e.due_at=o.finish_at AND o.completed_at<o.finish_at`, d.world).Scan(&n))
	if n != paid {
		t.Fatal("payment effects", n, paid)
	}
}
func TestGoldNodes(t *testing.T) {
	if os.Getenv("SLG_CITY_TEST_SERVER") == "" {
		t.Skip("needs isolated Redis")
	}
	bin := filepath.Join(t.TempDir(), "gold.exe")
	if out, e := exec.CommandContext(t.Context(), "go", "build", "-tags", "d6fault", "-o", bin, "../..").CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	t.Run("concurrent-and-wallet", func(t *testing.T) {
		d := newTrial(t, 2)
		d.enableTestGold(t)
		d.game.Now = time.Now
		a, b := d.node(t, bin, "api", nil, nil), d.node(t, bin, "api", nil, nil)
		w1, w2 := d.node(t, bin, "worker", nil, nil), d.node(t, bin, "worker", nil, nil)
		for _, w := range []*cacheNode{w1, w2} {
			w.set(t, "scan", `{"disabled":true}`)
		}
		build := func(slot int, code, id string) models.Order {
			var o models.Order
			a.check(t, d.path(0)+"/buildings", fmt.Sprintf(`{"slot":%d,"code":%q,"target_level":1,"request_id":%q}`, slot, code, id), 200, &o)
			return o
		}
		for i := 0; i < 2; i++ {
			code, slot := "crop", 2
			if i == 1 {
				code, slot = "wood", 1
			}
			o := build(slot, code, fmt.Sprint("build-", i))
			d.cities[0].order = o
			path := fmt.Sprintf("%s/orders/%d/finish-now", d.path(0), o.ID)
			body := finishBody(fmt.Sprint("pay-", i), int64(4-i*2))
			goldCity(t, b.api, d.path(0), int64(2+i*2), true)
			start := make(chan struct{})
			done := make(chan paymentReply, 2)
			send := func(a api, msg string) { <-start; done <- payment(a, path, msg) }
			other := body
			if i == 1 {
				other = finishBody("competing", 2)
			}
			go send(a.api, body)
			go send(b.api, other)
			close(start)
			x, y := <-done, <-done
			if x.code != 200 || y.code != 200 {
				t.Fatal(x, y)
			}
			if i == 0 && !reflect.DeepEqual(x.result, y.result) {
				t.Fatal("replay changed", x, y)
			}
			if i == 1 && (x.result.Result == "paid") == (y.result.Result == "paid") {
				t.Fatal("both charged", x, y)
			}
			goldCity(t, b.api, d.path(0), int64(3+i*2), false)
			raw, e := json.Marshal(d.wake(t, 0))
			must(t, e)
			w1.set(t, "wake-probe", string(raw))
			w2.set(t, "wake-probe", string(raw))
			goldCity(t, a.api, d.path(0), int64(3+i*2), false)
			d.goldCheck(t, int64(i+1))
		}
		o := build(5, "clay", "zero")
		path := fmt.Sprintf("%s/orders/%d/finish-now", d.path(0), o.ID)
		if x := payment(b.api, path, finishBody("empty", 0)); x.code != 409 || x.errorCode != "insufficient_gold" {
			t.Fatal(x)
		}
		d.game.Now = func() time.Time { return o.FinishAt }
		must(t, d.game.HandleWake(t.Context(), services.Wake{World: d.world, City: d.cities[0].city, Event: eventFor(t, d.dataset, o.ID)}))
		d.goldCheck(t, 2)
	})
	t.Run("unknown-commit", func(t *testing.T) {
		d := newTrial(t, 2)
		d.enableTestGold(t)
		d.game.Now = time.Now
		o, e := d.build(t.Context(), 0)
		must(t, e)
		d.cities[0].order = o
		cfg, e := mysql.ParseDSN(d.dsn)
		must(t, e)
		proxy := relay(t, cfg.Addr)
		a, b := d.node(t, bin, "api", nil, proxy), d.node(t, bin, "api", nil, nil)
		path := fmt.Sprintf("%s/orders/%d/finish-now", d.path(0), o.ID)
		body := finishBody("lost", 4)
		proxy.loseCommit.Store(true)
		x := payment(a.api, path, body)
		if proxy.loseCommit.Load() || x.code != 503 || x.errorCode != "payment_uncertain" {
			t.Fatal("missing commit ambiguity", x)
		}
		var r services.FinishResult
		req, _ := http.NewRequest("GET", b.url+strings.TrimSuffix(path, "finish-now")+"finish-result", nil)
		req.Header.Set("Authorization", "Bearer "+d.token)
		req.Header.Set("X-Request-ID", "lost")
		res, e := b.client.Do(req)
		must(t, e)
		defer res.Body.Close()
		var envelope struct{ Data services.FinishResult }
		must(t, json.NewDecoder(res.Body).Decode(&envelope))
		r = envelope.Data
		if res.StatusCode != 200 || r.Result != "paid" {
			t.Fatal(res.StatusCode, r)
		}
		if y := payment(b.api, path, body); y.code != 200 || !reflect.DeepEqual(y.result, r) {
			t.Fatal(y, r)
		}
		d.verify(t, b.api, 0, 3)
		d.goldCheck(t, 1)
		proxy.disconnect()
	})
	t.Run("api-exit", func(t *testing.T) {
		for _, point := range []string{"city_invalidated", "gold_time_saved"} {
			t.Run(point, func(t *testing.T) {
				d := newTrial(t, 2)
				d.enableTestGold(t)
				d.game.Now = time.Now
				o, e := d.build(t.Context(), 0)
				must(t, e)
				d.cities[0].order = o
				a, b := d.node(t, bin, "api", nil, nil), d.node(t, bin, "api", nil, nil)
				path := fmt.Sprintf("%s/orders/%d/finish-now", d.path(0), o.ID)
				body := finishBody("exit", 4)
				a.arm(t, point)
				done := make(chan paymentReply, 1)
				go func() { done <- payment(a.api, path, body) }()
				a.entered(t)
				a.kill()
				<-done
				paid := int64(0)
				rev := int64(2)
				if point == "gold_time_saved" {
					paid = 1
					rev = 3
				}
				d.goldCheck(t, paid)
				d.verify(t, b.api, 0, rev)
				if y := payment(b.api, path, body); y.code != 200 || y.result.Result != "paid" {
					t.Fatal(y)
				}
				d.goldCheck(t, 1)
				d.verify(t, b.api, 0, 3)
			})
		}
	})
	t.Run("natural-race", func(t *testing.T) {
		d := newTrial(t, 2)
		d.enableTestGold(t)
		o, e := d.build(t.Context(), 0)
		must(t, e)
		d.cities[0].order = o
		a, b := d.node(t, bin, "api", nil, nil), d.node(t, bin, "api", nil, nil)
		w1, w2 := d.node(t, bin, "worker", nil, nil), d.node(t, bin, "worker", nil, nil)
		path := fmt.Sprintf("%s/orders/%d/finish-now", d.path(0), o.ID)
		raw, e := json.Marshal(d.wake(t, 0))
		must(t, e)
		done := make(chan paymentReply, 2)
		go func() { done <- payment(a.api, path, finishBody("race-a", 4)) }()
		go func() { done <- payment(b.api, path, finishBody("race-b", 4)) }()
		w1.set(t, "wake-probe", string(raw))
		w2.set(t, "wake-probe", string(raw))
		for range 2 {
			x := <-done
			if x.code != 200 || x.result.Result != "completed_naturally" || x.result.Charged != 0 {
				t.Fatal(x)
			}
		}
		d.goldCheck(t, 0)
		d.verify(t, b.api, 0, 3)
	})
}
func eventFor(t *testing.T, d *dataset, order int64) int64 {
	t.Helper()
	var id int64
	must(t, d.game.DB.QueryRow("SELECT id FROM world_event WHERE world_id=? AND subject_id=?", d.world, order).Scan(&id))
	return id
}
