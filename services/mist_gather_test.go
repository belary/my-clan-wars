package services

import (
	"my-clan-wars/models"
	"testing"
)

func gatherFixture(t *testing.T) (*fixture, MarchTarget, map[string]MarchSelection) {
	t.Helper()
	f, base := trainingFixture(t)
	home := MarchTarget(base)
	db := f.s.DB
	f.s.CityActors = true
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", home.World)
	exec(t, db, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", home.City)
	seedMarchAttacker(t, f, home.City, 6)
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,2 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_light_cav'`, home.City, home.World)
	rebuildBattleFixture(t, f, home.City)
	guide, err := f.s.MistGuide(t.Context(), home.World, home.Player, home.City)
	if err != nil {
		t.Fatal(err)
	}
	sites := map[string]MarchSelection{}
	for _, c := range guide.Cells {
		if r := c.Resource; r != nil {
			if c.Camp != nil || c.Village != "" || r.Cap != 96*models.Unit {
				t.Fatal(c)
			}
			sites[r.Code] = MarchSelection{X: c.X, Y: c.Y, TargetType: "resource", Mode: modeGather, ResourceCode: r.Code, Code: "obs_shield", Quantity: 3}
		}
	}
	if len(sites) != 4 {
		t.Fatal(sites)
	}
	return f, home, sites
}

func TestMySQLG07Preview(t *testing.T) {
	f, home, sites := gatherFixture(t)
	sel := sites["iron"]
	inf, err := f.s.MarchPreview(t.Context(), home, sel)
	if err != nil || inf.GatherAmount != 72*models.Unit || inf.BreaksProtection {
		t.Fatal(inf, err)
	}
	sel.Code, sel.Quantity = "obs_light_cav", 2
	cav, err := f.s.MarchPreview(t.Context(), home, sel)
	if err != nil || cav.GatherAmount != 96*models.Unit || cav.MaxCarry != 112*models.Unit || cav.Seconds >= inf.Seconds || cav.Version == inf.Version {
		t.Fatal(cav, err)
	}
	t.Logf("iron (%d,%d) infantry 72/%ds cavalry 96/%ds one way", sel.X, sel.Y, inf.Seconds, cav.Seconds)
}
