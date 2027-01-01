package services

import (
	"context"

	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

type aidFixture struct {
	*fixture
	a, b, c  TrainingTarget
	alliance int64
}

func prepareAid(t *testing.T) aidFixture {
	t.Helper()
	f, a := trainingFixture(t)
	return prepareAidCities(t, f, a)
}

func prepareAidCities(t *testing.T, f *fixture, a TrainingTarget) aidFixture {
	t.Helper()
	b, c := addMarchCity(t, f, "g10-host"), addMarchCity(t, f, "g10-attacker")
	db := f.s.DB
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
	for _, tc := range []struct {
		city    TrainingTarget
		x, y, n int
	}{{a, 58, 60, 3}, {b, 60, 60, 3}, {c, 60, 58, 5}} {
		id := tc.city.City
		exec(t, db, "UPDATE map_tile SET can_found_city=1 WHERE world_id=? AND x=? AND y=?", f.world, tc.x, tc.y)
		exec(t, db, "UPDATE city SET tile_id=(SELECT id FROM map_tile WHERE world_id=? AND x=? AND y=?) WHERE id=?", f.world, tc.x, tc.y, id)
		exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,30,1
 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='rally' ON DUPLICATE KEY UPDATE level=1`, id, f.world)
		exec(t, db, `INSERT INTO city_building(city_id,building_type_id,slot_no,level) SELECT ?,b.id,19,1
 FROM cfg_building b JOIN game_world w ON w.ruleset_id=b.ruleset_id WHERE w.id=? AND b.code='barracks' ON DUPLICATE KEY UPDATE level=1`, id, f.world)
		exec(t, db, `INSERT INTO city_troop(city_id,troop_type_id,quantity) SELECT ?,t.id,?
 FROM cfg_troop t JOIN game_world w ON w.ruleset_id=t.ruleset_id WHERE w.id=? AND t.code='obs_shield'`, id, tc.n, f.world)
		rebuildAidCity(t, f, id)

	}
	al := createAlliance(t, f, a, b, "g10")
	if _, err := f.s.ChangeAlliance(t.Context(), b, acceptAllianceCmd(al, a)); err != nil {
		t.Fatal(err)
	}
	return aidFixture{f, a, b, c, al.Alliance}
}

func rebuildAidCity(t *testing.T, f *fixture, city int64) {
	t.Helper()
	tx, err := f.s.DB.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	w, err := lockScope(t.Context(), tx, f.world, city)
	if err != nil {
		t.Fatal(err)
	}
	next, err := citystate.Derive(t.Context(), tx, city, w.State.Economy)
	if err != nil {
		t.Fatal(err)
	}
	next.Revision = w.State.Revision
	if err = next.Save(t.Context(), tx, city, true); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func (f aidFixture) cmd(city TrainingTarget, n int64) ReinforcementCommand {
	peer := f.b.City
	if city == f.b {
		peer = f.a.City
	}
	return ReinforcementCommand{Action: "send", Alliance: f.alliance, Peer: peer, Code: "obs_shield", Quantity: n, Request: "send"}
}
func (f aidFixture) quote(t *testing.T, city TrainingTarget, n int64) (ReinforcementCommand, ReinforcementQuote) {
	t.Helper()
	cmd := f.cmd(city, n)
	quote, err := f.s.PreviewReinforcement(t.Context(), city, cmd)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Quote = quote.Version
	return cmd, quote
}
func (f aidFixture) send(t *testing.T, n int64) ReinforcementTeam {
	t.Helper()
	cmd, _ := f.quote(t, f.a, n)
	team, err := f.s.ChangeReinforcement(t.Context(), f.a, cmd)
	if err != nil {
		t.Fatal(err)
	}
	return team
}

func (f aidFixture) stock(t *testing.T, city TrainingTarget) models.City {
	t.Helper()
	out, err := f.s.City(t.Context(), city.World, city.Player, city.City)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func (f aidFixture) attack(t *testing.T, selection MarchSelection, request string) (MarchReceipt, Wake) {
	t.Helper()
	q, err := f.s.MarchPreview(t.Context(), MarchTarget(f.c), selection)
	if err != nil {
		t.Fatal(err)
	}
	m, err := f.s.March(t.Context(), MarchTarget(f.c), MarchCommand{MarchSelection: selection, Target: f.b.City, Request: request, Version: q.Version})
	if err != nil {
		t.Fatal(err)
	}
	return m, Wake{f.world, f.b.City, scalar(t, f.s.DB, "SELECT id FROM world_event WHERE event_type=3 AND subject_id=?", m.MarchID)}
}
func (f aidFixture) advance(t *testing.T, at time.Time, w Wake) {
	t.Helper()
	f.clock.Store(at.Unix())
	if err := f.s.HandleWake(t.Context(), w); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLG10ReinforcementSupply(t *testing.T) {
	f := prepareAid(t)
	db, ctx := f.s.DB, t.Context()
	if _, err := f.s.PreviewReinforcement(ctx, f.a, f.cmd(f.a, 3)); !errors.Is(err, ErrMarchProtected) {
		t.Fatal(err)
	}
	f.clock.Add(24 * 3600)
	if _, err := f.s.PreviewReinforcement(ctx, f.a, f.cmd(f.a, 4)); !errors.Is(err, ErrMarchTroops) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE game_world SET end_at=? WHERE id=?", f.s.Now().Add(time.Hour), f.world)
	if _, err := f.s.PreviewReinforcement(ctx, f.a, f.cmd(f.a, 3)); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE game_world SET end_at=NULL WHERE id=?", f.world)
	ca, q := f.quote(t, f.a, 3)
	cb, _ := f.quote(t, f.b, 3)
	if q.Seconds != 1200 || q.Food != 3*models.Unit || q.Remaining != 0 || q.Return.Sub(q.Arrival) != 8400*time.Second {
		t.Fatal(q)
	}
	beforeA, beforeB := f.stock(t, f.a), f.stock(t, f.b)
	qa, err := f.s.TrainingPreview(ctx, f.a, "obs_shield", 1)
	if err != nil {
		t.Fatal(err)
	}
	var errs [2]error
	var teams [2]ReinforcementTeam
	var wg sync.WaitGroup
	wg.Go(func() { teams[0], errs[0] = f.s.ChangeReinforcement(ctx, f.a, ca) })
	wg.Go(func() { teams[1], errs[1] = f.s.ChangeReinforcement(ctx, f.b, cb) })
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatal(errs)
	}
	source, target := f.a, f.b
	team := teams[0]
	if errs[0] != nil {
		source, target = f.b, f.a
		team = teams[1]
	}
	a, b := f.stock(t, f.a), f.stock(t, f.b)
	if a.Economy.Rate.Crop != beforeA.Economy.Rate.Crop || b.Economy.Rate.Crop != beforeB.Economy.Rate.Crop ||
		a.TroopUpkeep != 3*models.Unit || b.TroopUpkeep != 3*models.Unit {
		t.Fatal(a.Economy.Rate, b.Economy.Rate)
	}
	if len(f.stock(t, source).Garrison) != 0 || len(f.stock(t, target).Garrison) != 1 {
		t.Fatal("incorrect garrison")
	}
	qb, err := f.s.TrainingPreview(ctx, f.a, "obs_shield", 1)
	if err != nil || qa.CropCapacity != qb.CropCapacity || qa.CropNet != qb.CropNet {
		t.Fatal(qa, qb, err)
	}
	rebuildAidCity(t, f.fixture, source.City)
	own, err := f.s.Reinforcements(ctx, source)
	if err != nil || len(own) != 1 || own[0].Food != team.Food || own[0].Quantity != 3 {
		t.Fatal(own, err)
	}
	if _, err = f.s.ChangeAlliance(ctx, f.b, AllianceCommand{Request: "leave-live", Action: "leave", Peer: f.a.City, Alliance: f.alliance}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = f.s.Reinforcements(ctx, TrainingTarget{f.world, f.c.Player, f.a.City}); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
}

func TestMySQLG10ReinforcementSharesTroops(t *testing.T) {
	f := prepareAid(t)
	f.clock.Add(86400)
	ctx := t.Context()
	ca, _ := f.quote(t, f.a, 3)
	sel := marchSelectionFor(t, f.fixture, f.c.City, 3)
	p, err := f.s.MarchPreview(ctx, MarchTarget(f.a), sel)
	if err != nil {
		t.Fatal(err)
	}
	var errs [2]error
	var wg sync.WaitGroup
	wg.Go(func() { _, errs[0] = f.s.ChangeReinforcement(ctx, f.a, ca) })
	wg.Go(func() {
		_, errs[1] = f.s.March(ctx, MarchTarget(f.a), MarchCommand{MarchSelection: sel, Target: f.c.City, Request: "race-attack", Version: p.Version})
	})
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatal(errs)
	}
}

func TestMySQLG10ReinforcementBattle(t *testing.T) {
	for _, tc := range []struct {
		name                                 string
		offset                               time.Duration
		defenders, power, localLoss, aidLoss int64
	}{
		{"before", -time.Second, 3, 126, 3, 0},
		{"arrival", 0, 6, 252, 2, 1},
		{"stationed", time.Minute, 6, 252, 2, 1},
		{"departure", reinforcementStay, 3, 126, 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := prepareAid(t)
			f.clock.Add(86400 + 2)
			var m MarchReceipt
			var w Wake
			var team ReinforcementTeam
			sel := marchSelectionFor(t, f.fixture, f.b.City, 5)
			if tc.offset < 0 {
				m, w = f.attack(t, sel, "g10-attack")
				f.clock.Add(1)
				team = f.send(t, 3)
			} else {
				team = f.send(t, 3)
				f.clock.Store(team.Depart.Add(tc.offset).Unix())
				m, w = f.attack(t, sel, "g10-attack")
			}
			f.advance(t, m.Preview.Arrival, w)
			db := f.s.DB
			report := scalar(t, db, "SELECT id FROM battle_report WHERE march_id=?", m.MarchID)
			p, err := f.s.Reports(t.Context(), MarchTarget(f.b), FeedQuery{ID: report})
			if err != nil || len(p.Items) != 1 {
				t.Fatal(p, err)
			}
			view := p.Items[0]
			if view.Defense != tc.defenders || view.DefensePower != fmt.Sprint(tc.power) || view.AttackPower != "130" || view.DefenseLoss != tc.localLoss+tc.aidLoss {
				t.Fatal(view)
			}
			if tc.defenders == 6 && (view.Reinforcement == nil || view.Reinforcement.Loss != tc.aidLoss) {
				t.Fatal(view)
			}
			if tc.defenders == 3 && view.Reinforcement != nil {
				t.Fatal(view)
			}
			if scalar(t, db, "SELECT quantity FROM city_reinforcement WHERE id=?", team.ID) != 3-tc.aidLoss ||
				scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", f.b.City) != 3-tc.localLoss ||
				f.stock(t, f.a).TroopUpkeep != 3*models.Unit {
				t.Fatal("invalid defense accounting")
			}
			attacker, err := f.s.Reports(t.Context(), MarchTarget(f.c), FeedQuery{ID: report})
			if err != nil || len(attacker.Items) != 1 || attacker.Items[0].Reinforcement != nil {
				t.Fatal(attacker, err)
			}
			original, err := f.s.Reinforcements(t.Context(), f.a)
			if err != nil || tc.defenders == 6 && (len(original[0].Battles) != 1 || original[0].Battles[0].Loss != tc.aidLoss) {
				t.Fatal(original, err)
			}
		})
	}
}

func (f aidFixture) recall(team ReinforcementTeam, from TrainingTarget, request string) ReinforcementCommand {
	peer := team.Target
	if from == f.b {
		peer = team.Source
	}
	return ReinforcementCommand{Action: "recall", Team: team.ID, Alliance: f.alliance, Peer: peer, Request: request}
}

func TestMySQLG10ReinforcementRecovery(t *testing.T) {
	for _, mode := range []string{"recall", "automatic", "wiped"} {
		t.Run(mode, func(t *testing.T) {
			f := prepareAid(t)
			f.clock.Add(86400)
			if mode == "wiped" {
				exec(t, f.s.DB, `UPDATE city_building c JOIN cfg_building b ON b.id=c.building_type_id SET c.level=5 WHERE c.city_id=? AND b.code='crop'`, f.c.City)
				exec(t, f.s.DB, "UPDATE city_troop SET quantity=15 WHERE city_id=?", f.c.City)
				rebuildAidCity(t, f.fixture, f.c.City)
			}
			team := f.send(t, 3)
			n := int64(5)
			if mode == "wiped" {
				n = 15
			}
			f.clock.Add(600)
			m, battle := f.attack(t, marchSelectionFor(t, f.fixture, f.b.City, n), "first")
			f.advance(t, m.Preview.Arrival, battle)
			ctx, db := t.Context(), f.s.DB
			at := team.Return
			wake := Wake{f.world, f.a.City, scalar(t, db, "SELECT id FROM world_event WHERE event_type=6 AND subject_id=?", team.ID)}
			if mode == "recall" {
				old := team.Return
				f.clock.Add(300)
				from := f.recall(team, f.a, "recall")
				host := f.recall(team, f.b, "return")
				var errs [2]error
				var receipts [2]ReinforcementTeam
				exec(t, db, "UPDATE world_event SET publish_after=NULL WHERE id<>?", wake.Event)
				published, err := f.s.PublishOne(ctx, func(_ context.Context, msg Wake, due time.Time) error {
					if msg != wake || !due.Equal(old) {
						return fmt.Errorf("unexpected published event %v %v", msg, due)
					}
					var wg sync.WaitGroup
					wg.Go(func() { receipts[0], errs[0] = f.s.ChangeReinforcement(ctx, f.a, from) })
					wg.Go(func() { receipts[1], errs[1] = f.s.ChangeReinforcement(ctx, f.b, host) })
					wg.Wait()
					return nil
				})
				if err != nil || !published || (errs[0] == nil) == (errs[1] == nil) {
					t.Fatal(published, errs, err)
				}
				who, cmd := f.a, from
				if errs[0] != nil {
					who, cmd = f.b, host
				}
				replay, err := f.s.ChangeReinforcement(ctx, who, cmd)
				if err != nil || replay.ID != team.ID || !replay.Return.Before(old) || !replay.Return.Equal(f.s.Now().Add(20*time.Minute)) {
					t.Fatal(replay, err)
				}
				if scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE id=? AND published_at IS NULL AND publish_after IS NOT NULL", wake.Event) != 1 {
					t.Fatal("stale publisher receipt changed rescheduled delivery")
				}
				at = replay.Return
				if err = f.s.HandleWake(ctx, wake); !errors.Is(err, ErrEarly) {
					t.Fatal(err)
				}
			}
			expected := int64(2)
			if mode == "wiped" {
				expected = 0
			}
			// A prior host queue event must block a due paired return even when
			// its wake uses the supplying city's ID.
			prior := fixtureArrival(t, db, f.world, f.b.City, f.c.City, 88888, at.Add(-time.Second))
			exec(t, db, "UPDATE world_event SET retry_after=? WHERE id=?", at.Add(time.Hour), prior)
			f.clock.Store(at.Unix())
			if err := f.s.HandleWake(ctx, wake); !errors.Is(err, ErrBlocked) {
				t.Fatal(err)
			}
			exec(t, db, "DELETE FROM world_event WHERE id=?", prior)
			if mode == "recall" {
				exec(t, db, `CREATE TRIGGER g10_return_failure BEFORE UPDATE ON world_event FOR EACH ROW
 BEGIN IF NEW.event_type=6 AND NEW.status=1 THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fixture return commit interrupted'; END IF; END`)
				if err := f.s.HandleWake(ctx, wake); err == nil {
					t.Fatal("return did not roll back on failure")
				}
				if scalar(t, db, "SELECT COUNT(*) FROM city_troop WHERE city_id=?", f.a.City) != 0 ||
					scalar(t, db, "SELECT COUNT(*) FROM city_reinforcement WHERE id=? AND settled_at IS NULL", team.ID) != 1 ||
					scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE source_type=2 AND source_id=? AND city_id=?", wake.Event, f.a.City) != 0 {
					t.Fatal("failed return left a partial write")
				}
				exec(t, db, "DROP TRIGGER g10_return_failure")
				f.clock.Add(1)
			}
			restarted := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
			for range 2 {
				if err := restarted.HandleWake(ctx, wake); err != nil {
					t.Fatal(err)
				}
			}
			if scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", f.a.City) != expected ||
				scalar(t, db, "SELECT COUNT(*) FROM city_reinforcement WHERE id=? AND settled_at=return_at AND active_alliance_id IS NULL", team.ID) != 1 ||
				f.stock(t, f.a).TroopUpkeep != expected*models.Unit {
				t.Fatal("wrong settled roster or supply")
			}
			if expected > 0 {
				f.quote(t, f.a, 1)
			}
		})
	}
}
