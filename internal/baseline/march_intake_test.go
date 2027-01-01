package baseline

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

// Only the disposable fixture can change the intake bit. Exercise the same
// deployment routes and worker processes on both sides of each restart.
func TestMarchIntakeRestart(t *testing.T) {
	if os.Getenv("SLG_TEST_DSN") == "" {
		t.Skip("requires disposable MySQL")
	}
	bin := buildTrainingBinary(t)
	t.Run("database", func(t *testing.T) { marchIntakeRestart(t, bin, config.Config{}) })
	t.Run("guarded-pulsar", func(t *testing.T) {
		if os.Getenv("SLG_CITY_TEST_SERVER") == "" {
			t.Skip("requires disposable Redis")
		}
		marchIntakeRestart(t, bin, testdb.Pulsar(t))
	})
}

func marchIntakeRestart(t *testing.T, bin string, broker config.Config) {
	d := trainingDatasetAt(t, 3, time.Now().UTC().Truncate(time.Second).Add(-25*time.Hour))
	db, ctx := d.game.DB, t.Context()
	src, dst := d.cities[0], d.cities[1]
	other, err := d.game.CreateMistWorld(ctx, "intake-control", 43, os.DirFS("../../docs/design"))
	must(t, err)
	checkGate := func(want int) {
		t.Helper()
		var target, control int
		must(t, db.QueryRow("SELECT a.march_enabled,b.march_enabled FROM game_world a JOIN game_world b ON b.id=? WHERE a.id=?", other, d.world).Scan(&target, &control))
		if target != want || control != 0 {
			t.Fatal("intake", target, control)
		}
	}
	checkGate(0)
	gate := func(next int) {
		t.Helper()
		res, e := db.Exec("UPDATE game_world SET march_enabled=? WHERE id=? AND march_enabled=?", next, d.world, 1-next)
		must(t, e)
		changed, e := res.RowsAffected()
		must(t, e)
		if changed != 1 {
			t.Fatal("unexpected gate transition", changed)
		}
		checkGate(next)
	}
	// Seed 42 gives a little over five tiles. Keep a restart window without
	// moving the host clock or shortening any already accepted march.
	_, err = db.Exec("UPDATE cfg_troop SET speed_tiles_per_hour=1800 WHERE ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?)", d.world)
	must(t, err)
	at := time.Now().UTC().Truncate(time.Second).Add(-30 * time.Second)
	d.game.Now = func() time.Time { return at }
	target := services.TrainingTarget{World: d.world, Player: src.player, City: src.city}
	quote, err := d.game.TrainingPreview(ctx, target, "obs_shield", 2)
	must(t, err)
	batch, err := d.game.Train(ctx, target, services.TrainingCommand{Request: "intake-train", Code: "obs_shield", Quantity: 2, Version: quote.Version})
	must(t, err)
	d.game.Now = func() time.Time { return batch.Order.Finish }
	must(t, d.game.Tick(ctx))
	d.game.Now = time.Now
	var x, y int
	must(t, db.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", dst.city).Scan(&x, &y))
	city := fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, src.city)
	path := city + "/marches"
	preview := fmt.Sprintf("%s/preview?x=%d&y=%d&troop_code=obs_shield&quantity=1", path, x, y)
	body := func(key, version string, n int) string {
		return fmt.Sprintf(`{"x":%d,"y":%d,"target_city_id":"%d","troop_code":"obs_shield","quantity":"%d","request_id":%q,"quote_version":%q}`, x, y, dst.city, n, key, version)
	}
	var trial *cacheTrial
	if broker.PulsarURL != "" {
		trial = bindTrial(t, d)
	}
	start := func(role string) *cacheNode {
		if trial != nil {
			return trial.nodeWithBroker(t, bin, role, nil, nil, broker)
		}
		return trainingNode(t, d, bin, role)
	}
	var a, b, w *cacheNode
	boot := func() {
		a, b, w = start("api"), start("api"), start("worker")
		if trial == nil {
			w.set(t, "scan", `{"disabled":false}`)
		}
		t.Logf("world=%d control=%d API=%d/%d worker=%d", d.world, other, a.cmd.Process.Pid, b.cmd.Process.Pid, w.cmd.Process.Pid)
	}
	stop := func() { w.kill(); a.kill(); b.kill() }
	boot()
	var initial models.City
	if trial != nil {
		trial.warmSource(t, a, &initial)
		b.as(trial.other).check(t, city, "", 403, nil)
	} else {
		a.check(t, city, "", 200, &initial)
	}
	a.check(t, preview, "", 409, nil)
	a.expect(t, path, body("first", "closed", 1), 409, "march_disabled")
	a.check(t, path+"/result?request_id=first", "", 404, nil)
	gate(1)
	var first services.MarchReceipt
	var original string
	replay := func() {
		t.Helper()
		var saved services.MarchReceipt
		a.check(t, path+"/result?request_id=first", "", 200, &saved)
		if !reflect.DeepEqual(saved, first) {
			t.Fatal("changed receipt", saved)
		}
		saved = services.MarchReceipt{}
		b.check(t, path, original, 200, &saved)
		if !reflect.DeepEqual(saved, first) {
			t.Fatal("changed replay", saved)
		}
		a.expect(t, path, body("first", first.Preview.Version, 2), 409, "request_id_conflict")
	}
	waitStage := func(r services.MarchReceipt, stage int) {
		t.Helper()
		if stage > 0 {
			due := r.Preview.Arrival
			if stage == 2 {
				due = r.Preview.ExpectedReturn
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Until(due)):
			}
		}
		eventually(t, 12*time.Second, func() bool {
			var status int
			must(t, db.QueryRow("SELECT status FROM army_march WHERE id=?", r.MarchID).Scan(&status))
			return status == stage
		})
		checkMarchStageAt(t, d, r.MarchID, stage, r.Preview.Target)
		checkGate(0)
		for _, node := range []*cacheNode{a, b} {
			var c models.City
			node.check(t, city, "", 200, &c)
			if c.TroopUpkeep != 2*models.Unit || c.Economy.Rate.Crop != initial.Economy.Rate.Crop || len(c.Garrison) != 1 || c.Garrison[0].Quantity != int64(1+stage/2) || (c.ActiveMarch == nil) != (stage == 2) {
				t.Fatal("garrison/upkeep", stage, c)
			}
			if stage != 2 && (c.ActiveMarch.ID != r.MarchID || c.ActiveMarch.Status != stage) {
				t.Fatal(c.ActiveMarch)
			}
		}
		replay()
	}
	depart := func(key string) services.MarchReceipt {
		t.Helper()
		var q services.MarchPreview
		a.check(t, preview, "", 200, &q)
		var r services.MarchReceipt
		b.check(t, path, body(key, q.Version, 1), 200, &r)
		if r.Preview.Target != dst.city || r.Preview.Quantity != 1 || r.Preview.Seconds < 5 {
			t.Fatal(r)
		}
		gate(0)
		return r
	}
	first = depart("first")
	original = body("first", first.Preview.Version, 1)
	stop()
	boot()
	waitStage(first, 0)
	a.check(t, preview, "", 409, nil)
	b.check(t, path+"/result?request_id=second", "", 404, nil)
	m16ClosedBurst(t, d, a, b, path, original, body("second", first.Preview.Version, 1), first)
	waitStage(first, 1)
	// Both the publisher and the APIs disappear during the return. Let the
	// durable event become overdue before introducing any replacement.
	stop()
	if !time.Now().Before(first.Preview.ExpectedReturn) {
		t.Fatal("missed return restart window")
	}
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-time.After(time.Until(first.Preview.ExpectedReturn) + 1200*time.Millisecond):
	}
	checkMarchStage(t, d, first.MarchID, 1)
	boot()
	waitStage(first, 2)
	a.expect(t, path, body("second", first.Preview.Version, 1), 409, "march_disabled")
	gate(1)
	replay()
	// Reopening does not clear the first city's cooldown. Use a second eligible target.
	a.expect(t, path, body("second", first.Preview.Version, 1), 409, "march_attack_cooldown")
	dst = d.cities[2]
	must(t, db.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", dst.city).Scan(&x, &y))
	preview = fmt.Sprintf("%s/preview?x=%d&y=%d&troop_code=obs_shield&quantity=1", path, x, y)
	second := depart("second")
	if second.MarchID == first.MarchID {
		t.Fatal("reused march")
	}
	waitStage(second, 0)
	waitStage(second, 1)
	waitStage(second, 2)
	a.expect(t, path, body("third", second.Preview.Version, 1), 409, "march_disabled")
	before := m16Reconcile(t, d, first, second)
	var notify func(services.Wake)
	if trial != nil {
		notify = d.notify(t, broker)
	}
	counts := marchCounts(t, w)
	for _, r := range []services.MarchReceipt{first, second} {
		for _, kind := range []int{4, 3} {
			var wake services.Wake
			must(t, db.QueryRow("SELECT world_id,city_id,id FROM world_event WHERE event_type=? AND subject_id=?", kind, r.MarchID).Scan(&wake.World, &wake.City, &wake.Event))
			if notify != nil {
				notify(wake)
			} else {
				raw, e := json.Marshal(wake)
				must(t, e)
				w.set(t, "wake-probe", string(raw))
			}
		}
	}
	if notify != nil {
		eventually(t, 15*time.Second, func() bool {
			now := marchCounts(t, w)
			return now["ack"] >= counts["ack"]+4 && now["wake_duplicate"] >= counts["wake_duplicate"]+4
		})
		t.Logf("late messages: ACK delta=%d duplicate delta=%d", marchCounts(t, w)["ack"]-counts["ack"], marchCounts(t, w)["wake_duplicate"]-counts["wake_duplicate"])
	}
	replay()
	if after := m16Reconcile(t, d, first, second); after != before {
		t.Fatal("late delivery changed settled stock or ledger", before, after)
	}
	checkGate(0)
	stop()
}

