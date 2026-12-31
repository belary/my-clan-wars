package services

import (
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestMySQLG10ReinforcementMixedReports(t *testing.T) {
	f := prepareAid(t)
	db, ctx := f.s.DB, t.Context()
	d := addMarchCity(t, f.fixture, "g10-second-attacker")
	exec(t, db, "UPDATE map_tile SET can_found_city=1 WHERE world_id=? AND x=60 AND y=62", f.world)
	exec(t, db, "UPDATE city SET tile_id=(SELECT id FROM map_tile WHERE world_id=? AND x=60 AND y=62) WHERE id=?", f.world, d.City)
	exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,30,1
 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='rally'`, d.City, f.world)
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,5
 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_shield'`, d.City, f.world)
	rebuildAidCity(t, f.fixture, d.City)
	exec(t, db, `UPDATE city_building c JOIN cfg_building b ON b.id=c.building_type_id SET c.level=5 WHERE c.city_id=? AND b.code='crop'`, f.c.City)
	exec(t, db, "UPDATE city_troop SET quantity=15 WHERE city_id=?", f.c.City)
	rebuildAidCity(t, f.fixture, f.c.City)
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,1
 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_light_cav'`, f.b.City, f.world)
	rebuildAidCity(t, f.fixture, f.b.City)
	f.clock.Add(86400 + 60)
	team := f.send(t, 3)
	scout := marchSelectionFor(t, f.fixture, f.b.City, 1)
	scout.Scout = true
	scoutReceipt, sw := f.attack(t, scout, "g10-scout")
	f.clock.Add(10)
	raidSelection := marchSelectionFor(t, f.fixture, f.b.City, 14)
	raidSelection.Mode = modeRaid
	raid, rw := f.attack(t, raidSelection, "g10-mixed-raid")
	f.clock.Add(10)
	alternate := f
	alternate.c = d
	attack, _ := alternate.attack(t, marchSelectionFor(t, f.fixture, f.b.City, 5), "g10-second-wave")
	f.advance(t, scoutReceipt.Preview.Arrival, sw)
	scoutReport := scalar(t, db, "SELECT id FROM battle_report WHERE march_id=?", scoutReceipt.MarchID)
	p, err := f.s.Reports(ctx, MarchTarget(f.c), FeedQuery{ID: scoutReport})
	if err != nil || len(p.Items) != 1 || p.Items[0].Intel == nil || p.Items[0].Reinforcement != nil ||
		p.Items[0].Intel.Garrison != "中等" {
		t.Fatal(p, err)
	}
	f.advance(t, raid.Preview.Arrival, rw)
	afterRaid := scalar(t, db, "SELECT quantity FROM city_reinforcement WHERE id=?", team.ID)
	if afterRaid <= 0 || afterRaid >= 3 {
		t.Fatal("raid did not leave a changed roster", afterRaid)
	}

	// The due second wave settles before the host's same-second recall.
	f.clock.Store(attack.Preview.Arrival.Unix())
	ret, err := f.s.ChangeReinforcement(ctx, f.b, f.recall(team, f.b, "g10-host-recall"))
	if err != nil || ret.Status != "returning" || !ret.Leave.Equal(attack.Preview.Arrival) {
		t.Fatal(ret, err)
	}
	own, err := f.s.Reinforcements(ctx, f.a)
	if err != nil || len(own) != 1 || len(own[0].Battles) != 2 || own[0].Battles[0].Remaining != ret.Quantity ||
		own[0].Battles[1].Remaining != afterRaid || f.stock(t, f.a).TroopUpkeep != 3*models.Unit {
		t.Fatal(own, err)
	}
	report := scalar(t, db, "SELECT id FROM battle_report WHERE march_id=?", raid.MarchID)
	p, err = f.s.Reports(ctx, MarchTarget(f.b), FeedQuery{ID: report})
	if err != nil || len(p.Items) != 1 || !p.Items[0].Raid || len(p.Items[0].DefenderTroops) != 2 ||
		p.Items[0].Reinforcement == nil || p.Items[0].Reinforcement.Loss != 3-afterRaid {
		t.Fatal(p, err)
	}

	f.clock.Store(ret.Return.Add(time.Second).Unix())
	if err = f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE id=? AND status=2", raid.MarchID) != 1 {
		t.Fatal("attacker replay did not complete")
	}
	if scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", f.a.City) != ret.Quantity {
		t.Fatal("wrong reinforcement survivors")
	}
}
