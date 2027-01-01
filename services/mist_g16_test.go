package services

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/settings"
)

type g16Version29FS struct{ fs.FS }

func (src g16Version29FS) Open(name string) (fs.File, error) {
	if name == "000030_mist_operations.up.sql" {
		return nil, fs.ErrNotExist
	}
	return src.FS.Open(name)
}

func TestMySQLG16Upgrade(t *testing.T) {
	ctx := t.Context()
	source := os.DirFS("../migrations")
	base := mistFixtureWithMigrations(t, func(db *sql.DB) error {
		err := settings.MigrateFS(ctx, db, g16Version29FS{source})
		if errors.Is(err, fs.ErrNotExist) {
			_, err = db.Exec(emptyTransferView)
		}
		return err
	})
	f := prepareAidCities(t, base, governanceTarget(base))
	db := f.s.DB
	if n := scalar(t, db, "SELECT MAX(version) FROM schema_migration"); n != 29 {
		t.Fatal(n)
	}
	f.clock.Add(24 * 3600)
	cmd, quote := f.quote(t, f.a, 2)
	row, err := db.Exec(`INSERT INTO city_reinforcement(world_id,alliance_id,source_city_id,target_city_id,source_member_id,target_member_id,
 troop_type_id,upkeep,initial_quantity,quantity,departure_at,arrival_at,leave_at,return_at)
 SELECT a.world_id,?,a.id,b.id,a.world_player_id,b.world_player_id,t.id,t.upkeep_crop_per_hour,2,2,?,?,?,?
 FROM city a JOIN city b ON b.world_id=a.world_id JOIN city_troop g ON g.city_id=a.id JOIN cfg_troop t ON t.id=g.troop_type_id
 WHERE a.id=? AND b.id=? AND t.code='obs_shield'`, cmd.Alliance, time.Unix(f.clock.Load(), 0).UTC(), quote.Arrival, quote.Leave, quote.Return, f.a.City, f.b.City)
	if err != nil {
		t.Fatal(err)
	}
	team, err := row.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE city_troop SET quantity=quantity-2 WHERE city_id=?", f.a.City)
	exec(t, db, `INSERT INTO world_event(world_id,city_id,peer_city_id,event_type,subject_type,subject_id,due_at,priority)
 VALUES(?,?,?,6,3,?,?,30)`, f.world, f.a.City, f.b.City, team, quote.Return)
	rebuildAidCity(t, f.fixture, f.a.City)
	rebuildAidCity(t, f.fixture, f.b.City)
	attack, wake := hcSend(t, base, MarchTarget(f.c), f.b.City, 5, "g16-legacy-march")
	exec(t, db, "DROP VIEW mist_troop_transfer")
	if err := settings.MigrateFS(ctx, db, source); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT MAX(version) FROM schema_migration"); n != settings.SchemaVersion {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT target_occupation_report_id IS NULL FROM city_reinforcement WHERE id=?", team); n != 1 {
		t.Fatal(n)
	}
	f.advance(t, attack.Preview.Arrival, wake)
	f.clock.Store(max(attack.Preview.ExpectedReturn.Unix(), quote.Return.Unix()))
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, db, "SELECT settled_at IS NOT NULL FROM city_reinforcement WHERE id=?", team); n != 1 {
		t.Fatal(n)
	}
	if n := scalar(t, db, "SELECT status FROM army_march WHERE id=?", attack.MarchID); n != 2 {
		t.Fatal(n)
	}
}

