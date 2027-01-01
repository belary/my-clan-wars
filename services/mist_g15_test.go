package services

import (
	"errors"
	"fmt"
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

func g15Submit(t *testing.T, f *fixture, from MarchTarget, cmd MarchCommand) (MarchReceipt, error) {
	t.Helper()
	if !cmd.MarchSelection.normalize() {
		t.Fatal("invalid fixture command")
	}
	key, err := commandKey(cmd.Request, struct {
		Type    string
		Target  MarchTarget
		Command MarchCommand
	}{"march", from, cmd})
	if err != nil {
		t.Fatal(err)
	}
	out, due, err := f.s.marchAttempt(t.Context(), from, cmd, key)
	if due.ID != 0 {
		t.Fatal("unexpected event", due)
	}
	return out, err
}

func TestMySQLG15Admission(t *testing.T) {
	f, from, sel := g15CampFixture(t)
	guide, err := f.s.MistGuide(t.Context(), from.World, from.Player, from.City)
	if err != nil {
		t.Fatal(err)
	}
	other := sel
	for _, cell := range guide.Cells {
		if cell.Camp != nil && cell.Camp.Code == "bandit" && (cell.X != sel.X || cell.Y != sel.Y) {
			other.X, other.Y = cell.X, cell.Y
			break
		}
	}
	if other.X == sel.X && other.Y == sel.Y {
		t.Fatal("missing second target")
	}
	sel.Troops = []MarchTroopSelection{{"obs_shield", 4}, {"obs_light_cav", 2}}
	other.Troops = append([]MarchTroopSelection(nil), sel.Troops...)
	q, err := f.s.MarchPreview(t.Context(), from, sel)
	if err != nil {
		t.Fatal(err)
	}
	q2, err := f.s.MarchPreview(t.Context(), from, other)
	if err != nil {
		t.Fatal(err)
	}
	first := MarchCommand{MarchSelection: sel, Request: "g15-admission", Version: q.Version}
	second := MarchCommand{MarchSelection: other, Request: "g15-other", Version: q2.Version}
	// Reject the second deduction after the first row has changed in the transaction.
	db := f.s.DB
	exec(t, db, `CREATE TRIGGER g15_second_deduction BEFORE DELETE ON city_troop FOR EACH ROW
 SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fixture second deduction failure'`)
	if _, err := g15Submit(t, f, from, first); err == nil {
		t.Fatal("unexpected acceptance")
	}
	exec(t, db, "DROP TRIGGER g15_second_deduction")
	if n := scalar(t, db, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", from.City); n != 10 {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE world_id=?", from.World); n != 0 {
		t.Fatal(n)
	}
	type result struct {
		receipt MarchReceipt
		err     error
	}
	results := make(chan result, 2)
	for _, cmd := range []MarchCommand{first, second} {
		go func() { r, err := g15Submit(t, f, from, cmd); results <- result{r, err} }()
	}
	var firstReceipt MarchReceipt
	for range 2 {
		item := <-results
		if item.err == nil {
			firstReceipt = item.receipt
		} else if !errors.Is(item.err, ErrMarchTroops) {
			t.Fatal(item.err)
		}
	}
	if firstReceipt.MarchID == 0 {
		t.Fatal("no winner")
	}
	if n := scalar(t, db, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", from.City); n != 4 {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM march_troop WHERE march_id=?", firstReceipt.MarchID); n != 2 {
		t.Fatal(n)
	}
	winner := first
	if firstReceipt.Preview.X != sel.X || firstReceipt.Preview.Y != sel.Y {
		winner = second
	}
	replay, err := g15Submit(t, f, from, winner)
	if err != nil || !reflect.DeepEqual(replay, firstReceipt) {
		t.Fatal(replay, err)
	}
	compareTrainingProjection(t, f, TrainingTarget(from))
	page, err := f.s.Marches(t.Context(), from, FeedQuery{Limit: 1})
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Troops) != 2 || page.Next != "" {
		t.Fatal(page, err)
	}
}

