//go:build hc03

package baseline

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"my-clan-wars/services"
)

func TestHC05Return(t *testing.T) {
	bin := buildTrainingBinary(t)
	var a, b, x, y *cacheNode
	d, r, wake := processMarchDatasetWith(t, func(d *dataset) {
		a, b = trainingNode(t, d, bin, "api"), trainingNode(t, d, bin, "api")
		x, y = trainingNode(t, d, bin, "worker"), trainingNode(t, d, bin, "worker")
	})
	db := d.game.DB
	checkMarchStage(t, d, r.MarchID, 0)
	_, err := db.Exec("UPDATE game_world SET march_enabled=0 WHERE id=?", d.world)
	must(t, err)
	p := r.Preview
	path := fmt.Sprintf("/api/v1/worlds/%d/cities/%d/marches", d.world, r.City)
	body := func(id string) string {
		return fmt.Sprintf(`{"x":%d,"y":%d,"target_city_id":"%d","troop_code":"obs_shield","quantity":"1","request_id":%q,"quote_version":%q}`, p.X, p.Y, p.Target, id, p.Version)
	}
	if rejected := trainingHTTP(t, a.api, "POST", path, body("closed-march")); rejected.Code != 409 || rejected.ErrorCode != "march_disabled" {
		t.Fatal("expected disabled march intake", rejected)
	}
	var replay services.MarchReceipt
	b.check(t, path, body("crash-march"), 200, &replay)
	if replay != r {
		t.Fatal("old receipt changed")
	}
	raw, err := json.Marshal(wake)
	must(t, err)
	y.set(t, "wake-probe", string(raw))
	checkMarchStage(t, d, r.MarchID, 1)
	var ret services.Wake
	must(t, db.QueryRow("SELECT world_id,city_id,id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID).Scan(&ret.World, &ret.City, &ret.Event))
	payload, err := json.Marshal(ret)
	must(t, err)
	x.arm(t, "event_precommit")
	done := make(chan error, 1)
	go func() { _, e := x.fault("wake-probe", string(payload)); done <- e }()
	x.entered(t)
	start := time.Now()
	x.kill()
	if <-done == nil {
		t.Fatal("killed transaction returned success")
	}
	checkMarchStage(t, d, r.MarchID, 1)
	z := trainingNode(t, d, bin, "worker")
	for _, n := range []*cacheNode{y, z} {
		go func() { _, e := n.fault("wake-probe", string(payload)); done <- e }()
	}
	for range 2 {
		must(t, <-done)
	}
	z.set(t, "wake-probe", string(raw))
	a.check(t, path+"/result?request_id=crash-march", "", 200, &replay)
	if replay != r {
		t.Fatal("receipt changed on return")
	}
	var n int
	must(t, db.QueryRow("SELECT COUNT(*) FROM army_march WHERE world_id=?", d.world).Scan(&n))
	if n != 1 {
		t.Fatal("new march while closed")
	}
	checkMarchStage(t, d, r.MarchID, 2)
	t.Logf("return=%d killed before commit, concurrent recovery and replay verified in %s", ret.Event, time.Since(start))
}
