package baseline

import (
	"os"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/models"
	"my-clan-wars/services"
)

func TestG11Broker(t *testing.T) {
	cfg := testdb.Pulsar(t)
	d := newDataset(t, 1, time.Now().UTC().Truncate(time.Second).Add(-4*time.Hour))
	ctx, db := t.Context(), d.game.DB
	p := d.cities[0]
	home := services.TrainingTarget{World: d.world, Player: p.player, City: p.city}
	_, err := db.Exec(`INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,21,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='residence'`, p.city, d.world)
	must(t, err)
	guide, err := d.game.MistGuide(ctx, d.world, p.player, p.city)
	must(t, err)
	var trip services.SettlementExpedition
	for _, cell := range guide.Cells {
		if cell.Foundable {
			trip, err = d.game.StartSettlement(ctx, home, "broker-found", cell.X, cell.Y)
			must(t, err)
			break
		}
	}
	if trip.ID == 0 {
		t.Fatal("no test site")
	}
	_, err = db.Exec("UPDATE map_tile SET can_found_city=0 WHERE world_id=? AND x=? AND y=?", d.world, trip.X, trip.Y)
	must(t, err)
	r := newRecorder()
	defer d.startWorker(t, cfg, r, false)()
	wantPublished := 2
	if os.Getenv("HC_CITY_ACTORS") == "1" {
		// The consumer may settle the due return while advancing the queue after ACK.
		wantPublished = 1
	}
	eventually(t, 15*time.Second, func() bool {
		var complete, published int
		must(t, db.QueryRow(`SELECT COUNT(*),COUNT(published_at) FROM world_event WHERE world_id=? AND subject_id=? AND subject_type=4
 AND event_type IN (7,8) AND status=1`, d.world, trip.ID).Scan(&complete, &published))
		return complete == 2 && published >= wantPublished && r.count("ack") >= int64(wantPublished)
	})
	v, err := d.game.Settlement(ctx, home)
	must(t, err)
	if v.Expedition == nil || v.Expedition.Result == nil || v.Expedition.Status != 3 || v.Expedition.Result.Received.Wood != 300*models.Unit {
		t.Fatal(v.Expedition)
	}
}