// Hold both city rows throughout. Closed requests must finish without
// queuing behind a battle, even when the original receipt is replayed.
func m16ClosedBurst(t *testing.T, d *dataset, a, b *cacheNode, path, old, newBody string, first services.MarchReceipt) {
	t.Helper()
	tx, err := d.game.DB.BeginTx(t.Context(), nil)
	must(t, err)
	defer tx.Rollback()
	for _, c := range d.cities {
		var id int64
		must(t, tx.QueryRow("SELECT id FROM city WHERE id=? FOR UPDATE", c.city).Scan(&id))
	}
	const n = 16
	var replies [n]marchHTTPReply
	send := func(i int) marchHTTPReply {
		node := []*cacheNode{a, b}[i%2]
		body := old
		if i%4 < 2 {
			body = newBody
		}
		return postMarch(node.api, path, body)
	}
	var group sync.WaitGroup
	gate := make(chan struct{})
	for i := range n {
		group.Go(func() { <-gate; replies[i] = send(i) })
	}
	start := time.Now()
	close(gate)
	group.Wait()
	// Each API admits six requests. Retry only explicit admission refusals
	// once after the burst drains, with the same body and both locks held.
	busy := 0
	for i, r := range replies {
		must(t, r.Err)
		if r.Code == 503 && r.ErrorCode == "database_busy" && r.Retryable {
			busy++
			r = send(i)
			must(t, r.Err)
		}
		if i%4 < 2 {
			if r.Code != 409 || r.ErrorCode != "march_disabled" || r.Retryable {
				t.Fatal("closed", r)
			}
		} else if r.Code != 200 || !reflect.DeepEqual(r.Data, first) {
			t.Fatal("replay", r)
		}
	}
	t.Logf("both city locks held: rejected=8 replayed=8 admission retries=%d elapsed=%s", busy, time.Since(start))
}

