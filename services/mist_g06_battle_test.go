package services

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"my-clan-wars/models"
)

func TestG06CounterRules(t *testing.T) {
	for _, tc := range []struct {
		formula, code, camp, mode              string
		n, attack, defenders, defense          int64
		wantAttack, wantLoss, wantDefenderLoss int64
	}{
		{mistBattleCountersVersion, "obs_shield", "bandit", "", 3, 26, 4, 12, 78, 1, 4},
		{mistBattleCountersVersion, "obs_shield", "bandit", modeRaid, 3, 26, 4, 12, 78, 0, 2},
		{mistBattleCountersVersion, "obs_light_cav", "bandit", "", 2, 40, 4, 12, 100, 0, 4},
		{mistBattleCountersVersion, "obs_light_cav", "bandit", modeRaid, 2, 40, 4, 12, 100, 0, 2},
		{mistBattleCountersVersion, "for_light_cav", "bandit", "", 2, 42, 4, 12, 105, 0, 4},
		{mistBattleCountersVersion, "obs_light_cav", "goblin", "", 2, 40, 2, 10, 80, 0, 2},
		{mistBattleCountersVersion, "obs_light_cav", "mine", "", 2, 40, 5, 15, 80, 1, 5},
		{mistBattleVersion, "obs_light_cav", "bandit", "", 2, 40, 4, 12, 80, 1, 4},
	} {
		terms := marchSnapshot{Formula: tc.formula, Code: tc.code, Attack: int(tc.attack), Camp: campDefinition{Code: tc.camp}, Mode: tc.mode}
		r, err := terms.resolveBattle(tc.n, tc.defenders, tc.defense, mistWallEffect{})
		if err != nil || r.Winner != 1 || r.Attack != tc.wantAttack || r.AttackerLoss != tc.wantLoss || r.DefenderLoss != tc.wantDefenderLoss {
			t.Fatal(tc, r, err)
		}
	}
	// Equal remainders use the lower troop ID, even with different classes.
	d := battleDefenderSnapshot{Troop: models.GarrisonTroop{Quantity: 2}, Troops: []battleDefenderTroop{
		{Troop: models.GarrisonTroop{Troop: 10, Code: "for_spear", Quantity: 1}, Defense: 34},
		{Troop: models.GarrisonTroop{Troop: 20, Code: "for_light_cav", Quantity: 1}, Defense: 20},
	}}
	r, g, err := d.resolve(marchSnapshot{Formula: mistBattleCountersVersion, Code: "obs_shield", Attack: 26}, 2)
	if err != nil || r.DefenderLoss != 1 || g[0].Loss != 1 || g[1].Loss != 0 {
		t.Fatal(r, g, err)
	}
}

// Reproduce the historical persisted layout in the isolated test DB: v1
// terms and a receipt with no formula field. No new production test switch.
func g06LegacyMarch(t *testing.T, f *fixture, r MarchReceipt) MarchReceipt {
	t.Helper()
	var raw []byte
	if err := f.s.DB.QueryRow("SELECT terms_snapshot FROM army_march WHERE id=?", r.MarchID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var terms marchSnapshot
	if err := decode(raw, &terms); err != nil {
		t.Fatal(err)
	}
	if len(terms.Troops) != 1 {
		t.Fatal(terms)
	}
	g := terms.Troops[0]
	terms.Formula, terms.Troop, terms.Code, terms.Attack, terms.Defense, terms.Carry, terms.Upkeep = mistBattleVersion, g.Troop, g.Code, g.Attack, g.Defense, g.Carry, g.Upkeep
	terms.Troops, terms.FullCarry, terms.TeamUpkeep, terms.CampDefense = nil, 0, 0, [2]int64{}
	raw, err := json.Marshal(terms)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, f.s.DB, "UPDATE army_march SET terms_snapshot=? WHERE id=?", raw, r.MarchID)
	r.Preview.Formula, r.Preview.Troops, r.Preview.Speed, r.Preview.TeamUpkeep, r.Preview.AttackInf, r.Preview.AttackCav = "", nil, 0, 0, 0, 0
	raw, err = json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, f.s.DB, "UPDATE command_request q JOIN army_march m ON m.command_request_id=q.id SET q.result=? WHERE m.id=?", raw, r.MarchID)
	rebuildBattleFixture(t, f, r.City)

	return r
}