func TestMySQLG15WithdrawReturn(t *testing.T) {
	f, from, _ := g15CampFixture(t)
	to := addMarchCity(t, f, "g15-withdraw")
	f.clock.Add(24 * 3600)
	sel := marchSelectionFor(t, f, to.City, 0)
	sel.Code = ""
	sel.Troops = []MarchTroopSelection{{"obs_shield", 6}, {"obs_light_cav", 2}}
	q, err := f.s.MarchPreview(t.Context(), from, sel)
	if err != nil {
		t.Fatal(err)
	}
	r, err := g15Submit(t, f, from, MarchCommand{MarchSelection: sel, Target: to.City, Request: "g15-withdraw", Version: q.Version})
	if err != nil {
		t.Fatal(err)
	}
	// The occupation marker is the value consumed by the withdrawal branch.
	exec(t, f.s.DB, "UPDATE city SET occupation_report_id=900 WHERE id=?", to.City)
	scoutAdvance(t, f, r.Preview.Arrival)
	scoutAdvance(t, f, r.Preview.ExpectedReturn)
	scoutAdvance(t, f, r.Preview.ExpectedReturn)
	page, err := f.s.Marches(t.Context(), from, FeedQuery{ID: r.MarchID})
	if err != nil || len(page.Items) != 1 || page.Items[0].Withdrawal != "target_occupied" ||
		len(page.Items[0].ReturnedTroops) != 2 || page.Items[0].Quantity != "8" {
		t.Fatal(page, err)
	}
	if n := scalar(t, f.s.DB, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", from.City); n != 10 {
		t.Fatal(n)
	}
	if n := scalar(t, f.s.DB, "SELECT SUM(quantity) FROM march_troop WHERE march_id=?", r.MarchID); n != 0 {
		t.Fatal(n)
	}
	compareTrainingProjection(t, f, TrainingTarget(from))
}

func TestMySQLG15Battle(t *testing.T) {
	for _, tc := range []struct {
		mode                              string
		attackLoss, defenseLoss, returned int64
	}{
		{"", 5, 5, 3}, {modeRaid, 2, 2, 6},
	} {
		t.Run("mode-"+tc.mode, func(t *testing.T) {
			f, from, sel := g15CampFixture(t)
			s, db, ctx := f.s, f.s.DB, t.Context()
			s.CityActors = true
			forest := scalar(t, db, "SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code='forest'", from.World)
			player, err := s.CreateDevPlayer(ctx, "g15-defense")
			if err != nil {
				t.Fatal(err)
			}
			joined, err := s.JoinMist(ctx, from.World, player, forest, "g15-defense")
			if err != nil {
				t.Fatal(err)
			}
			to := MarchTarget{from.World, player, joined.CityID}
			exec(t, db, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", to.City)
			exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,IF(t.code='for_spear',3,2) FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code IN ('for_spear','for_light_cav')`, to.City, to.World)
			exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,40,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='wall'`, to.City, to.World)
			rebuildBattleFixture(t, f, to.City)
			f.clock.Add(24 * 3600)
			selection := marchSelectionFor(t, f, to.City, 0)
			selection.Code, selection.Troops, selection.Mode = "", sel.Troops, tc.mode
			q, err := s.MarchPreview(ctx, from, selection)
			if err != nil {
				t.Fatal(err)
			}
			r, err := s.March(ctx, from, MarchCommand{MarchSelection: selection, Target: to.City, Request: "g15-city", Version: q.Version})
			if err != nil {
				t.Fatal(err)
			}
			alerts, err := s.IncomingMarches(ctx, to)
			if err != nil || len(alerts.Items) != 1 || alerts.Items[0].Count != 1 {
				t.Fatal(alerts, err)
			}
			scoutAdvance(t, f, r.Preview.Arrival)
			a, err := s.Reports(ctx, from, FeedQuery{Limit: 1})
			if err != nil || len(a.Items) != 1 {
				t.Fatal(a, err)
			}
			report := a.Items[0]
			if report.Weighted == nil || report.AttackPower != "236" || report.DefensePower != "164" || report.AttackLoss != tc.attackLoss ||
				report.DefenseLoss != tc.defenseLoss || len(report.AttackerTroops) != 2 || len(report.DefenderTroops) != 2 {
				t.Fatal(report)
			}
			defender, err := s.Reports(ctx, to, FeedQuery{Limit: 1})
			if err != nil || len(defender.Items) != 1 || !reflect.DeepEqual(defender.Items[0].AttackerTroops, report.AttackerTroops) {
				t.Fatal(defender, err)
			}
			scoutAdvance(t, f, r.Preview.ExpectedReturn)
			scoutAdvance(t, f, r.Preview.ExpectedReturn)
			moves, err := s.Marches(ctx, from, FeedQuery{ID: r.MarchID})
			if err != nil || len(moves.Items) != 1 || len(moves.Items[0].ReturnedTroops) != 2 ||
				moves.Items[0].Received == nil || moves.Items[0].Quantity != fmt.Sprint(tc.returned) {
				t.Fatal(moves, err)
			}
			if n := scalar(t, db, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", from.City); n != 2+tc.returned {
				t.Fatal(n)
			}
			compareTrainingProjection(t, f, TrainingTarget(from))
		})
	}
}

