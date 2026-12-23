package baseline

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestTrainingCacheRecovery(t *testing.T) {
	bin := buildTrainingBinary(t)
	d := bindTrial(t, trainingDataset(t, 2))
	ctx, actor := t.Context(), d.cities[0]
	// Allow enough real time for held cache rebuilds and network faults.
	_, err := d.game.DB.Exec("UPDATE cfg_troop SET train_seconds=3 WHERE ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?)", d.world)
	must(t, err)
	a, b := d.node(t, bin, "api", nil, nil), d.node(t, bin, "api", nil, nil)
	var original models.City
	b.check(t, d.path(0), "", 200, &original)
	old, revision, err := d.game.CityCache.Read(ctx, actor.city, actor.player)
	must(t, err)
	var legacy map[string]any
	must(t, json.Unmarshal(old, &legacy))
	delete(legacy, "format")
	old, err = json.Marshal(legacy)
	must(t, err)
	must(t, d.game.CityCache.Invalidate(ctx, actor.city))
	ticket, err := d.game.CityCache.Claim(ctx, actor.city)
	must(t, err)
	must(t, d.game.CityCache.Publish(ctx, actor.city, actor.player, revision, ticket, old))
	if _, found, _ := d.game.CachedCity(ctx, actor.player, actor.city, time.Now()); found {
		t.Fatal("old snapshot format accepted")
	}
	must(t, d.game.CityCache.Invalidate(ctx, actor.city))
	a.arm(t, "city_before_publish")
	pending := make(chan error, 1)
	go func() {
		req, _ := http.NewRequest("GET", a.url+d.path(0), nil)
		req.Header.Set("Authorization", "Bearer "+d.token)
		res, err := a.client.Do(req)
		if res != nil {
			res.Body.Close()
		}
		pending <- err
	}()
	a.entered(t)
	body := nodeTrainingBody(t, d.dataset, 0, "cache-order", 3)
	batch := trainingHTTP(t, b.api, "POST", d.path(0)+"/training", body)
	if batch.Code != 200 {
		t.Fatal(batch)
	}
	a.set(t, "release", "")
	must(t, <-pending)
	var inTraining models.City
	for _, node := range []api{a.api, b.api} {
		node.check(t, d.path(0), "", 200, &inTraining)
		if inTraining.ActiveTraining == nil || inTraining.ActiveTraining.ID != batch.Data.Order.ID || inTraining.ReadRevision != original.ReadRevision+1 {
			t.Fatal("stale builder restored old state", inTraining)
		}
	}
	checkTrainingDetails(t, d.dataset, actor.city)
	worker := d.node(t, bin, "worker", nil, nil)
	worker.set(t, "scan", `{"disabled":true}`)
	var event int64
	must(t, d.game.DB.QueryRow("SELECT id FROM world_event WHERE event_type=2 AND subject_id=?", batch.Data.Order.ID).Scan(&event))
	wake := fmt.Sprintf(`{"world_id":"%d","city_id":"%d","event_id":"%d"}`, d.world, actor.city, event)
	eventually(t, 12*time.Second, func() bool { return !time.Now().Before(batch.Data.Order.Finish) })
	// A due cached projection is capped and never issues soldiers itself.
	var due models.City
	b.check(t, d.path(0), "", 200, &due)
	if !due.PendingEvents || len(due.Garrison) != 0 {
		t.Fatal(due)
	}
	worker.set(t, "wake-probe", wake)
	for _, node := range []api{b.api, a.api, b.api} {
		var city models.City
		node.check(t, d.path(0), "", 200, &city)
		if city.ActiveTraining != nil || city.Garrison[0].Quantity != 3 || city.ReadRevision != original.ReadRevision+2 || city.Economy.Rate.Crop != 4000000 {
			t.Fatal(city)
		}
	}
	checkTrainingDetails(t, d.dataset, actor.city)

	partition := relay(t, d.server.Address)
	c := d.node(t, bin, "api", partition, nil)
	otherBody := nodeTrainingBody(t, d.dataset, 1, "cache-retry", 1)
	other := c.as(d.other)
	partition.loseRedis.Store(true)
	failed := trainingHTTP(t, other, "POST", d.path(1)+"/training", otherBody)
	if failed.Code != 503 || failed.ErrorCode != "city_cache_guard" || partition.loseRedis.Load() {
		t.Fatal(failed)
	}
	var count int
	must(t, d.game.DB.QueryRow("SELECT COUNT(*) FROM game_order WHERE queue_type=2 AND city_id=?", d.cities[1].city).Scan(&count))
	if count != 0 {
		t.Fatal("failed invalidation committed order")
	}
	partition.disconnect()
	failed = trainingHTTP(t, other, "POST", d.path(1)+"/training", otherBody)
	if failed.Code != 503 {
		t.Fatal(failed)
	}
	partition.cut.Store(false)
	var recovered trainingReply
	eventually(t, 6*time.Second, func() bool {
		recovered = trainingHTTP(t, other, "POST", d.path(1)+"/training", otherBody)
		if recovered.Code != 200 && recovered.Code != 503 {
			t.Fatal(recovered)
		}
		return recovered.Code == 200
	})
	var seen models.City
	b.as(d.other).check(t, d.path(1), "", 200, &seen)
	if seen.ActiveTraining == nil || seen.ActiveTraining.ID != recovered.Data.Order.ID {
		t.Fatal(seen)
	}

	// Restart the owned no-save Redis child. Existing bindings cannot trust
	// its new run ID. Retirement is authorized by this child's supervisor.
	d.server.Restart(t)
	raw, _, err := d.game.CityCache.Read(ctx, actor.city, actor.player)
	if err == nil || len(raw) != 0 {
		t.Fatal("stale binding accepted new Redis")
	}
	must(t, d.admin.Retire(ctx, d.game.DB, d.server))
	var cold models.City
	b.check(t, d.path(0), "", 200, &cold)
	if cold.Garrison[0].Quantity != 3 {
		t.Fatal(cold)
	}
	checkTrainingDetails(t, d.dataset, actor.city)
	t.Logf("Redis restart %s; retirement restored DB_ONLY", d.server.RunID)
}
