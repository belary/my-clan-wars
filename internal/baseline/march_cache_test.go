package baseline

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"my-clan-wars/models"
	"my-clan-wars/services"
)

func TestMarchGuardedRecovery(t *testing.T) {
	if os.Getenv("SLG_CITY_TEST_SERVER") == "" {
		t.Skip("requires isolated Redis executable")
	}
	bin := buildTrainingBinary(t)
	ctx := t.Context()
	var trial *cacheTrial
	var a, b, w2 *cacheNode
	var workers [2]*cacheNode
	var relays [2]*cacheRelay
	var before [2]models.City
	var old []byte
	var ticket string
	var oldRev int64
	d, r, wake := processMarchDatasetWith(t, func(d *dataset) {
		trial = bindTrial(t, d)
		a = trial.node(t, bin, "api", nil, nil)
		b = trial.node(t, bin, "api", nil, nil)
		// Start workers before issuing the march: the first poll runs immediately.
		for i := range workers {
			relays[i] = relay(t, trial.server.Address)
			workers[i] = trial.node(t, bin, "worker", relays[i], nil)
			workers[i].set(t, "scan", `{"disabled":true}`)
		}
		w2 = trial.node(t, bin, "worker", nil, nil)
		w2.set(t, "scan", `{"disabled":true}`)
		old, oldRev = trial.warmSource(t, a, &before[0])
		b.as(trial.other).check(t, trial.path(1), "", 200, &before[1])
		src := d.cities[0]
		// Explicitly verify 2 is rejected by the new-format reader.
		var legacy map[string]any
		must(t, json.Unmarshal(old, &legacy))
		legacy["format"] = 2
		raw, e := json.Marshal(legacy)
		must(t, e)
		must(t, d.game.CityCache.Invalidate(ctx, src.city))
		claim, e := d.game.CityCache.Claim(ctx, src.city)
		must(t, e)
		must(t, d.game.CityCache.Publish(ctx, src.city, src.player, oldRev, claim, raw))
		if _, found, _ := d.game.CachedCity(ctx, src.player, src.city, time.Now()); found {
			t.Fatal("accepted v2 snapshot")
		}
		must(t, d.game.CityCache.Invalidate(ctx, src.city))
		ticket, e = d.game.CityCache.Claim(ctx, src.city)
		must(t, e)
	})
	src := d.cities[0]
	checkMarchStage(t, d, r.MarchID, 0)
	db := d.game.DB
	if err := d.game.CityCache.Publish(ctx, src.city, src.player, oldRev, ticket, old); err == nil {
		t.Fatal("departure admitted stale cache ticket")
	}
	var outbound [2]models.City
	b.check(t, trial.path(0), "", 200, &outbound[0])
	a.as(trial.other).check(t, trial.path(1), "", 200, &outbound[1])
	for i := range 2 {
		if outbound[i].ReadRevision != before[i].ReadRevision+1 || !outbound[i].PendingEvents {
			t.Fatal(outbound[i])
		}
	}
	raw, err := json.Marshal(wake)
	must(t, err)
	for i, mode := range []string{"second-city-disconnect", "second-city-lost-reply"} {
		t.Run(mode, func(t *testing.T) {
			partition, w := relays[i], workers[i]
			w.arm(t, "city_invalidated")
			done := make(chan error, 1)
			go func() { _, e := w.fault("wake-probe", string(raw)); done <- e }()
			w.entered(t)
			if mode == "second-city-disconnect" {
				partition.disconnect()
			} else {
				partition.loseRedis.Store(true)
			}
			w.set(t, "release", "")
			must(t, <-done)
			partition.cut.Store(false)
			if mode == "second-city-lost-reply" && partition.loseRedis.Load() {
				t.Fatal("loss not injected")
			}
			var count int
			must(t, db.QueryRow("SELECT COUNT(*) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&count))
			if count != 0 {
				t.Fatal("partial cache invalidation committed battle")
			}
			var seen models.City
			a.check(t, trial.path(0), "", 200, &seen)
			if seen.ReadRevision != outbound[0].ReadRevision {
				t.Fatal(seen)
			}
			b.as(trial.other).check(t, trial.path(1), "", 200, &seen)
			if seen.ReadRevision != outbound[1].ReadRevision {
				t.Fatal(seen)
			}
		})
	}
	checkMarchStage(t, d, r.MarchID, 0)
	start := time.Now()
	w2.set(t, "wake-probe", string(raw))
	checkMarchStage(t, d, r.MarchID, 1)
	t.Logf("healthy worker recovery verified in %s", time.Since(start))
	var after models.City
	a.check(t, trial.path(0), "", 200, &after)
	if after.ActiveMarch == nil || after.ActiveMarch.Status != 1 || after.ReadRevision != outbound[0].ReadRevision+1 {
		t.Fatal(after)
	}
	b.as(trial.other).check(t, trial.path(1), "", 200, &after)
	if after.ReadRevision != outbound[1].ReadRevision+1 {
		t.Fatal(after)
	}
	var returnEvent int64
	must(t, db.QueryRow("SELECT id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID).Scan(&returnEvent))
	start = time.Now()
	oldRun := trial.server.RunID
	trial.server.Restart(t)
	if oldRun == trial.server.RunID {
		t.Fatal("Redis did not change generation")
	}
	t.Logf("Redis %s run_id %s -> %s", trial.server.Address, oldRun, trial.server.RunID)
	if raw, _, e := d.game.CityCache.Read(ctx, src.city, src.player); e == nil || len(raw) != 0 {
		t.Fatal("stale Redis instance accepted")
	}
	must(t, trial.admin.Retire(ctx, db, trial.server))
	ret, err := json.Marshal(services.Wake{World: d.world, City: src.city, Event: returnEvent})
	must(t, err)
	w2.set(t, "wake-probe", string(ret))
	w2.set(t, "wake-probe", string(raw))
	var returned models.City
	b.check(t, trial.path(0), "", 200, &returned)
	if returned.ActiveMarch != nil || len(returned.Garrison) != 1 || returned.Garrison[0].Quantity != 2 || returned.ReadRevision != outbound[0].ReadRevision+2 {
		t.Fatal(returned)
	}
	checkMarchStage(t, d, r.MarchID, 2)
	t.Logf("restart, retirement, return and replay verified in %s", time.Since(start))
}