func TestMySQLG15CampBattle(t *testing.T) {
	f, from, sel := g15CampFixture(t)
	sel.Troops = []MarchTroopSelection{{"obs_shield", 1}, {"obs_light_cav", 1}}
	q, err := f.s.MarchPreview(t.Context(), from, sel)
	if err != nil {
		t.Fatal(err)
	}
	r, err := f.s.March(t.Context(), from, MarchCommand{MarchSelection: sel, Request: "g15-camp", Version: q.Version})
	if err != nil {
		t.Fatal(err)
	}
	scoutAdvance(t, f, r.Preview.Arrival)
	view, err := f.s.Marches(t.Context(), from, FeedQuery{ID: r.MarchID})
	if err != nil || len(view.Items) != 1 || view.Items[0].Cargo == nil || len(view.Items[0].Troops) != 1 || view.Items[0].Troops[0].Code != "obs_light_cav" {
		t.Fatal(view, err)
	}
	scoutAdvance(t, f, r.Preview.ExpectedReturn)
	report, err := f.s.Reports(t.Context(), from, FeedQuery{Limit: 1})
	if err != nil || len(report.Items) != 1 || report.Items[0].DefensePower != "41" {
		t.Fatal(report, err)
	}
}

func TestMySQLG15Siege(t *testing.T) {
	f := newSiegeFixture(t)
	f.clock.Add(7200)
	from := MarchTarget(f.first)
	db := f.s.DB
	exec(t, db, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", from.City)
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity)
 SELECT ?, t.id, 2 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_light_cav'`, from.City, from.World)
	rebuildBattleFixture(t, f.fixture, from.City)
	sel := marchSelectionFor(t, f.fixture, f.branch.City, 0)
	sel.Code, sel.Mode = "", modeSiege
	sel.Troops = []MarchTroopSelection{{"obs_shield", 5}, {"obs_light_cav", 2}}
	q, err := f.s.MarchPreview(t.Context(), from, sel)
	if err != nil || q.MaxCarry != 0 {
		t.Fatal(q, err)
	}
	r, err := f.s.March(t.Context(), from, MarchCommand{MarchSelection: sel, Target: f.branch.City, Request: "g15-siege", Version: q.Version})
	if err != nil {
		t.Fatal(err)
	}
	scoutAdvance(t, f.fixture, r.Preview.Arrival)
	if n := scalar(t, db, "SELECT COUNT(*) FROM city c JOIN world_player p ON p.id=c.world_player_id WHERE c.id=? AND p.player_id=?", f.branch.City, from.Player); n != 1 {
		t.Fatal(n)
	}
	scoutAdvance(t, f.fixture, r.Preview.ExpectedReturn)
	report, err := f.s.Reports(t.Context(), from, FeedQuery{Limit: 1})
	if err != nil || len(report.Items) != 1 || !report.Items[0].Siege || report.Items[0].Loot != (models.Goods{}) {
		t.Fatal(report, err)
	}
}