func TestMySQLG06MixedDefense(t *testing.T) {
	for _, tc := range []struct {
		name, mode, code                                   string
		n, attack, defense, lossA, lossD, lossInf, lossCav int64
		winner                                             int
		legacy                                             bool
	}{
		{"attack", "", "obs_light_cav", 4, 160, 182, 4, 4, 2, 2, 2, false},
		{"raid", modeRaid, "obs_light_cav", 4, 160, 182, 4, 2, 1, 1, 2, false},
		{"raid-win", modeRaid, "obs_light_cav", 5, 200, 182, 2, 2, 1, 1, 1, false},
		{"legacy-raid", modeRaid, "obs_shield", 8, 208, 156, 3, 2, 1, 1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, base := trainingFixture(t)
			ctx, s, db := t.Context(), f.s, f.s.DB
			s.CityActors = true
			from := MarchTarget(base)
			exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", from.World)
			exec(t, db, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", from.City)
			seedMarchAttacker(t, f, from.City, 8)
			exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,5 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_light_cav'`, from.City, from.World)
			rebuildBattleFixture(t, f, from.City)
			forest := scalar(t, db, "SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code='forest'", from.World)
			player, err := s.CreateDevPlayer(ctx, "g06-defense")
			if err != nil {
				t.Fatal(err)
			}
			joined, err := s.JoinMist(ctx, from.World, player, forest, "g06-defense")
			if err != nil {
				t.Fatal(err)
			}
			to := MarchTarget{from.World, player, joined.CityID}
			exec(t, db, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", to.City)
			exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,IF(t.code='for_spear',3,2) FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code IN ('for_spear','for_light_cav')`, to.City, to.World)
			exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,40,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='wall'`, to.City, to.World)
			rebuildBattleFixture(t, f, to.City)
			f.clock.Add(24 * 3600)
			sel := marchSelectionFor(t, f, to.City, tc.n)
			sel.Code, sel.Mode = tc.code, tc.mode
			q, err := s.MarchPreview(ctx, from, sel)
			if err != nil || q.Formula != mistBattleWeightedVersion {
				t.Fatal(q, err)
			}
			cmd := MarchCommand{MarchSelection: sel, Target: to.City, Request: "g06-mixed", Version: q.Version}
			r, err := s.March(ctx, from, cmd)
			if err != nil {
				t.Fatal(err)
			}
			if tc.legacy {
				r = g06LegacyMarch(t, f, r)
			}
			before, err := s.City(ctx, to.World, to.Player, to.City)
			if err != nil || before.TroopUpkeep != 7*models.Unit {
				t.Fatal(before.TroopUpkeep, err)
			}
			scoutAdvance(t, f, r.Preview.Arrival)
			a, err := s.Reports(ctx, from, FeedQuery{Limit: 5})
			if err != nil || len(a.Items) != 1 {
				t.Fatal(a, err)
			}
			b, err := s.Reports(ctx, to, FeedQuery{ID: a.Items[0].ID})
			if err != nil || len(b.Items) != 1 {
				t.Fatal(b, err)
			}
			av, bv := a.Items[0], b.Items[0]
			if av.AttackerTroop != tc.code || av.Winner != tc.winner || av.AttackLoss != tc.lossA || av.DefenseLoss != tc.lossD || av.Defense != 5 || av.Attack != tc.n || !reflect.DeepEqual(av.DefenderTroops, []ReportTroop{{"for_spear", 3, tc.lossInf}, {"for_light_cav", 2, tc.lossCav}}) {
				t.Fatal(av)
			}
			var result mistBattleResult
			var raw []byte
			if err = db.QueryRow("SELECT casualties FROM battle_report WHERE march_id=?", r.MarchID).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			if err = decode(raw, &result); err != nil || result.Attack != tc.attack || result.Defense != tc.defense {
				t.Fatal(result, err)
			}
			if tc.legacy && av.Formula != mistBattleVersion || !tc.legacy && av.Formula != mistBattleWeightedVersion {
				t.Fatal(av.Formula)
			}
			av.Role, bv.Role = "", ""
			av.MarchID, bv.MarchID = 0, 0
			if !reflect.DeepEqual(av, bv) {
				t.Fatal(av, bv)
			}
			defender, err := s.City(ctx, to.World, to.Player, to.City)
			if err != nil || defender.TroopUpkeep != (7-tc.lossInf-2*tc.lossCav)*models.Unit {
				t.Fatal(defender.TroopUpkeep, err)
			}
			if got := scalar(t, db, `SELECT COALESCE(SUM(ct.quantity),0) FROM city_troop ct JOIN cfg_troop t ON t.id=ct.troop_type_id WHERE ct.city_id=? AND t.code='for_spear'`, to.City); got != 3-tc.lossInf {
				t.Fatal(got)
			}
			if got := scalar(t, db, `SELECT COALESCE(SUM(ct.quantity),0) FROM city_troop ct JOIN cfg_troop t ON t.id=ct.troop_type_id WHERE ct.city_id=? AND t.code='for_light_cav'`, to.City); got != 2-tc.lossCav {
				t.Fatal(got)
			}
			compareTrainingProjection(t, f, TrainingTarget(to))
			compareTrainingProjection(t, f, TrainingTarget(from))
			if tc.winner == 1 {
				f.s = &GameService{DB: db, Now: s.Now, MaxCatchup: 64}
				scoutAdvance(t, f, r.Preview.ExpectedReturn)
				if final := f.city(t); final.ActiveMarch != nil || final.TroopUpkeep != (18-tc.lossA*map[string]int64{"obs_shield": 1, "obs_light_cav": 2}[tc.code])*models.Unit {
					t.Fatal(final.ActiveMarch, final.TroopUpkeep)
				}
				if replay, err := f.s.March(ctx, from, cmd); err != nil || !reflect.DeepEqual(replay, r) {
					t.Fatal(replay, err)
				}
			}
		})
	}
}

