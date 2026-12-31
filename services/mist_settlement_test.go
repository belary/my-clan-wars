package services

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"my-clan-wars/models"
	"my-clan-wars/settings"
)

func settlementResidence(t *testing.T, f *fixture, home TrainingTarget) {
	t.Helper()
	exec(t, f.s.DB, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,21,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
 WHERE w.id=? AND b.code='residence'`, home.City, home.World)
	rebuildAidCity(t, f, home.City)
}

func settlementWake(t *testing.T, f *fixture, home TrainingTarget, id int64, kind int) Wake {
	t.Helper()
	wake := Wake{World: home.World, City: home.City}
	err := f.s.DB.QueryRow("SELECT id FROM world_event WHERE world_id=? AND city_id=? AND event_type=? AND subject_id=?",
		home.World, home.City, kind, id).Scan(&wake.Event)
	if err != nil {
		t.Fatal(err)
	}
	return wake
}

func startSettlement(t *testing.T, f *fixture, home TrainingTarget, cell MapCell) SettlementExpedition {
	t.Helper()
	r, err := f.s.StartSettlement(t.Context(), home, "found-branch", cell.X, cell.Y)
	if err != nil {
		t.Fatal(r, err)
	}
	return r
}

func TestMySQLSettlementFounding(t *testing.T) {
	f := mistFixture(t)
	home := governanceTarget(f)
	outsider := addMarchCity(t, f, "outsider")
	f.clock.Add(24 * 3600)
	settlementResidence(t, f, home)
	target := settlementCells(t, f, home)[0]
	gold, err := f.s.Gold(t.Context(), home.World, home.Player)
	if err != nil {
		t.Fatal(err)
	}
	r := startSettlement(t, f, home, target)
	wake := settlementWake(t, f, home, r.ID, settlementArrivalEvent)
	ctx, db := t.Context(), f.s.DB
	f.clock.Store(r.Arrival.Add(-time.Second).Unix())
	if err := f.s.HandleWake(ctx, wake); !errors.Is(err, ErrEarly) {
		t.Fatal(err)
	}
	f.clock.Store(r.Arrival.Add(40 * time.Minute).Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	view, err := f.s.Settlement(ctx, home)
	if err != nil || view.Expedition == nil || view.Expedition.Status != 2 || !view.HasBranch {
		t.Fatal(view, err)
	}
	branch := home
	branch.City = view.Expedition.NewCity
	afterGold, err := f.s.Gold(ctx, home.World, home.Player)
	if err != nil || afterGold != gold {
		t.Fatal(afterGold, gold, err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	member := scalar(t, db, "SELECT world_player_id FROM city WHERE id=?", outsider.City)
	_, err = marchProtection(ctx, tx, home.World, member, outsider.City, branch.City, f.s.now(), false)
	tx.Rollback()
	if err != nil {
		t.Fatal("branch extended beginner protection", err)
	}
	guide, err := f.s.MistGuide(ctx, home.World, home.Player, branch.City)
	if err != nil || len(guide.Cities) != 2 || !guide.Cities[0].Capital || guide.Cities[1].ID != branch.City ||
		guide.Home.X != target.X || guide.Home.Y != target.Y || guide.Exploration != nil {
		t.Fatal(guide.Home, guide.Cities, err)
	}
	c, err := f.s.City(ctx, branch.World, branch.Player, branch.City)
	if err != nil || c.WorldPlayerID != f.joined.WorldPlayerID || len(c.Buildings) != 21 || c.Economy.Balance.Wood != 308*models.Unit ||
		c.Governance.Mode != models.GovernanceNone || len(c.Garrison) != 0 || c.ActiveOrder != nil || c.ActiveTraining != nil {
		t.Fatal(c, err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM city_mist_stock WHERE city_id=? AND settled_at=? AND wood=?", branch.City, r.Arrival, 300*models.Unit) != 1 ||
		scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND source_type=3 AND delta=?", branch.City, 300*models.Unit) != 4 {
		t.Fatal("incorrect founding inventory or ledger")
	}
	if _, err = f.s.StartSettlement(ctx, home, "extra", target.X, target.Y); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = f.s.StartSettlement(ctx, branch, "extra-branch", target.X, target.Y); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = f.s.StartSettlement(ctx, branch, "found-branch", target.X, target.Y); !errors.Is(err, ErrConflict) {
		t.Fatal("receipt crossed cities", err)
	}
	if _, err = f.s.City(ctx, home.World, outsider.Player, branch.City); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = f.s.Build(ctx, home.World, outsider.Player, branch.City, SiteCommand{1, "wood", 1}, "foreign-build"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	rejoin, err := f.s.JoinMist(ctx, f.world, home.Player, f.faction, "same-player")
	if err != nil || rejoin != f.joined {
		t.Fatal(rejoin, err)
	}
}

func TestMySQLSettlementCapitalJoin(t *testing.T) {
	for _, due := range []bool{false, true} {
		t.Run(fmt.Sprintf("due-%t", due), func(t *testing.T) {
			f := mistFixture(t)
			a := governanceTarget(f)
			ctx, db := t.Context(), f.s.DB
			settlementResidence(t, f, a)
			cell := settlementCells(t, f, a)[0]
			r := startSettlement(t, f, a, cell)
			exec(t, db, `UPDATE map_tile SET can_found_city=(x=? AND y=?) OR (? AND x=66 AND y=64)
 WHERE world_id=?`, cell.X, cell.Y, due, f.world)
			if due {
				f.clock.Store(r.Arrival.Unix())
			}
			newcomer := addMarchCity(t, f, "new-entrant")
			f.clock.Store(r.Arrival.Unix())
			wake := settlementWake(t, f, a, r.ID, settlementArrivalEvent)
			if err := f.s.HandleWake(ctx, wake); err != nil {
				t.Fatal(err)
			}
			v, err := f.s.Settlement(ctx, a)
			if err != nil {
				t.Fatal(err)
			}
			if due {
				if v.Expedition.Status != 2 || scalar(t, db, "SELECT COUNT(*) FROM city WHERE id=? AND tile_id=(SELECT tile_id FROM mist_settlement WHERE id=?)", newcomer.City, r.ID) != 0 {
					t.Fatal("automatic founding took a due target", v.Expedition)
				}
			} else {
				if v.Expedition.Status != 1 || scalar(t, db, "SELECT COUNT(*) FROM city WHERE id=? AND tile_id=(SELECT tile_id FROM mist_settlement WHERE id=?)", newcomer.City, r.ID) != 1 {
					t.Fatal("outbound trip reserved the land", v.Expedition)
				}
			}
		})
	}
}

func TestMySQLSettlementIndependentCities(t *testing.T) {
	f, home := trainingFixture(t)
	b, c := addMarchCity(t, f, "branch-enemy-one"), addMarchCity(t, f, "branch-enemy-two")
	ctx, db := t.Context(), f.s.DB
	exec(t, db, "UPDATE game_world SET march_enabled=1,attack_limit=1,scout_limit=1 WHERE id=?", f.world)
	f.clock.Add(24 * 3600)
	settlementResidence(t, f, home)
	r := startSettlement(t, f, home, settlementCells(t, f, home)[0])
	f.clock.Store(r.Arrival.Unix())
	if err := f.s.HandleWake(ctx, settlementWake(t, f, home, r.ID, settlementArrivalEvent)); err != nil {
		t.Fatal(err)
	}
	v, err := f.s.Settlement(ctx, home)
	if err != nil || v.Expedition.NewCity == 0 {
		t.Fatal(v, err)
	}
	branch := home
	branch.City = v.Expedition.NewCity
	if _, err = f.s.Exploration(ctx, branch); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = f.s.ChangeAlliance(ctx, branch, AllianceCommand{Action: "create", Peer: b.City, Name: "branch", Tag: "branch", Request: "branch-create"}); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if teams, err := f.s.Reinforcements(ctx, branch); err != nil || len(teams) != 0 {
		t.Fatal(teams, err)
	}
	for _, city := range []TrainingTarget{home, branch} {
		for _, site := range []struct {
			code string
			slot int
		}{{"rally", 30}, {"barracks", 19}} {
			exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,?,1
 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code=?`, city.City, site.slot, f.world, site.code)
		}
		rebuildAidCity(t, f, city.City)
	}
	for _, choice := range []struct {
		city      TrainingTarget
		mode, key string
	}{{home, models.GovernanceCommerce, "home-mode"}, {branch, models.GovernanceMilitary, "branch-mode"}} {
		if _, err = f.s.SwitchGovernance(ctx, choice.city, freeGovernance(choice.key, choice.mode, 0)); err != nil {
			t.Fatal(err)
		}
	}
	aOrder := trainingBuild(t, f, home, SiteCommand{1, "wood", 1})
	bOrder, err := f.s.Build(ctx, branch.World, branch.Player, branch.City, SiteCommand{1, "wood", 1}, "branch-field")
	if err != nil {
		t.Fatal(err)
	}
	_, aTrain := orderTroops(t, f, home, "obs_shield", "home-batch", 3)
	_, bTrain := orderTroops(t, f, branch, "obs_shield", "branch-batch", 3)
	if aOrder.ID == bOrder.ID || aTrain.Order.ID == bTrain.Order.ID || !aOrder.StartAt.Equal(bOrder.StartAt) ||
		!aTrain.Order.Start.Equal(bTrain.Order.Start) || !bTrain.Order.Finish.Before(aTrain.Order.Finish) {
		t.Fatal("construction or training was shared", aOrder, bOrder, aTrain, bTrain)
	}
	f.clock.Store(aTrain.Order.Finish.Unix())
	if bOrder.FinishAt.After(f.s.now()) {
		f.clock.Store(bOrder.FinishAt.Unix())
	}
	if aOrder.FinishAt.After(f.s.now()) {
		f.clock.Store(aOrder.FinishAt.Unix())
	}
	if err = f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	al := createAlliance(t, f, b, home, "branch-ally")
	toC := marchSelectionFor(t, f, c.City, 1)
	toB := marchSelectionFor(t, f, b.City, 1)
	attackA, _ := hcSend(t, f, MarchTarget(home), c.City, 1, "home-raid")
	if _, err = f.s.MarchPreview(ctx, MarchTarget(home), toB); !errors.Is(err, ErrMarchFull) {
		t.Fatal(err)
	}
	if _, err = f.s.MarchPreview(ctx, MarchTarget(branch), toC); !errors.Is(err, ErrMarchPending) {
		t.Fatal(err)
	}
	attackB, _ := hcSend(t, f, MarchTarget(branch), b.City, 1, "branch-raid")
	if _, err = f.s.ChangeAlliance(ctx, home, acceptAllianceCmd(al, b)); !errors.Is(err, ErrConflict) {
		t.Fatal("accepted alliance while the branch attacked the inviter", err)
	}
	f.clock.Store(max(attackA.Preview.ExpectedReturn.Unix(), attackB.Preview.ExpectedReturn.Unix()))
	// Returns are inserted by the preceding arrival scan.
	for range 2 {
		if err = f.s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, target := range []struct {
		city  TrainingTarget
		mode  string
		march int64
	}{
		{home, models.GovernanceCommerce, attackA.MarchID}, {branch, models.GovernanceMilitary, attackB.MarchID},
	} {
		city, err := f.s.City(ctx, target.city.World, target.city.Player, target.city.City)
		if err != nil || city.Governance.Mode != target.mode || city.ActiveTraining != nil || len(city.Garrison) != 1 || city.Garrison[0].Quantity != 3 {
			t.Fatal(city, err)
		}
		page, err := f.s.Reports(ctx, MarchTarget(target.city), FeedQuery{Limit: 10})
		if err != nil || len(page.Items) != 1 || page.Items[0].MarchID != target.march {
			t.Fatal(page, err)
		}
	}
	if _, err = f.s.ChangeAlliance(ctx, home, acceptAllianceCmd(al, b)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.MarchPreview(ctx, MarchTarget(branch), toB); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func TestMySQLSettlementRace(t *testing.T) {
	for _, sameSecond := range []bool{false, true} {
		t.Run(fmt.Sprintf("same-second-%t", sameSecond), func(t *testing.T) {
			f := mistFixture(t)
			a, b := governanceTarget(f), addMarchCity(t, f, "settlement-rival")
			ctx, db := t.Context(), f.s.DB
			exec(t, db, `UPDATE map_tile SET can_found_city=1,resource_bonus=JSON_OBJECT('kind','meadow')
 WHERE world_id=? AND x BETWEEN 54 AND 64 AND y BETWEEN 60 AND 66`, f.world)
			settlementResidence(t, f, a)
			settlementResidence(t, f, b)
			var cell MapCell
			var qa, qb SettlementQuote
			for _, p := range settlementCells(t, f, a) {
				first, err := f.s.PreviewSettlement(ctx, a, p.X, p.Y)
				if err != nil {
					t.Fatal(err)
				}
				second, err := f.s.PreviewSettlement(ctx, b, p.X, p.Y)
				if err == nil {
					cell, qa, qb = p, first, second
					break
				}
			}
			if !cell.Foundable {
				t.Fatal("no common site")
			}
			if qa.Arrival.Before(qb.Arrival) {
				a, b, qa, qb = b, a, qb, qa
			}
			r1 := startSettlement(t, f, a, cell)
			delay := qa.Arrival.Sub(qb.Arrival)
			if !sameSecond {
				delay += time.Second
			}
			f.clock.Add(int64(delay / time.Second))
			r2 := startSettlement(t, f, b, cell)
			first := settlementWake(t, f, a, r1.ID, settlementArrivalEvent)
			second := settlementWake(t, f, b, r2.ID, settlementArrivalEvent)
			f.clock.Store(r2.Arrival.Unix())
			exec(t, db, "UPDATE world_event SET retry_after=? WHERE id=?", r2.Arrival.Add(time.Second), first.Event)
			if err := f.s.HandleWake(ctx, second); !errors.Is(err, ErrBacklog) {
				t.Fatal(err)
			}
			if err := f.s.HandleWake(ctx, first); !errors.Is(err, ErrBlocked) {
				t.Fatal(err)
			}
			f.clock.Add(1)
			exec(t, db, `CREATE TRIGGER settlement_fault BEFORE INSERT ON city_mist_stock FOR EACH ROW
 SIGNAL SQLSTATE '40001' SET MYSQL_ERRNO=1213,MESSAGE_TEXT='rollback founding'`)
			err := f.s.HandleWake(ctx, first)
			exec(t, db, "DROP TRIGGER settlement_fault")
			if !Transient(err) || scalar(t, db, "SELECT COUNT(*) FROM city WHERE NOT is_capital AND world_id=?", f.world) != 0 {
				t.Fatal("failed founding left a city", err)
			}
			restarted := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
			for _, wake := range []Wake{first, first, second, second} {
				if err := restarted.HandleWake(ctx, wake); err != nil {
					t.Fatal(err)
				}
			}
			if scalar(t, db, "SELECT COUNT(*) FROM mist_settlement WHERE id=? AND status=2", r1.ID) != 1 ||
				scalar(t, db, "SELECT COUNT(*) FROM mist_settlement WHERE id=? AND status=1", r2.ID) != 1 ||
				scalar(t, db, "SELECT COUNT(*) FROM city WHERE NOT is_capital AND world_id=?", f.world) != 1 {
				t.Fatal("wrong winner")
			}
			if _, err := restarted.StartSettlement(ctx, b, "before-return", cell.X, cell.Y); !errors.Is(err, ErrConflict) {
				t.Fatal(err)
			}
			f.clock.Store(r2.Return.Unix())
			exec(t, db, "UPDATE city_mist_stock SET wood=warehouse_capacity-?,wood_carry=0,settled_at=? WHERE city_id=?", 120*models.Unit, r2.Return, b.City)
			returnWake := settlementWake(t, f, b, r2.ID, settlementReturnEvent)
			exec(t, db, `CREATE TRIGGER settlement_fault BEFORE UPDATE ON mist_settlement FOR EACH ROW
 SIGNAL SQLSTATE '40001' SET MYSQL_ERRNO=1213,MESSAGE_TEXT='rollback refund'`)
			err = restarted.HandleWake(ctx, returnWake)
			exec(t, db, "DROP TRIGGER settlement_fault")
			if !Transient(err) || scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE source_type=2 AND source_id=?", returnWake.Event) != 0 {
				t.Fatal("failed return credited twice", err)
			}
			for range 2 {
				restarted = &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
				if err := restarted.HandleWake(ctx, returnWake); err != nil {
					t.Fatal(err)
				}
			}
			v, err := restarted.Settlement(ctx, b)
			if err != nil || v.Expedition.Status != 3 || v.Expedition.Result.Received.Wood != 120*models.Unit ||
				v.Expedition.Result.Overflow.Wood != 180*models.Unit || v.Expedition.Result.Received.Crop != 300*models.Unit {
				t.Fatal(v.Expedition, err)
			}
			retry := settlementCells(t, f, b)[0]
			if _, err := restarted.StartSettlement(ctx, b, "new-site", retry.X, retry.Y); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func settlementCells(t *testing.T, f *fixture, home TrainingTarget) []MapCell {
	t.Helper()
	guide, err := f.s.MistGuide(t.Context(), home.World, home.Player, home.City)
	if err != nil {
		t.Fatal(err)
	}
	var cells []MapCell
	for _, tile := range guide.Cells {
		if tile.Foundable {
			cells = append(cells, tile)
		}
	}
	if len(cells) == 0 {
		t.Fatal("capital has no test settlement candidate")
	}
	return cells
}

func TestMySQLSettlementDeparture(t *testing.T) {
	f := mistFixture(t)
	home := TrainingTarget{f.world, f.player, f.joined.CityID}
	ctx, db := t.Context(), f.s.DB
	cells := settlementCells(t, f, home)
	if _, err := f.s.PreviewSettlement(ctx, home, cells[0].X, cells[0].Y); !errors.Is(err, ErrPrerequisite) {
		t.Fatal(err)
	}
	settlementResidence(t, f, home)
	x, y := cells[0].X, cells[0].Y
	exec(t, db, "UPDATE city_mist_stock SET wood=? WHERE city_id=?", 299*models.Unit, home.City)
	if _, err := f.s.StartSettlement(ctx, home, "poor", x, y); !errors.Is(err, ErrFunds) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE city_mist_stock SET wood=? WHERE city_id=?", 750*models.Unit, home.City)
	exec(t, db, "UPDATE map_tile SET can_found_city=0 WHERE world_id=? AND x=? AND y=?", home.World, x, y)
	if _, err := f.s.StartSettlement(ctx, home, "bad-site", x, y); !errors.Is(err, ErrSite) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE map_tile SET can_found_city=1 WHERE world_id=? AND x=? AND y=?", home.World, x, y)
	q, err := f.s.PreviewSettlement(ctx, home, x, y)
	if err != nil || q.Cost != settlementSupplies() || q.BalanceAfter.Wood != 450*models.Unit {
		t.Fatal(q, err)
	}
	for _, tc := range []struct {
		name   string
		target TrainingTarget
		x, y   int
		want   error
	}{
		{"outside", home, 0, 0, ErrSite},
		{"foreign", TrainingTarget{f.world, home.Player + 1000, home.City}, x, y, ErrForbidden},
		{"world", TrainingTarget{f.world + 1000, home.Player, home.City}, x, y, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := f.s.StartSettlement(t.Context(), tc.target, "invalid", tc.x, tc.y); !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
	exec(t, db, "UPDATE game_world SET end_at=? WHERE id=?", q.Arrival, f.world)
	if _, err := f.s.StartSettlement(ctx, home, "late", x, y); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE game_world SET end_at=NULL WHERE id=?", f.world)
	var receipts [2]SettlementExpedition
	var errs [2]error
	var wg sync.WaitGroup
	for i, key := range []string{"found-a", "found-b"} {
		wg.Go(func() { receipts[i], errs[i] = f.s.StartSettlement(ctx, home, key, x, y) })
	}
	wg.Wait()
	winner := 0
	if errs[0] != nil {
		winner = 1
	}
	if errs[winner] != nil || !errors.Is(errs[1-winner], ErrConflict) {
		t.Fatal(receipts, errs)
	}
	key := []string{"found-a", "found-b"}[winner]
	r, err := f.s.StartSettlement(ctx, home, key, x, y)
	if err != nil || r != receipts[winner] || scalar(t, db, "SELECT COUNT(*) FROM mist_settlement") != 1 ||
		scalar(t, db, "SELECT wood FROM city_mist_stock WHERE city_id=?", home.City) != q.BalanceAfter.Wood ||
		scalar(t, db, "SELECT COUNT(*) FROM army_march") != 0 {
		t.Fatal(r, err)
	}
	if _, err := f.s.StartSettlement(ctx, home, key, x+1, y); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	view, err := f.s.Settlement(ctx, home)
	if err != nil || view.Expedition == nil || *view.Expedition != r {
		t.Fatal(view, err)
	}
}

func restoreMistV24(t *testing.T, f *fixture) {
	t.Helper()
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM schema_migration WHERE version=25") == 0 {
		return
	}
	exec(t, f.s.DB, "DROP TABLE mist_settlement")
	exec(t, f.s.DB, `ALTER TABLE world_event DROP CHECK ck_event_type,DROP CHECK ck_event_priority,DROP CHECK ck_event_peer,
 ADD CONSTRAINT ck_event_type CHECK ((subject_type=1 AND event_type IN (1,2)) OR (subject_type=2 AND event_type IN (3,4,5))
 OR (subject_type=3 AND event_type=6)),
 ADD CONSTRAINT ck_event_priority CHECK ((event_type=1 AND priority=10) OR (event_type=2 AND priority=20)
 OR (event_type IN (4,6) AND priority=30) OR (event_type IN (3,5) AND priority=40)),
 ADD CONSTRAINT ck_event_peer CHECK ((event_type IN (3,6) AND city_id>0 AND peer_city_id>0 AND city_id<>peer_city_id)
 OR (event_type=5 AND city_id>0 AND peer_city_id=0) OR (event_type NOT IN (3,5,6) AND peer_city_id=0))`)
	exec(t, f.s.DB, "DELETE FROM schema_migration WHERE version=25")
}

func TestMySQLSettlementMigration(t *testing.T) {
	a := prepareAid(t)
	a.clock.Store(a.s.now().Add(24 * time.Hour).Unix())
	r := a.send(t, 3)
	want := a.city(t)
	restoreMistV24(t, a.fixture)
	for range 2 {
		if err := settings.MigrateMist(t.Context(), a.s.DB, "../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	if got := a.city(t); !reflect.DeepEqual(got, want) ||
		scalar(t, a.s.DB, "SELECT COUNT(*) FROM world_event WHERE event_type=6 AND subject_id=? AND status=0", r.ID) != 1 {
		t.Fatal("upgrade changed the saved capital or reinforcement event")
	}
}
