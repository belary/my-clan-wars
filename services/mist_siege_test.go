package services

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
	"my-clan-wars/settings"
)

type siegeFixture struct {
	*fixture
	owner, branch, first, second TrainingTarget
	founded                      time.Time
}

func newSiegeFixture(t *testing.T) siegeFixture {
	t.Helper()
	f := mistFixture(t)
	owner := governanceTarget(f)
	guide, err := f.s.MistGuide(t.Context(), f.world, owner.Player, owner.City)
	if err != nil || guide.Objective != nil {
		t.Fatal(guide.Objective, err)
	}
	a, b := addMarchCity(t, f, "siege-first"), addMarchCity(t, f, "siege-second")
	f.clock.Add(24 * 3600)
	for _, c := range []TrainingTarget{owner, a, b} {
		settlementResidence(t, f, c)
	}
	trip := startSettlement(t, f, owner, settlementCells(t, f, owner)[0])
	f.clock.Store(trip.Arrival.Unix())
	if err = f.s.HandleWake(t.Context(), settlementWake(t, f, owner, trip.ID, settlementArrivalEvent)); err != nil {
		t.Fatal(err)
	}
	branch := owner
	branch.City = scalar(t, f.s.DB, "SELECT new_city_id FROM mist_settlement WHERE id=?", trip.ID)
	for _, c := range []TrainingTarget{a, b, branch} {
		exec(t, f.s.DB, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,30,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
 WHERE w.id=? AND b.code='rally'`, c.City, f.world)
		exec(t, f.s.DB, `INSERT INTO city_troop(city_id,troop_type_id,quantity)
  SELECT ?,t.id,? FROM cfg_troop t JOIN city c ON c.id=? JOIN world_player m ON m.id=c.world_player_id
  WHERE m.faction_id=t.faction_id AND t.code='obs_shield'`, c.City, map[bool]int{true: 3, false: 5}[c == branch], c.City)
		rebuildAidCity(t, f, c.City)
	}
	exec(t, f.s.DB, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
	return siegeFixture{f, owner, branch, a, b, trip.Arrival}
}

func siegeCommand(t *testing.T, f siegeFixture, from TrainingTarget, qty int64, name string) MarchCommand {
	t.Helper()
	selection := marchSelectionFor(t, f.fixture, f.branch.City, qty)
	selection.Mode = modeSiege
	q, err := f.s.MarchPreview(t.Context(), MarchTarget(from), selection)
	if err != nil || q.MaxCarry != 0 {
		t.Fatal(q, err)
	}
	return MarchCommand{MarchSelection: selection, Target: q.Target, Request: name, Version: q.Version}
}

func TestMySQLSiegeAdmission(t *testing.T) {
	f := newSiegeFixture(t)
	ctx := t.Context()
	guide, err := f.s.MistGuide(ctx, f.world, f.second.Player, f.second.City)
	if err != nil || guide.Objective == nil || guide.Objective.ID != f.branch.City || !guide.Objective.ProtectedUntil.Equal(f.founded.Add(2*time.Hour)) {
		t.Fatal(guide.Objective, err)
	}
	sel := marchSelectionFor(t, f.fixture, f.branch.City, 5)
	sel.Mode = modeSiege
	if _, err = f.s.MarchPreview(ctx, MarchTarget(f.first), sel); !errors.Is(err, ErrSiegeProtected) {
		t.Fatal(err)
	}
	f.clock.Add(7200)
	if _, err = f.s.MarchPreview(ctx, MarchTarget(f.branch), sel); !errors.Is(err, ErrMarchTarget) {
		t.Fatal(err)
	}
	capital := marchSelectionFor(t, f.fixture, f.owner.City, 5)
	capital.Mode = modeSiege
	if _, err = f.s.MarchPreview(ctx, MarchTarget(f.first), capital); !errors.Is(err, ErrMarchTarget) {
		t.Fatal(err)
	}
	if _, err = f.s.MarchPreview(ctx, MarchTarget{f.world - 1, f.second.Player, f.second.City}, sel); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	ordinary, wake := hcSend(t, f.fixture, MarchTarget(f.second), f.branch.City, 5, "ordinary-wins")
	f.clock.Store(ordinary.Preview.Arrival.Unix())
	if err = f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM battle_report WHERE march_id=? AND result=1", ordinary.MarchID); n != 1 {
		t.Fatal(n)
	}
	if n := scalar(t, f.s.DB, "SELECT occupation_report_id FROM city WHERE id=?", f.branch.City); n != 0 {
		t.Fatal(n)
	}
	if _, err = f.s.MarchPreview(ctx, MarchTarget(f.second), sel); !errors.Is(err, ErrMarchTroops) { // one survivor
		t.Fatal(err)
	}
	cooldown := sel
	cooldown.Quantity = 1
	f.clock.Store(ordinary.Preview.ExpectedReturn.Unix())
	if err = f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if f.s.now().Before(ordinary.Preview.Arrival.Add(2 * time.Hour)) {
		if _, err = f.s.MarchPreview(ctx, MarchTarget(f.second), cooldown); !errors.Is(err, ErrMarchCooldown) {
			t.Fatal(err)
		}
	}
	f.clock.Store(max(f.clock.Load(), ordinary.Preview.Arrival.Add(2*time.Hour).Unix()))
	al := createAlliance(t, f.fixture, f.owner, f.second, "SIEGE")
	if _, err = f.s.ChangeAlliance(ctx, f.second, acceptAllianceCmd(al, f.owner)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.MarchPreview(ctx, MarchTarget(f.second), cooldown); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = f.s.ChangeAlliance(ctx, f.second, AllianceCommand{Request: "siege-leave", Action: "leave", Peer: f.owner.City, Alliance: al.Alliance}); err != nil {
		t.Fatal(err)
	}
	secondSite := settlementCells(t, f.fixture, f.second)[0]
	later := startSettlement(t, f.fixture, f.second, secondSite)
	f.clock.Store(later.Arrival.Unix())
	if err = f.s.HandleWake(ctx, settlementWake(t, f.fixture, f.second, later.ID, settlementArrivalEvent)); err != nil {
		t.Fatal(err)
	}
	guide, err = f.s.MistGuide(ctx, f.world, f.second.Player, f.second.City)
	if err != nil || guide.Objective.ID != f.branch.City || len(guide.Cities) != 2 {
		t.Fatal(guide.Objective, guide.Cities, err)
	}
	if _, err = f.s.MarchPreview(ctx, MarchTarget(f.second), sel); !errors.Is(err, ErrConflict) {
		t.Fatal("must reserve the branch slot", err)
	}
	cmd := siegeCommand(t, f, f.first, 5, "siege-first")
	r, err := f.s.March(ctx, MarchTarget(f.first), cmd)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := f.s.March(ctx, MarchTarget(f.first), cmd)
	if err != nil || !reflect.DeepEqual(replay, r) {
		t.Fatal(replay, err)
	}
	if _, err = f.s.StartSettlement(ctx, f.first, "while-sieging", sel.X, sel.Y); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = f.s.ChangeAlliance(ctx, f.owner, AllianceCommand{Request: "invite-attack", Action: "invite", Peer: f.first.City, Alliance: al.Alliance}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.ChangeAlliance(ctx, f.first, acceptAllianceCmd(al, f.owner)); !errors.Is(err, ErrConflict) {
		t.Fatal("accepted alliance during attack", err)
	}

}

// Rebuild v25 structures only inside the fixture's disposable database. The
// original requests and ordinary battle remain present across the migration.
func TestMySQLSiegeMigration(t *testing.T) {
	f, from, to, cmd, r, wake := marchBattleFixture(t)
	ctx, db := t.Context(), f.s.DB
	f.clock.Store(r.Preview.Arrival.Unix())
	if err := f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	exec(t, db, "ALTER TABLE city DROP COLUMN occupation_report_id")
	exec(t, db, `ALTER TABLE army_march MODIFY active_source_city_id BIGINT UNSIGNED GENERATED ALWAYS AS
 (CASE WHEN status IN (0,1) THEN source_city_id ELSE NULL END) STORED COMMENT '活动队伍的出发城'`)
	exec(t, db, "ALTER TABLE army_march DROP COLUMN return_city_id,DROP COLUMN no_battle_reason")
	exec(t, db, `ALTER TABLE game_order DROP CHECK ck_order_completion,ADD CONSTRAINT ck_order_completion CHECK (
 finish_at>start_at AND ((status=0 AND completed_at IS NULL AND gold_ledger_id IS NULL)
 OR (status=1 AND completed_at IS NOT NULL AND ((gold_ledger_id IS NULL AND completed_at=finish_at)
 OR (queue_type=1 AND gold_ledger_id>0 AND completed_at>=start_at AND completed_at<finish_at)))))`)
	exec(t, db, "DELETE FROM schema_migration WHERE version=26")
	for range 2 {
		if err := settings.MigrateMist(ctx, db, "../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	replay, err := f.s.March(ctx, from, cmd)
	if err != nil || !reflect.DeepEqual(replay, r) {
		t.Fatal(replay, err)
	}
	report := scalar(t, db, "SELECT id FROM battle_report WHERE march_id=?", r.MarchID)
	page, err := f.s.Reports(ctx, to, FeedQuery{ID: report})
	if err != nil || len(page.Items) != 1 || page.Items[0].Siege {
		t.Fatal(page, err)
	}
	f.clock.Store(r.Preview.ExpectedReturn.Unix())
	if err = f.s.HandleWake(ctx, hcEvent(t, f, r.MarchID, 4)); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE id=? AND status=2", r.MarchID); n != 1 {
		t.Fatal(n)
	}
}

func TestMySQLSiegeDefense(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		attackers, defenders, wall int
		result, occupation         int64
	}{
		{"empty", 1, 0, 0, 1, 1}, {"empty-wall", 1, 0, 20, 2, 0}, {"draw", 21, 13, 0, 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSiegeFixture(t)
			db, ctx := f.s.DB, t.Context()
			f.clock.Add(7200)
			exec(t, db, `UPDATE city_building cb JOIN cfg_building b ON b.id=cb.building_type_id
   SET cb.level=3 WHERE cb.city_id IN (?,?) AND b.code='crop'`, f.first.City, f.branch.City)
			exec(t, db, "UPDATE city_troop SET quantity=? WHERE city_id=?", tc.attackers, f.first.City)
			if tc.defenders == 0 {
				exec(t, db, "DELETE FROM city_troop WHERE city_id=?", f.branch.City)
			} else {
				exec(t, db, "UPDATE city_troop SET quantity=? WHERE city_id=?", tc.defenders, f.branch.City)
			}
			if tc.wall > 0 {
				exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
    SELECT ?,b.id,40,? FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
    WHERE w.id=? AND b.code='wall'`, f.branch.City, tc.wall, f.world)
			}
			rebuildAidCity(t, f.fixture, f.first.City)
			rebuildAidCity(t, f.fixture, f.branch.City)
			cmd := siegeCommand(t, f, f.first, int64(tc.attackers), "test-defense")
			r, err := f.s.March(ctx, MarchTarget(f.first), cmd)
			if err != nil {
				t.Fatal(err)
			}
			f.clock.Store(r.Preview.Arrival.Unix())
			if err = f.s.HandleWake(ctx, hcEvent(t, f.fixture, r.MarchID, 3)); err != nil {
				t.Fatal(err)
			}
			if got := scalar(t, db, "SELECT result FROM battle_report WHERE march_id=?", r.MarchID); got != tc.result {
				t.Fatal(got)
			}
			if got := scalar(t, db, "SELECT occupation_report_id>0 FROM city WHERE id=?", f.branch.City); got != tc.occupation {
				t.Fatal(got)
			}
		})
	}
}