func TestMySQLG06LegacySingleReturn(t *testing.T) {
	f, from, _, cmd, r, wake := marchBattleFixture(t)
	ctx, db := t.Context(), f.s.DB
	r = g06LegacyMarch(t, f, r)
	scoutAdvance(t, f, r.Preview.Arrival)
	var old []byte
	if err := db.QueryRow("SELECT JSON_ARRAY(attacker_snapshot,defender_snapshot,casualties,loot,combat_log) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&old); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id=? AND attacker_snapshot->>'$.terms.formula'='mist-battle-v1' AND JSON_CONTAINS_PATH(defender_snapshot,'one','$.troops')=0", r.MarchID) != 1 {
		t.Fatal("not historical single-defender layout")
	}
	f.s = &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
	scoutAdvance(t, f, r.Preview.ExpectedReturn)
	if err := f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	if final := f.city(t); final.ActiveMarch != nil || len(final.Garrison) != 1 || final.Garrison[0].Quantity != 5 {
		t.Fatal(final.ActiveMarch, final.Garrison)
	}
	var current []byte
	if err := db.QueryRow("SELECT JSON_ARRAY(attacker_snapshot,defender_snapshot,casualties,loot,combat_log) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&current); err != nil || !bytes.Equal(old, current) {
		t.Fatal("historic report changed", err)
	}
	if replay, err := f.s.March(ctx, from, cmd); err != nil || !reflect.DeepEqual(replay, r) {
		t.Fatal(replay, err)
	}
	page, err := f.s.Reports(ctx, from, FeedQuery{Limit: 1})
	if err != nil || len(page.Items) != 1 || page.Items[0].Formula != mistBattleVersion || page.Items[0].AttackLoss != 1 {
		t.Fatal(page, err)
	}
}
