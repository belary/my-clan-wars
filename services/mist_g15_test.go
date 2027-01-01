package services

import (
	"errors"
	"reflect"
	"testing"

	"my-clan-wars/models"
)

func g15CampFixture(t *testing.T) (*fixture, MarchTarget, MarchSelection) {
	t.Helper()
	f, base := trainingFixture(t)
	from := MarchTarget(base)
	db := f.s.DB
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", from.World)
	exec(t, db, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", from.City)
	seedMarchAttacker(t, f, from.City, 8)
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity)
 SELECT ?,t.id,2 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_light_cav'`, from.City, from.World)
	rebuildBattleFixture(t, f, from.City)
	var sel MarchSelection
	sel.TargetType, sel.CampCode = "camp", "bandit"
	sel.Troops = []MarchTroopSelection{{"obs_shield", 6}, {"obs_light_cav", 2}}
	guide, err := f.s.MistGuide(t.Context(), from.World, from.Player, from.City)
	if err != nil {
		t.Fatal(err)
	}
	for _, cell := range guide.Cells {
		if cell.Camp != nil && cell.Camp.Code == sel.CampCode {
			sel.X, sel.Y = cell.X, cell.Y
			return f, from, sel
		}
	}
	t.Fatal("missing bandit camp")

	return f, from, sel
}

func TestMySQLG15Quote(t *testing.T) {
	f, from, sel := g15CampFixture(t)
	q, err := f.s.MarchPreview(t.Context(), from, sel)
	if err != nil || q.Formula != mistBattleWeightedVersion || q.Quantity != 8 ||
		q.Speed != 6000 || q.AttackInf != 156 || q.AttackCav != 80 ||
		q.MaxCarry != 256*models.Unit || q.TeamUpkeep != 10*models.Unit || len(q.Troops) != 2 {
		t.Fatal(q, err)
	}
	sel.Troops[0], sel.Troops[1] = sel.Troops[1], sel.Troops[0]
	again, err := f.s.MarchPreview(t.Context(), from, sel)
	if err != nil || !reflect.DeepEqual(q, again) {
		t.Fatal(again, err)
	}
	sel.Troops[0].Quantity = 3
	if _, err = f.s.MarchPreview(t.Context(), from, sel); !errors.Is(err, ErrMarchTroops) {
		t.Fatal(err)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM army_march WHERE world_id=?", from.World); n != 0 {
		t.Fatal(n)
	}
}
