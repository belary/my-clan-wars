package baseline

import (
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

// Only ephemeral test worlds may publish a spend policy in this suite.
func (d *dataset) enableTestGold(t *testing.T) {
	t.Helper()
	_, err := d.game.SetGoldGrants(t.Context(), d.world, 0, true)
	must(t, err)
	_, err = d.game.BackfillGoldPage(t.Context(), d.world, 1, 50)
	must(t, err)
	_, err = d.game.DB.Exec(`INSERT INTO world_gold_policy(world_id,revision,grant_enabled,spend_enabled,grant_batch,quote_version)
 SELECT world_id,2,1,1,grant_batch,quote_version FROM world_gold_policy WHERE world_id=? AND revision=1`, d.world)
	must(t, err)
}

func TestGoldOldWake(t *testing.T) {
	cfg := testdb.Pulsar(t)
	ctx := t.Context()
	d := newDataset(t, 1, time.Now().UTC().Add(-10*time.Minute).Truncate(time.Second))
	d.enableTestGold(t)
	s := &d.cities[0]
	var err error
	s.order, err = d.build(ctx, 0)
	must(t, err)
	old := d.wake(t, 0)
	target := services.FinishTarget{World: d.world, Player: s.player, City: s.city, Order: s.order.ID}
	r, err := d.game.FinishNow(ctx, target, services.FinishCommand{Request: "first", Version: "mist-finish-v1", Price: 2, Balance: 4})
	must(t, err)
	if r.Result != "paid" {
		t.Fatal(r)
	}
	next, err := d.game.Build(ctx, d.world, s.player, s.city, services.SiteCommand{Slot: 1, Code: "wood", TargetLevel: 1}, "next")
	must(t, err)
	if !next.FinishAt.Before(time.Now()) {
		t.Fatal("next not due")
	}
	// Withhold the new wake and disable scanning. Only old duplicates can run.
	_, err = d.game.DB.Exec("UPDATE world_event SET publish_after=NULL WHERE subject_id=? AND world_id=?", next.ID, d.world)
	must(t, err)
	var before, after string
	stock := func(dst *string) {
		must(t, d.game.DB.QueryRow("SELECT CONCAT_WS(',',read_rev,settled_at,wood,clay,iron,crop) FROM city_mist_stock WHERE city_id=?", s.city).Scan(dst))
	}
	stock(&before)
	metrics := newRecorder()
	stop := d.startWorker(t, cfg, metrics, false)
	eventually(t, 10*time.Second, func() bool { return metrics.count("broker_connected") == 1 })
	send := d.notify(t, cfg)
	send(old)
	send(old)
	eventually(t, 10*time.Second, func() bool { return metrics.count("ack") >= 2 })
	stock(&after)
	if before != after || d.completed(t) != 1 || metrics.count("wake_duplicate") != 2 {
		t.Fatal("old message touched successor", before, after)
	}
	s.order = next
	send(d.wake(t, 0))
	send(old)
	eventually(t, 10*time.Second, func() bool { return metrics.count("ack") >= 4 })
	stop()
	if d.completed(t) != 2 || metrics.count("wake_duplicate") != 3 {
		t.Fatal("reordered event")
	}
	a, err := d.game.AuditGold(ctx, d.world)
	must(t, err)
	if a.Mismatches+a.OrderMismatches != 0 {
		t.Fatal(a)
	}
}