func TestMySQLG16Operation(t *testing.T) {
	f, from, _ := g15CampFixture(t)
	a := TrainingTarget(from)
	b := addMarchCity(t, f, "g16-partner")
	c := addMarchCity(t, f, "g16-defender")
	ctx := t.Context()
	team := createAlliance(t, f, a, b, "g16")
	if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(team, a)); err != nil {
		t.Fatal(err)
	}
	f.clock.Add(24 * 3600)
	now := time.Unix(f.clock.Load(), 0).UTC()
	sel := marchSelectionFor(t, f, c.City, 0)
	sel.Code = ""
	sel.Troops = []MarchTroopSelection{{"obs_shield", 6}, {"obs_light_cav", 2}}
	target, err := f.s.OperationTarget(ctx, a, sel.X, sel.Y)
	if err != nil || target.City != c.City {
		t.Fatal(target, err)
	}
	view, err := f.s.Operations(ctx, a)
	if err != nil || view.Alliance != team.Alliance || view.Partner == 0 {
		t.Fatal(view, err)
	}
	cmd := OperationCommand{Request: "g16-operation", Action: "create", Alliance: team.Alliance, Partner: view.Partner,
		Target: target.City, Version: target.Version, OwnMode: "attack", PartnerMode: "attack", OwnArrival: now.Add(3 * time.Hour), PartnerArrival: now.Add(4 * time.Hour)}
	plan, err := f.s.ChangeOperation(ctx, a, cmd)
	if err != nil || plan.ID == 0 {
		t.Fatal(plan, err)
	}
	replay, err := f.s.ChangeOperation(ctx, a, cmd)
	if err != nil || !reflect.DeepEqual(plan, replay) {
		t.Fatal(replay, err)
	}
	other, err := f.s.Operations(ctx, b)
	if err != nil || len(other.Plans) != 1 || len(other.Plans[0].Waves) != 2 {
		t.Fatal(other, err)
	}
	outside, err := f.s.Operations(ctx, c)
	if err != nil || len(outside.Plans) != 0 {
		t.Fatal(outside, err)
	}
	if _, err = f.s.OperationTarget(ctx, c, sel.X, sel.Y); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}

	cmd.Request, cmd.OwnArrival = "g16-missed", now.Add(time.Second)
	missed, err := f.s.ChangeOperation(ctx, a, cmd)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Add(1)
	sel.Plan = missed.ID
	if _, err = f.s.MarchPreview(ctx, from, sel); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	sel.Plan = plan.ID
	events := scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event")
	q, err := f.s.MarchPreview(ctx, from, sel)
	if err != nil || q.PlannedArrival == nil || q.Quantity != 8 {
		t.Fatal(q, err)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event"); n != events {
		t.Fatal(n, events)
	}
	send := MarchCommand{MarchSelection: sel, Target: c.City, Request: "g16-team", Version: q.Version}
	exec(t, f.s.DB, `CREATE TRIGGER g16_bind_error BEFORE UPDATE ON mist_operation_wave
 FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fixture bind failure'`)
	if _, err = g15Submit(t, f, from, send); err == nil {
		t.Fatal("expected rollback")
	}
	exec(t, f.s.DB, "DROP TRIGGER g16_bind_error")
	if n := scalar(t, f.s.DB, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", a.City); n != 10 {
		t.Fatal(n)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event"); n != events {
		t.Fatal(n, events)
	}
	receipt, err := g15Submit(t, f, from, send)
	if err != nil || receipt.MarchID == 0 {
		t.Fatal(receipt, err)
	}
	cancel := OperationCommand{Request: "g16-cancel", Action: "cancel", Plan: plan.ID, Alliance: team.Alliance}
	if _, err = f.s.ChangeOperation(ctx, b, cancel); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = f.s.ChangeOperation(ctx, a, cancel); err != nil {
		t.Fatal(err)
	}
	same, err := g15Submit(t, f, from, send)
	if err != nil || !reflect.DeepEqual(receipt, same) {
		t.Fatal(same, err)
	}
	send.Quantity++
	if _, err = f.s.March(ctx, from, send); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	send.Quantity = 0
	send.Troops[0].Quantity--
	if _, err = f.s.March(ctx, from, send); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM mist_operation_wave WHERE plan_id=? AND march_id IS NOT NULL", plan.ID); n != 1 {
		t.Fatal(n)
	}
	if _, err = f.s.ChangeAlliance(ctx, b, AllianceCommand{Request: "g16-leave", Action: "leave", Alliance: team.Alliance, Peer: a.City}); err != nil {
		t.Fatal(err)
	}
	view, err = f.s.Operations(ctx, a)
	if err != nil || len(view.Plans) != 0 {
		t.Fatal(view, err)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM mist_operation_plan WHERE membership_ended_at IS NOT NULL"); n != 2 {
		t.Fatal(n)
	}
	if n := scalar(t, f.s.DB, "SELECT COUNT(*) FROM world_event WHERE event_type=3 AND subject_id=? AND status=0", receipt.MarchID); n != 1 {
		t.Fatal(n)
	}
}
func g16Found(t *testing.T, f *fixture, home TrainingTarget) TrainingTarget {
	t.Helper()
	trip := startSettlement(t, f, home, settlementCells(t, f, home)[0])
	f.clock.Store(trip.Arrival.Unix())
	if err := f.s.HandleWake(t.Context(), settlementWake(t, f, home, trip.ID, settlementArrivalEvent)); err != nil {
		t.Fatal(err)
	}
	home.City = scalar(t, f.s.DB, "SELECT new_city_id FROM mist_settlement WHERE id=?", trip.ID)
	return home
}

