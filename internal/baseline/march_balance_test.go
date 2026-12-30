package baseline

import (
	"database/sql"
	"encoding/json"
	"testing"

	"my-clan-wars/models"
)

// The two-city process fixture trains two shields and sends one against an
// empty city. Verify the rows independently of the HTTP projection.
func checkMarchStage(t *testing.T, d *dataset, id int64, stage int) {
	t.Helper()
	checkMarchStageAt(t, d, id, stage, d.cities[1].city)
}

func checkMarchStageAt(t *testing.T, d *dataset, id int64, stage int, target int64) {
	t.Helper()
	tx, err := d.game.DB.BeginTx(t.Context(), &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	must(t, err)
	defer tx.Rollback()
	var state, trained, accepted, home, sent, live, reports, arrivals, returns, pending int
	var loss, loot, result []byte
	var carried models.Goods
	must(t, tx.QueryRow(`SELECT m.status, mt.initial_quantity,mt.quantity,m.loot_wood,m.loot_clay,m.loot_iron,m.loot_crop,
 m.return_result,b.casualties,b.loot,
 (SELECT SUM(quantity) FROM game_order WHERE city_id=m.source_city_id AND order_type=3),
 (SELECT SUM(quantity) FROM game_order WHERE city_id=m.source_city_id AND order_type=3 AND status=1),
 (SELECT SUM(quantity) FROM city_troop WHERE city_id=m.source_city_id),
 (SELECT COUNT(*) FROM battle_report WHERE march_id=m.id),
 (SELECT COUNT(*) FROM world_event WHERE subject_id=m.id AND event_type=3 AND status=1),
 (SELECT COUNT(*) FROM world_event WHERE subject_id=m.id AND event_type=4 AND status=1),
 (SELECT COUNT(*) FROM world_event WHERE world_id=m.world_id AND event_type IN (3,4) AND status<>1)
 FROM army_march m JOIN march_troop mt ON m.id=mt.march_id LEFT JOIN battle_report b ON b.march_id=m.id
 WHERE m.id=? AND m.source_city_id=? AND m.target_city_id=?`, id, d.cities[0].city, target).Scan(&state, &sent, &live, &carried.Wood, &carried.Clay, &carried.Iron, &carried.Crop, &result, &loss, &loot, &accepted, &trained, &home, &reports, &arrivals, &returns, &pending))
	var losses struct{ AttackerLoss, DefenderLoss int }
	var taken models.Goods
	var ret struct {
		Quantity           int `json:"quantity,string"`
		Received, Overflow models.Goods
	}
	if stage > 0 {
		must(t, json.Unmarshal(loss, &losses))
		must(t, json.Unmarshal(loot, &taken))
	}
	if stage == 2 {
		must(t, json.Unmarshal(result, &ret))
	}
	if state != stage || reports != min(stage, 1) || arrivals != reports || returns != max(stage-1, 0) || pending != 1-returns ||
		accepted != 2 || trained != accepted || trained != home+live+losses.AttackerLoss || losses.DefenderLoss != 0 ||
		sent != 1 || sent != live+ret.Quantity+losses.AttackerLoss || ret.Quantity != returns {
		t.Fatalf("stage=%d actual=%d trained=%d/%d home=%d sent=%d live=%d losses=%v returned=%d reports=%d events=%d/%d pending=%d", stage, state, trained, accepted, home, sent, live, losses, ret.Quantity, reports, arrivals, returns, pending)
	}
	for i, n := range taken.Array() {
		if n != carried.Array()[i]+ret.Received.Array()[i]+ret.Overflow.Array()[i] {
			t.Fatal("loot mismatch", i)
		}
	}
	must(t, tx.Commit())
	for _, c := range d.cities {
		checkTrainingDetails(t, d, c.city)
	}
	t.Logf("march=%d stage=%d reports=%d pending=%d home=%d live=%d received=%v overflow=%v", id, state, reports, pending, home, live, ret.Received, ret.Overflow)
}
