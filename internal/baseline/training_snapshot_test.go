package baseline

import (
	"encoding/json"
	"fmt"
	"my-clan-wars/services"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/models"
)

func checkTrainingDetails(t *testing.T, d *dataset, city int64) {
	t.Helper()
	tx, err := d.game.DB.BeginTx(t.Context(), nil)
	must(t, err)
	defer tx.Rollback()
	var row citystate.Record
	must(t, tx.QueryRow("SELECT "+citystate.Columns+" FROM city_mist_stock s WHERE city_id=?", city).Scan(row.Dest()...))
	must(t, row.Decode())
	r, err := models.LoadMist(t.Context(), tx, city)
	must(t, err)
	derived, err := citystate.Derive(t.Context(), tx, city, r)
	must(t, err)
	derived.Revision = row.Revision
	// Compare the serialized snapshot including troop payloads and rates.
	if !reflect.DeepEqual(row.State, derived) {
		t.Fatalf("independent training reconstruction mismatch: %+v %+v", row.State, derived)
	}
}

func TestTrainingDBSnapshots(t *testing.T) {
	bin := buildTrainingBinary(t)
	t.Setenv("SLG_SQL_STATS", "1")
	d := trainingDataset(t, 1)
	actor := d.cities[0]
	a, b := trainingNode(t, d, bin, "api"), trainingNode(t, d, bin, "api")
	path := fmt.Sprintf("/api/v1/worlds/%d/cities/%d", d.world, actor.city)
	body := nodeTrainingBody(t, d, 0, "snapshot", 3)
	r := trainingHTTP(t, a.api, http.MethodPost, path+"/training", body)
	if r.Code != 200 {
		t.Fatal(r)
	}
	var before models.City
	b.check(t, path, "", 200, &before)
	if before.ActiveTraining == nil || before.ActiveTraining.ID != r.Data.Order.ID || before.TroopReserved != 3000000 || len(before.Garrison) != 0 {
		t.Fatal(before)
	}
	var preview services.TrainingPreview
	b.check(t, path+"/training/preview?troop_code=obs_shield&quantity=1", "", 200, &preview)
	if preview.Max != 0 || preview.Option.Code != "obs_shield" {
		t.Fatal(preview)
	}
	b.check(t, path+"/training/preview?troop_code=obs_shield&quantity=1&player_id=9", "", 400, nil)
	worker := trainingNode(t, d, bin, "worker")
	eventually(t, 5*time.Second, func() bool { return !time.Now().Before(r.Data.Order.Finish) })
	var event int64
	must(t, d.game.DB.QueryRow("SELECT id FROM world_event WHERE event_type=2 AND subject_id=?", r.Data.Order.ID).Scan(&event))
	wakeBytes, err := json.Marshal(services.Wake{World: d.world, City: actor.city, Event: event})
	raw := string(wakeBytes)
	must(t, err)
	worker.set(t, "wake-probe", raw)
	for _, node := range []api{a.api, b.api, a.api, b.api} {
		var city models.City
		node.check(t, path, "", 200, &city)
		if city.ActiveTraining != nil || len(city.Garrison) != 1 || city.Garrison[0].Quantity != 3 ||
			city.TroopUpkeep != 3000000 || city.TroopReserved != 0 || city.Economy.Rate.Crop != 4000000 || city.ReadRevision != before.ReadRevision+1 {
			t.Fatal(city)
		}
	}
	checkTrainingDetails(t, d, actor.city)
	d.game.Now = func() time.Time { return r.Data.Order.Finish }
	ctx, stats := sqlstats.Start(t.Context())
	city, err := d.game.City(ctx, d.world, actor.player, actor.city)
	must(t, err)
	if stats.Selects != 1 || len(stats.Calls) != 1 || city.Garrison[0].Quantity != 3 {
		t.Fatal("city read amplification", stats, city)
	}
	guide, err := d.game.MistGuide(t.Context(), d.world, actor.player, actor.city)
	must(t, err)
	guideBytes, err := json.Marshal(guide.Cells)
	raw = string(guideBytes)
	must(t, err)
	if strings.Contains(raw, "garrison") || strings.Contains(raw, "training") || strings.Contains(raw, "obs_shield") {
		t.Fatal("public map contains troops", raw)
	}
}