func m16Reconcile(t *testing.T, d *dataset, first, second services.MarchReceipt) [3]string {
	t.Helper()
	db := d.game.DB
	var commands, marches, reports, events, pending int
	must(t, db.QueryRow(`SELECT
 (SELECT COUNT(*) FROM command_request WHERE world_id=? AND command_type=4),
 (SELECT COUNT(*) FROM army_march WHERE world_id=?),
 (SELECT COUNT(*) FROM battle_report WHERE world_id=?),
 (SELECT COUNT(*) FROM world_event WHERE world_id=? AND event_type IN (3,4)),
 (SELECT COUNT(*) FROM world_event WHERE world_id=? AND status<>1)`, d.world, d.world, d.world, d.world, d.world).Scan(&commands, &marches, &reports, &events, &pending))
	if commands != 2 || marches != 2 || reports != 2 || events != 4 || pending != 0 {
		t.Fatal(commands, marches, reports, events, pending)
	}
	for _, r := range []services.MarchReceipt{first, second} {
		checkMarchStageAt(t, d, r.MarchID, 2, r.Preview.Target)
		var arrival, home int64
		var at, back time.Time
		var raw, loot []byte
		must(t, db.QueryRow(`SELECT a.id,h.id,a.processed_at,h.processed_at,m.return_result,b.loot
 FROM army_march m JOIN battle_report b ON b.march_id=m.id AND b.battle_at=m.arrival_at
 JOIN world_event a ON a.subject_id=m.id AND a.event_type=3 AND a.due_at=m.arrival_at
 JOIN world_event h ON h.subject_id=m.id AND h.event_type=4 AND h.due_at=m.return_at
 WHERE m.id=? AND m.arrival_at=? AND m.completed_at=m.return_at AND m.return_at=?`, r.MarchID, r.Preview.Arrival, r.Preview.ExpectedReturn).Scan(&arrival, &home, &at, &back, &raw, &loot))
		var result struct {
			Received models.Goods
			At       time.Time `json:"returned_at"`
		}
		var taken models.Goods
		must(t, json.Unmarshal(raw, &result))
		must(t, json.Unmarshal(loot, &taken))
		if !result.At.Equal(r.Preview.ExpectedReturn) || at.Before(r.Preview.Arrival) || back.Before(result.At) || r.MarchID == first.MarchID && back.Sub(result.At) < time.Second {
			t.Fatal("timing", at, back, result)
		}
		for j, resource := range []int{1, 6, 3, 4} {
			for _, entry := range []struct {
				event, city int64
				reason      int
				delta       int64
			}{
				{arrival, r.Preview.Target, 3, -taken.Array()[j]},
				{home, d.cities[0].city, 4, result.Received.Array()[j]},
			} {
				var sum int64
				var count int
				must(t, db.QueryRow("SELECT COUNT(*),COALESCE(SUM(delta),0) FROM resource_ledger WHERE source_type=2 AND source_id=? AND city_id=? AND reason=? AND resource_type=?", entry.event, entry.city, entry.reason, resource).Scan(&count, &sum))
				if count > 1 || sum != entry.delta {
					t.Fatal("ledger", entry, count, sum)
				}
			}
		}
		t.Logf("march=%d arrival=%s processed=%s return=%s processed=%s", r.MarchID, r.Preview.Arrival, at, r.Preview.ExpectedReturn, back)
	}

	// Compare stored values rather than a projection that advances with time.
	var snapshot [3]string
	for i, c := range d.cities {
		must(t, db.QueryRow(`SELECT JSON_ARRAY(read_rev,settled_at,wood,clay,iron,crop,
 wood_carry,clay_carry,iron_carry,crop_carry,crop_rate,
 (SELECT COUNT(*) FROM resource_ledger l WHERE l.city_id=s.city_id))
 FROM city_mist_stock s WHERE city_id=?`, c.city).Scan(&snapshot[i]))
	}
	return snapshot
}
