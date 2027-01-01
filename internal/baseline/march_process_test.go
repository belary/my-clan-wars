package baseline

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/models"
	"my-clan-wars/services"
)

// Accelerate only a disposable ruleset. The original battle fixture covers
// normal 3000-second travel; here actual OS processes exercise recovery.
func processMarchDataset(t *testing.T) (*dataset, services.MarchReceipt, services.Wake) {
	return processMarchDatasetWith(t, nil)
}

func processMarchDatasetWith(t *testing.T, before func(*dataset)) (*dataset, services.MarchReceipt, services.Wake) {
	t.Helper()
	return processMarchDatasetWithMode(t, before, "")
}

func processMarchDatasetWithMode(t *testing.T, before func(*dataset), mode string) (*dataset, services.MarchReceipt, services.Wake) {
	t.Helper()
	d := trainingDatasetAt(t, 2, time.Now().UTC().Truncate(time.Second).Add(-25*time.Hour))
	db, ctx := d.game.DB, t.Context()
	src, dst := d.cities[0], d.cities[1]
	_, err := db.Exec("UPDATE cfg_troop SET speed_tiles_per_hour=1000000 WHERE ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?)", d.world)
	must(t, err)
	_, err = db.Exec("UPDATE game_world SET march_enabled=1 WHERE id=?", d.world)
	must(t, err)
	start := time.Now().UTC().Truncate(time.Second).Add(-30 * time.Second)
	d.game.Now = func() time.Time { return start }
	q, err := d.game.TrainingPreview(ctx, services.TrainingTarget{World: d.world, Player: src.player, City: src.city}, "obs_shield", 2)
	must(t, err)
	trained, err := d.game.Train(ctx, services.TrainingTarget{World: d.world, Player: src.player, City: src.city}, services.TrainingCommand{Request: "crash-train", Code: "obs_shield", Quantity: 2, Version: q.Version})
	must(t, err)
	d.game.Now = func() time.Time { return trained.Order.Finish }
	must(t, d.game.Tick(ctx))
	var x, y int
	must(t, db.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", dst.city).Scan(&x, &y))
	sel := services.MarchSelection{X: x, Y: y, Code: "obs_shield", Quantity: 1, Mode: mode}
	target := services.MarchTarget{World: d.world, Player: src.player, City: src.city}
	if before != nil {
		before(d)
	}
	preview, err := d.game.MarchPreview(ctx, target, sel)
	must(t, err)
	r, err := d.game.March(ctx, target, services.MarchCommand{MarchSelection: sel, Request: "crash-march", Target: dst.city, Version: preview.Version})
	must(t, err)
	d.game.Now = time.Now
	var event int64
	must(t, db.QueryRow("SELECT id FROM world_event WHERE event_type=3 AND subject_id=?", r.MarchID).Scan(&event))
	return d, r, services.Wake{World: d.world, City: dst.city, Event: event}
}

func TestMarchProcessRecovery(t *testing.T) {
	bin := buildTrainingBinary(t)
	for _, point := range []string{"event_precommit", "event_committed"} {
		t.Run(point, func(t *testing.T) {
			d, r, wake := processMarchDataset(t)
			db := d.game.DB
			src, dst := d.cities[0], d.cities[1]
			a, b := trainingNode(t, d, bin, "api"), trainingNode(t, d, bin, "api")
			cityPath := fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, src.city)
			var before models.City
			a.check(t, cityPath, "", 200, &before)
			worker := trainingNode(t, d, bin, "worker")
			worker.arm(t, point)
			raw, err := json.Marshal(wake)
			must(t, err)
			done := make(chan struct{})
			go func() { worker.fault("wake-probe", string(raw)); close(done) }()
			worker.entered(t)
			worker.kill()
			select {
			case <-done:
			case <-time.After(7 * time.Second):
				t.Fatal("killed worker did not exit")
			}
			var count int
			must(t, db.QueryRow("SELECT COUNT(*) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&count))
			wanted := 0
			if point == "event_committed" {
				wanted = 1
			}
			if count != wanted {
				t.Fatal(count, wanted)
			}
			w1, w2 := trainingNode(t, d, bin, "worker"), trainingNode(t, d, bin, "worker")
			// Start both workers on the same durable event; API requests may also
			// catch up the paired head and then the return before accepting construction.
			gate := make(chan struct{})
			errs := make(chan error, 2)
			for _, w := range []*cacheNode{w1, w2} {
				go func() { <-gate; _, e := w.fault("wake-probe", string(raw)); errs <- e }()
			}
			responses := make(chan reply, 2)
			for _, node := range []*cacheNode{a, b} {
				go func() {
					<-gate
					p, _ := node.post(cityPath+"/buildings", `{"slot":2,"code":"crop","target_level":1,"request_id":"during-recovery"}`)
					responses <- p
				}()
			}
			close(gate)
			for range 2 {
				must(t, <-errs)
			}
			x, y := <-responses, <-responses
			if x.Code != 200 || y.Code != 200 || x.Data != y.Data {
				t.Fatal(x, y)
			}
			var returning int64
			must(t, db.QueryRow("SELECT id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID).Scan(&returning))
			ret, err := json.Marshal(services.Wake{World: d.world, City: src.city, Event: returning})
			must(t, err)
			w1.set(t, "wake-probe", string(ret))
			w2.set(t, "wake-probe", string(ret))
			w1.set(t, "wake-probe", string(raw))
			var current models.City
			for _, node := range []*cacheNode{b, a} {
				node.check(t, cityPath, "", 200, &current)
				if current.ActiveMarch != nil || len(current.Garrison) != 1 || current.Garrison[0].Quantity != 2 || current.ReadRevision < before.ReadRevision+3 {
					t.Fatal(current)
				}
			}
			var saved services.MarchReceipt
			b.check(t, cityPath+"/marches/result?request_id=crash-march", "", 200, &saved)
			if !reflect.DeepEqual(saved, r) {
				t.Fatal(saved, r)
			}
			must(t, db.QueryRow("SELECT COUNT(*) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&count))
			if count != 1 {
				t.Fatal(count)
			}
			checkTrainingDetails(t, d, src.city)
			checkTrainingDetails(t, d, dst.city)
		})
	}
}

func TestCityRaidReturnAfterRestart(t *testing.T) {
	bin := buildTrainingBinary(t)
	d, r, arrival := processMarchDatasetWithMode(t, nil, "raid")
	worker := trainingNode(t, d, bin, "worker")
	worker.arm(t, "event_committed")
	payload, err := json.Marshal(arrival)
	must(t, err)
	done := make(chan struct{})
	go func() { worker.fault("wake-probe", string(payload)); close(done) }()
	worker.entered(t)
	worker.kill()
	select {
	case <-done:
	case <-time.After(7 * time.Second):
		t.Fatal("worker did not exit")
	}

	var returnEvent int64
	must(t, d.game.DB.QueryRow("SELECT id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID).Scan(&returnEvent))
	payloadReturn, err := json.Marshal(services.Wake{World: d.world, City: r.City, Event: returnEvent})
	must(t, err)
	restarted := trainingNode(t, d, bin, "worker")
	restarted.set(t, "wake-probe", string(payload))
	for range 2 {
		restarted.set(t, "wake-probe", string(payloadReturn))
	}

	var reports, status int
	var credited int64
	must(t, d.game.DB.QueryRow("SELECT COUNT(*) FROM battle_report WHERE march_id=? AND report_type=2", r.MarchID).Scan(&reports))
	must(t, d.game.DB.QueryRow("SELECT status FROM army_march WHERE id=?", r.MarchID).Scan(&status))
	must(t, d.game.DB.QueryRow("SELECT COALESCE(SUM(delta),0) FROM resource_ledger WHERE city_id=? AND source_type=2 AND source_id=? AND reason=4", r.City, returnEvent).Scan(&credited))
	if reports != 1 || status != 2 || credited != 24*models.Unit {
		t.Fatal(reports, status, credited)
	}
}