func g16Roster(t *testing.T, f *fixture, city TrainingTarget, inf, cav int) {
	t.Helper()
	exec(t, f.s.DB, `INSERT INTO city_building(city_id,building_type_id,slot_no,level)
 SELECT ?,b.id,30,1 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id
 WHERE w.id=? AND b.code='rally' ON DUPLICATE KEY UPDATE level=1`, city.City, f.world)
	exec(t, f.s.DB, "DELETE FROM city_troop WHERE city_id=?", city.City)
	for _, troop := range []struct {
		code string
		n    int
	}{{"obs_shield", inf}, {"obs_light_cav", cav}} {
		if troop.n > 0 {
			exec(t, f.s.DB, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,?
 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code=?`, city.City, troop.n, f.world, troop.code)
		}
	}
	rebuildAidCity(t, f, city.City)
}

func g16Attack(t *testing.T, f *fixture, from TrainingTarget, sel MarchSelection, request string) (MarchReceipt, Wake) {
	t.Helper()
	q, err := f.s.MarchPreview(t.Context(), MarchTarget(from), sel)
	if err != nil {
		t.Fatal(err)
	}
	march, err := f.s.March(t.Context(), MarchTarget(from), MarchCommand{MarchSelection: sel, Target: q.Target, Request: request, Version: q.Version})
	if err != nil {
		t.Fatal(err)
	}
	return march, hcEvent(t, f, march.MarchID, 3)
}

func TestMySQLG16TwoWaves(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		gap       int64
		reverse   bool
		defenders int
	}{
		{"planned-minute", 60, false, 8}, {"same-second-reversed-wake", 0, false, 8}, {"siege-first-withdraw", 0, true, 3},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			f, homes := seasonFixture(t)
			a, b, c := homes[0], homes[1], homes[2]
			ctx, db := t.Context(), f.s.DB
			team := createAlliance(t, f, a, b, "g16ab")
			if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(team, a)); err != nil {
				t.Fatal(err)
			}
			createAlliance(t, f, c, homes[3], "g16cd")
			f.clock.Add(24 * 3600)
			g16Found(t, f, a)
			fort := g16Found(t, f, c)
			f.clock.Add(7200)
			for _, spot := range []struct {
				city TrainingTarget
				x, y int
			}{{a, 58, 60}, {b, 62, 60}, {fort, 60, 60}} {
				exec(t, db, "UPDATE map_tile SET can_found_city=1 WHERE world_id=? AND x=? AND y=?", f.world, spot.x, spot.y)
				exec(t, db, "UPDATE city SET tile_id=(SELECT id FROM map_tile WHERE world_id=? AND x=? AND y=?) WHERE id=?", f.world, spot.x, spot.y, spot.city.City)
			}
			exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
			g16Roster(t, f, a, 6, 2)
			g16Roster(t, f, b, 4, 2)
			g16Roster(t, f, fort, scenario.defenders, 0)
			sel := marchSelectionFor(t, f, fort.City, 0)
			sel.Code = ""
			sel.Troops = []MarchTroopSelection{{"obs_shield", 6}, {"obs_light_cav", 2}}
			siege := sel
			siege.Mode = modeSiege
			siege.Troops = []MarchTroopSelection{{"obs_shield", 4}, {"obs_light_cav", 2}}
			qa, err := f.s.MarchPreview(ctx, MarchTarget(a), sel)
			if err != nil {
				t.Fatal(err)
			}
			qb, err := f.s.MarchPreview(ctx, MarchTarget(b), siege)
			if err != nil {
				t.Fatal(err)
			}
			arrival := f.clock.Load() + max(qa.Seconds, qb.Seconds) + 60
			dest, err := f.s.OperationTarget(ctx, a, sel.X, sel.Y)
			if err != nil || !dest.Siege {
				t.Fatal(dest, err)
			}
			view, err := f.s.Operations(ctx, a)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := f.s.ChangeOperation(ctx, a, OperationCommand{Request: "g16-plan", Action: "create", Alliance: team.Alliance, Partner: view.Partner,
				Target: dest.City, Version: dest.Version, OwnMode: modeAttack, PartnerMode: modeSiege,
				OwnArrival: time.Unix(arrival, 0), PartnerArrival: time.Unix(arrival+scenario.gap, 0)})
			if err != nil {
				t.Fatal(err)
			}
			sel.Plan, siege.Plan = plan.ID, plan.ID
			var ma, mb MarchReceipt
			var wa, wb Wake
			departA, departB := arrival-qa.Seconds, arrival+scenario.gap-qb.Seconds
			if scenario.gap == 0 && departA != departB {
				t.Fatalf("fixture routes differ: %d %d", departA, departB)
			}
			departFirst := func() { f.clock.Store(departA); ma, wa = g16Attack(t, f, a, sel, "g16-a") }
			departSecond := func() { f.clock.Store(departB); mb, wb = g16Attack(t, f, b, siege, "g16-b") }
			if departB < departA || departA == departB && scenario.reverse {
				departSecond()
				departFirst()
			} else {
				departFirst()
				departSecond()
			}
			if scenario.gap == 0 {
				f.clock.Store(arrival)
				late := wb
				if scenario.reverse {
					late = wa
				}
				if err = f.s.HandleWake(ctx, late); err != nil {
					t.Fatal(err)
				}
			} else {
				f.clock.Store(arrival)
				if err = f.s.HandleWake(ctx, wa); err != nil {
					t.Fatal(err)
				}
				if n := scalar(t, db, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", fort.City); n != 3 {
					t.Fatal(n)
				}
			}
			f.clock.Store(arrival + scenario.gap)
			for _, wake := range []Wake{wa, wb, wb} {
				if err = f.s.HandleWake(ctx, wake); err != nil {
					t.Fatal(err)
				}
			}
			if n := scalar(t, db, "SELECT occupation_report_id FROM city WHERE id=?", fort.City); n == 0 {
				t.Fatal(n)
			}
			if scenario.reverse {
				if n := scalar(t, db, "SELECT COUNT(*) FROM army_march WHERE id=? AND no_battle_reason='target_occupied'", ma.MarchID); n != 1 {
					t.Fatal(n)
				}
				return
			}
			f.clock.Store(max(ma.Preview.ExpectedReturn.Unix(), mb.Preview.ExpectedReturn.Unix()))
			if err = f.s.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			for _, p := range []struct {
				home    TrainingTarget
				reports int
			}{{a, 1}, {b, 1}, {c, 2}} {
				page, err := f.s.Reports(ctx, MarchTarget(p.home), FeedQuery{Limit: 10})
				if err != nil || len(page.Items) != p.reports {
					t.Fatal(page, err)
				}
			}
			if n := scalar(t, db, "SELECT COUNT(*) FROM battle_notification"); n != 4 {
				t.Fatal(n)
			}
			if n := scalar(t, db, "SELECT COUNT(*) FROM city_troop WHERE city_id=? AND quantity=1", b.City); n != 2 {
				t.Fatal(n)
			}
			final, err := f.s.Operations(ctx, a)
			if err != nil || len(final.Plans) != 1 {
				t.Fatal(final, err)
			}
			waves := final.Plans[0].Waves
			if len(waves) != 2 || waves[0].Loss != 8 || waves[0].Report == 0 || !waves[1].Occupied || waves[1].Loss != 4 || waves[1].Report != 0 {
				t.Fatal(waves)
			}
			if n := scalar(t, db, "SELECT COUNT(*) FROM mist_strategic_city WHERE city_id=? AND beneficiary_alliance_id=? AND settled_at=?", fort.City, team.Alliance, mb.Preview.Arrival); n != 1 {
				t.Fatal(n)
			}
		})
	}
}
func TestMySQLG16StrategicAid(t *testing.T) {
	for _, mode := range []string{"defense-recall", "lost-in-transit", "lost-while-stationed"} {
		t.Run(mode, func(t *testing.T) {
			f, homes := seasonFixture(t)
			a, b, c := homes[0], homes[1], homes[2]
			ctx, db := t.Context(), f.s.DB
			ab := createAlliance(t, f, a, b, "g16aid")
			if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(ab, a)); err != nil {
				t.Fatal(err)
			}
			f.clock.Add(24 * 3600)
			g16Found(t, f, a)
			fort := g16Found(t, f, b)
			f.clock.Add(7200)
			exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
			for _, spot := range []struct {
				home TrainingTarget
				x, y int
			}{{a, 56, 60}, {c, 60, 58}, {fort, 60, 60}} {
				exec(t, db, "UPDATE map_tile SET can_found_city=1 WHERE world_id=? AND x=? AND y=?", f.world, spot.x, spot.y)
				exec(t, db, "UPDATE city SET tile_id=(SELECT id FROM map_tile WHERE world_id=? AND x=? AND y=?) WHERE id=?", f.world, spot.x, spot.y, spot.home.City)
			}
			g16Roster(t, f, a, 4, 0)
			g16Roster(t, f, fort, 2, 0)
			enemy := 4
			if mode == "lost-while-stationed" {
				enemy = 10
			}
			exec(t, db, "UPDATE city_building SET level=5 WHERE city_id=? AND slot_no=2", c.City)
			g16Roster(t, f, c, enemy, 2)
			cmd := ReinforcementCommand{Request: "g16-aid", Action: "send", Alliance: ab.Alliance, Peer: fort.City, Code: "obs_shield", Quantity: 4}
			q, err := f.s.PreviewReinforcement(ctx, a, cmd)
			if err != nil || q.Seconds != 2400 {
				t.Fatal(q, err)
			}
			capital := cmd
			capital.Peer, capital.Request = b.City, "g16-capital"
			cq, err := f.s.PreviewReinforcement(ctx, a, capital)
			if err != nil {
				t.Fatal(err)
			}
			cmd.Quote, capital.Quote = q.Version, cq.Version
			team, err := f.s.ChangeReinforcement(ctx, a, cmd)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.s.ChangeReinforcement(ctx, a, capital); !errors.Is(err, ErrConflict) {
				t.Fatal(err)
			}
			if _, err = f.s.ChangeAlliance(ctx, b, AllianceCommand{Request: "g16-aid-leave", Action: "leave", Alliance: ab.Alliance, Peer: a.City}); !errors.Is(err, ErrConflict) {
				t.Fatal(err)
			}
			if mode != "lost-in-transit" {
				f.clock.Store(team.Arrival.Unix())
			}
			sel := marchSelectionFor(t, f, fort.City, 0)
			sel.Code, sel.Mode = "", modeSiege
			sel.Troops = []MarchTroopSelection{{"obs_shield", int64(enemy)}, {"obs_light_cav", 2}}
			siege, wake := g16Attack(t, f, c, sel, "g16-counter")
			f.clock.Store(siege.Preview.Arrival.Unix())
			if err = f.s.HandleWake(ctx, wake); err != nil {
				t.Fatal(err)
			}
			if mode == "defense-recall" {
				if n := scalar(t, db, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", fort.City); n != 1 {
					t.Fatal(n)
				}
				if n := scalar(t, db, "SELECT reinforcement_id FROM battle_report WHERE march_id=?", siege.MarchID); n != team.ID {
					t.Fatal(n)
				}
				if n := scalar(t, db, "SELECT quantity FROM city_reinforcement WHERE id=?", team.ID); n != 2 {
					t.Fatal(n)
				}
				recall := ReinforcementCommand{Request: "g16-recall", Action: "recall", Alliance: ab.Alliance, Peer: a.City, Team: team.ID}
				team, err = f.s.ChangeReinforcement(ctx, fort, recall)
				if err != nil || team.Status != "returning" {
					t.Fatal(team, err)
				}
			} else {
				if n := scalar(t, db, "SELECT occupation_report_id FROM city WHERE id=?", fort.City); n == 0 {
					t.Fatal(n)
				}
				if newOwner, err := f.s.Reinforcements(ctx, TrainingTarget{World: f.world, City: fort.City, Player: c.Player}); err != nil || len(newOwner) != 0 {
					t.Fatal(newOwner, err)
				}
				current, err := f.s.Reinforcements(ctx, a)
				if err != nil || len(current) != 1 || current[0].Status != "target_occupied" {
					t.Fatal(current, err)
				}
			}
			rate := scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", a.City)
			aidWake := hcEvent(t, f, team.ID, 6)
			f.clock.Store(team.Return.Unix())
			for range 2 {
				if err = f.s.HandleWake(ctx, aidWake); err != nil {
					t.Fatal(err)
				}
			}
			var want int64
			switch mode {
			case "defense-recall":
				want = 2
			case "lost-in-transit":
				want = 4
			}
			if n := scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", a.City); n != want {
				t.Fatal(n, want)
			}
			if n := scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", a.City); n != rate+(4-want)*1000000 {
				t.Fatal(n, rate, want)
			}
			if n := scalar(t, db, "SELECT COUNT(*) FROM city_reinforcement WHERE id=? AND settled_at=return_at AND active_alliance_id IS NULL", team.ID); n != 1 {
				t.Fatal(n)
			}
			if _, err = f.s.ChangeAlliance(ctx, b, AllianceCommand{Request: "g16-aid-leave", Action: "leave", Alliance: ab.Alliance, Peer: a.City}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