func TestMySQLSiegeOccupationHandoff(t *testing.T) {
	f := newSiegeFixture(t)
	ctx, db := t.Context(), f.s.DB
	f.clock.Add(7200)
	exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,19,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
 WHERE w.id=? AND b.code='barracks'`, f.branch.City, f.world)
	rebuildAidCity(t, f.fixture, f.branch.City)
	siege, err := f.s.March(ctx, MarchTarget(f.first), siegeCommand(t, f, f.first, 5, "capture"))
	if err != nil {
		t.Fatal(err)
	}
	send := func(request string, scout bool) MarchReceipt {
		t.Helper()
		sel := marchSelectionFor(t, f.fixture, f.second.City, 1)
		sel.Scout = scout
		p, err := f.s.MarchPreview(ctx, MarchTarget(f.branch), sel)
		if err != nil {
			t.Fatal(err)
		}
		r, err := f.s.March(ctx, MarchTarget(f.branch), MarchCommand{MarchSelection: sel, Request: request, Target: p.Target, Version: p.Version})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// A returning attack brings cargo, and a second team remains on its outward leg.
	sel := marchSelectionFor(t, f.fixture, f.second.City, 1)
	sel.Scout = true
	q, err := f.s.MarchPreview(ctx, MarchTarget(f.branch), sel)
	if err != nil {
		t.Fatal(err)
	}
	depart := siege.Preview.Arrival.Add(-time.Duration(q.Seconds) * time.Second)
	if depart.Unix() <= f.clock.Load() {
		// Reposition an unused capital to a nearby valid scouting target.
		tile := scalar(t, db, `SELECT tile.id FROM map_tile tile JOIN city c ON c.id=? JOIN map_tile dest ON dest.id=c.tile_id
   WHERE tile.world_id=c.world_id AND tile.can_found_city=1
   AND ABS(CAST(tile.x AS SIGNED)-CAST(dest.x AS SIGNED))+ABS(CAST(tile.y AS SIGNED)-CAST(dest.y AS SIGNED))=1
   AND NOT EXISTS (SELECT 1 FROM city occupied WHERE occupied.tile_id=tile.id) ORDER BY tile.id LIMIT 1`, f.branch.City)
		exec(t, db, "UPDATE city SET tile_id=? WHERE id=?", tile, f.second.City)
		depart = siege.Preview.Arrival.Add(-600 * time.Second)
	}
	exec(t, db, "DELETE FROM city_troop WHERE city_id=?", f.second.City)
	rebuildAidCity(t, f.fixture, f.second.City)
	f.clock.Store(depart.Unix() - 1)
	before := send("return-with-loot", false)
	f.clock.Store(depart.Unix() + 1)
	after := send("scout-outbound", true)
	if !before.Preview.Arrival.Before(siege.Preview.Arrival) || !after.Preview.Arrival.After(siege.Preview.Arrival) {
		t.Fatal(before, after, siege)
	}
	f.clock.Store(siege.Preview.Arrival.Unix() - 5)
	if err = f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	order, err := f.s.Build(ctx, f.world, f.branch.Player, f.branch.City, SiteCommand{1, "wood", 1}, "carry-build")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.SetGoldGrants(ctx, f.world, 0, true); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.BackfillGoldPage(ctx, f.world, 1, 50); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.SetGoldSpending(ctx, f.world, 1, true); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.SwitchGovernance(ctx, f.branch, freeGovernance("before-occupation", models.GovernanceMilitary, 0)); err != nil {
		t.Fatal(err)
	}
	quote, err := f.s.GovernanceQuote(ctx, f.branch)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.SwitchGovernance(ctx, f.branch, GovernanceCommand{Request: "paid-occupation", Mode: models.GovernanceCommerce, Expected: &quote.Version, Payment: "gold", Price: &quote.Price, Balance: &quote.Balance, Quote: quote.Quote}); err != nil {
		t.Fatal(err)
	}
	ownerGold, err := f.s.Gold(ctx, f.world, f.owner.Player)
	if err != nil {
		t.Fatal(err)
	}
	winnerGold, err := f.s.Gold(ctx, f.world, f.first.Player)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.SetTrainingIntake(ctx, f.world, true); err != nil {
		t.Fatal(err)
	}
	_, training := orderTroops(t, f.fixture, f.branch, "obs_shield", "cut-training", 1)

	f.clock.Store(siege.Preview.Arrival.Unix())
	wake := hcEvent(t, f.fixture, siege.MarchID, 3)
	exec(t, db, `CREATE TRIGGER siege_fault BEFORE UPDATE ON city FOR EACH ROW
 BEGIN IF NEW.occupation_report_id<>OLD.occupation_report_id THEN SIGNAL SQLSTATE '40001' SET MYSQL_ERRNO=1213,MESSAGE_TEXT='injected occupation failure'; END IF; END`)
	if err = f.s.HandleWake(ctx, wake); !Transient(err) {
		t.Fatal(err)
	}
	exec(t, db, "DROP TRIGGER siege_fault")
	if n := scalar(t, db, "SELECT occupation_report_id FROM city WHERE id=?", f.branch.City); n != 0 {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE return_city_id IS NOT NULL"); n != 0 {
		t.Fatal(n)
	}
	restarted := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
	for range 2 {
		if err = restarted.HandleWake(ctx, wake); err != nil {
			t.Fatal(err)
		}
	}
	if n := scalar(t, db, "SELECT status FROM game_order WHERE id=?", training.Order.ID); n != 2 {
		t.Fatal(n)
	}
	for _, check := range []struct {
		player int64
		gold   GoldBalance
	}{{f.owner.Player, ownerGold}, {f.first.Player, winnerGold}} {
		if after, err := restarted.Gold(ctx, f.world, check.player); err != nil || after != check.gold {
			t.Fatal(after, err)
		}
	}
	audit, err := restarted.AuditGold(ctx, f.world)
	if err != nil || audit.Mismatches != 0 || audit.GovernanceMismatches != 0 {
		t.Fatal(audit, err)
	}
	newOwner := TrainingTarget{f.world, f.first.Player, f.branch.City}
	city, err := restarted.City(ctx, newOwner.World, newOwner.Player, newOwner.City)
	if err != nil || city.Governance.Mode != models.GovernanceNone || city.ActiveOrder == nil || city.ActiveOrder.ID != order.ID || city.ActiveTraining != nil {
		t.Fatal(city, err)
	}
	if _, err = restarted.Build(ctx, f.world, f.branch.Player, f.branch.City, SiteCommand{1, "wood", 2}, "former-owner"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	report := scalar(t, db, "SELECT occupation_report_id FROM city WHERE id=?", f.branch.City)
	full, err := restarted.Reports(ctx, MarchTarget(f.owner), FeedQuery{ID: report})
	if err != nil || len(full.Items) != 1 || !full.Items[0].Siege || full.Items[0].CurrentLord != "siege-first" {
		t.Fatal(full, err)
	}
	alert, err := restarted.BattleNotifications(ctx, MarchTarget(f.owner))
	if err != nil || alert.ReportID != report {
		t.Fatal(alert, err)
	}
	if err = restarted.ReadBattleNotifications(ctx, MarchTarget(f.owner), []int64{report}); err != nil {
		t.Fatal(err)
	}
	if wake := hcEvent(t, f.fixture, before.MarchID, 4); wake.City != f.owner.City {
		t.Fatal(wake)
	}
	exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,30,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
 WHERE w.id=? AND b.code='rally'`, f.owner.City, f.world)
	exec(t, db, `UPDATE city_building cb JOIN cfg_building b ON b.id=cb.building_type_id
 SET cb.level=3 WHERE cb.city_id=? AND b.code='crop'`, f.owner.City)
	rebuildAidCity(t, f.fixture, f.owner.City)
	reserve := scalar(t, db, "SELECT FLOOR(crop_rate/1000000)-1 FROM city_mist_stock WHERE city_id=?", f.owner.City)
	if reserve < 2 {
		t.Fatal("bad crop fixture", reserve)
	}
	exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity)
 SELECT ?,t.id,? FROM cfg_troop t JOIN world_player wp ON wp.faction_id=t.faction_id AND wp.ruleset_id=t.ruleset_id
 WHERE wp.id=? AND t.code='obs_shield'`, f.owner.City, reserve, f.joined.WorldPlayerID)
	exec(t, db, `UPDATE city_mist_stock SET wood=warehouse_capacity,clay=warehouse_capacity,
 iron=warehouse_capacity,crop=granary_capacity WHERE city_id=?`, f.owner.City)
	rebuildAidCity(t, f.fixture, f.owner.City)
	f.clock.Store(max(siege.Preview.ExpectedReturn.Unix(), after.Preview.ExpectedReturn.Unix(), order.FinishAt.Unix()))
	// The first scan can create a new due return for a city already visited.
	for range 2 {
		if err = restarted.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE id IN (?,?) AND status=2 AND return_city_id=?", before.MarchID, after.MarchID, f.owner.City); n != 2 {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE id=? AND no_battle_reason='source_occupied'", after.MarchID); n != 1 {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT status FROM game_order WHERE id=?", order.ID); n != 1 {
		t.Fatal(n)
	}
	if n := scalar(t, db, `SELECT COUNT(*) FROM army_march WHERE id IN (?,?) AND return_result->>'$.disbanded'='1'`, before.MarchID, after.MarchID); n != 2 {
		t.Fatal(n)
	}
	if n := scalar(t, db, `SELECT COUNT(*) FROM army_march WHERE id=? AND return_result->>'$.overflow.wood'>0`, before.MarchID); n != 1 {
		t.Fatal("loot should overflow", n)
	}

	history, err := restarted.History(ctx, newOwner.World, newOwner.Player, newOwner.City, 0, 10)
	if err != nil || len(history.Items) != 0 {
		t.Fatal(history, err)
	}
	if _, err = restarted.Build(ctx, newOwner.World, newOwner.Player, newOwner.City, SiteCommand{1, "wood", 2}, "new-owner-build"); err != nil {
		t.Fatal(err)
	}
	_, trained := orderTroops(t, f.fixture, newOwner, "obs_shield", "new-owner-training", 1)
	f.clock.Store(max(f.clock.Load(), trained.Order.Finish.Unix()))
	if err = restarted.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	// Both capitals remain available and the original player can retake the same city.
	f.clock.Store(max(f.clock.Load(), siege.Preview.Arrival.Add(2*time.Hour).Unix()))
	if err = restarted.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	retake, err := restarted.March(ctx, MarchTarget(f.owner), siegeCommand(t, f, f.owner, 2, "retake"))
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(retake.Preview.Arrival.Unix())
	if err = restarted.HandleWake(ctx, hcEvent(t, f.fixture, retake.MarchID, 3)); err != nil {
		t.Fatal(err)
	}
	view, err := restarted.Settlement(ctx, f.owner)
	if err != nil || view.BranchID != f.branch.City {
		t.Fatal(view, err)
	}
}

func TestMySQLSiegeContenders(t *testing.T) {
	for _, scenario := range []struct {
		name                 string
		firstWins, lateFirst bool
	}{
		{"same-second-first-loses", false, false}, {"same-second-first-wins", true, false}, {"late-march-arrives-first", false, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			firstWins := scenario.firstWins
			f := newSiegeFixture(t)
			db, ctx := f.s.DB, t.Context()
			f.clock.Add(7200)
			qty := int64(4)
			if firstWins {
				qty = 5
			}
			// Give both captains equal travel time to exercise the event ID tie breaker.
			for i, c := range []TrainingTarget{f.first, f.second} {
				distanceSquared := 25
				if scenario.lateFirst && i == 1 {
					distanceSquared = 4
				}
				tile := scalar(t, db, `SELECT tile.id FROM map_tile tile JOIN city c ON c.id=? JOIN map_tile dest ON dest.id=c.tile_id
   WHERE tile.world_id=c.world_id AND tile.can_found_city=1 AND (CAST(tile.x AS SIGNED)-CAST(dest.x AS SIGNED))*(CAST(tile.x AS SIGNED)-CAST(dest.x AS SIGNED))
   +(CAST(tile.y AS SIGNED)-CAST(dest.y AS SIGNED))*(CAST(tile.y AS SIGNED)-CAST(dest.y AS SIGNED))=?
   AND NOT EXISTS (SELECT 1 FROM city occupied WHERE occupied.tile_id=tile.id) ORDER BY tile.id LIMIT 1 OFFSET ?`, f.branch.City, distanceSquared, i)
				exec(t, db, "UPDATE city SET tile_id=? WHERE id=?", tile, c.City)
			}
			a, err := f.s.March(ctx, MarchTarget(f.first), siegeCommand(t, f, f.first, qty, "first"))
			if err != nil {
				t.Fatal(err)
			}
			if scenario.lateFirst {
				f.clock.Add(1)
			}
			b, err := f.s.March(ctx, MarchTarget(f.second), siegeCommand(t, f, f.second, 5, "second"))
			if err != nil {
				t.Fatal(err)
			}
			if scenario.lateFirst {
				if !b.Departure.After(a.Departure) || !b.Preview.Arrival.Before(a.Preview.Arrival) {
					t.Fatal(a, b)
				}
			} else if !a.Preview.Arrival.Equal(b.Preview.Arrival) {
				t.Fatal("expected same-second arrivals")
			}
			wakeA, wakeB := hcEvent(t, f.fixture, a.MarchID, 3), hcEvent(t, f.fixture, b.MarchID, 3)
			f.clock.Store(max(a.Preview.Arrival.Unix(), b.Preview.Arrival.Unix()))
			if firstWins {
				exec(t, db, "UPDATE world_event SET retry_after=? WHERE id=?", b.Preview.Arrival.Add(time.Second), wakeA.Event)
				if err = f.s.HandleWake(ctx, wakeB); !errors.Is(err, ErrBlocked) {
					t.Fatal("later contender bypassed retry", err)
				}
				if n := scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id IN (?,?)", a.MarchID, b.MarchID); n != 0 {
					t.Fatal(n)
				}
				exec(t, db, "UPDATE world_event SET retry_after=NULL WHERE id=?", wakeA.Event)
			}
			if err = f.s.HandleWake(ctx, wakeB); err != nil {
				t.Fatal(err)
			}
			var wg sync.WaitGroup
			for _, wake := range []Wake{wakeA, wakeB} {
				wg.Go(func() {
					if err := f.s.HandleWake(ctx, wake); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			winner := f.first
			if !firstWins {
				winner = f.second
			}
			result, err := f.s.Settlement(ctx, winner)
			if err != nil || result.BranchID != f.branch.City {
				t.Fatal(result, err)
			}
			if _, err = f.s.City(ctx, f.world, f.owner.Player, f.branch.City); !errors.Is(err, ErrForbidden) {
				t.Fatal(err)
			}
			city, err := f.s.City(ctx, f.world, winner.Player, f.branch.City)
			if err != nil || len(city.Garrison) != 0 || city.Economy.Balance.Wood < 300*models.Unit {
				t.Fatal(city, err)
			}
			if firstWins {
				if actual := scalar(t, db, `SELECT COUNT(*) FROM army_march WHERE id=? AND status=1 AND no_battle_reason='target_occupied'`, b.MarchID); actual != 1 {
					t.Fatal(actual)
				}
				if actual := scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id IN (?,?)", a.MarchID, b.MarchID); actual != 1 {
					t.Fatal(actual)
				}
			} else {
				if actual := scalar(t, db, "SELECT result FROM battle_report WHERE march_id=?", b.MarchID); actual != 1 {
					t.Fatal(actual)
				}
			}
			if scenario.lateFirst && scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE id=? AND no_battle_reason='target_occupied'", a.MarchID) != 1 {
				t.Fatal("launch order overrode arrival")
			}
			f.clock.Store(max(a.Preview.ExpectedReturn.Unix(), b.Preview.ExpectedReturn.Unix()))
			if err = f.s.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			if n := scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE id IN (?,?) AND status=2", a.MarchID, b.MarchID); n != 2 {
				t.Fatal(n)
			}
		})
	}
}

func TestSiegeOldOrdersWithdrawAfterRetake(t *testing.T) {
	// The city can be back with the original defender when a long march arrives.
	src := citystate.State{Member: 1}
	dst := citystate.State{Member: 2}
	m := marchAuthority{SourceCity: 1, ReturnCity: 1, TargetOccupation: 5, Terms: marchSnapshot{Mode: modeSiege, TargetOccupation: 2}}
	reason, err := marchWithdrawal(t.Context(), nil, event{}, src, dst, m)
	if err != nil || reason != "target_occupied" {
		t.Fatal(reason, err)
	}
}
