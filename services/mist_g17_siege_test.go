package services

import (
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestMySQLG17Siege(t *testing.T) {
	for _, scenario := range []struct {
		name                string
		siegeFirst, withAid bool
		defense, resident   int64
	}{
		{"transfer_first", false, false, 186, 1},
		{"siege_first", true, false, 93, 0},
		{"transfer_and_aid", false, true, 279, 2},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := t.Context()
			f, homes := seasonFixture(t)
			a, b, c := homes[0], homes[1], homes[2]
			db := f.s.DB
			ab := createAlliance(t, f, a, b, "g17ab")
			if _, err := f.s.ChangeAlliance(ctx, b, acceptAllianceCmd(ab, a)); err != nil {
				t.Fatal(err)
			}
			enemy := createAlliance(t, f, c, homes[3], "g17cd")
			f.clock.Add(24 * 3600)
			g16Found(t, f, a)
			harborAt := f.clock.Load()
			fort := g16Found(t, f, b)
			fortAt := f.clock.Load()
			f.clock.Add(7200)
			g17Place(t, f, a, 60, 58)
			g17Place(t, f, b, 63, 60)
			g17Place(t, f, c, 57, 60)
			g17Place(t, f, fort, 60, 60)
			exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", f.world)
			exec(t, db, "UPDATE city_building SET level=5 WHERE city_id IN (?,?) AND slot_no=2", fort.City, c.City)
			g16Roster(t, f, a, 2, 0)
			g16Roster(t, f, b, 2, 0)
			g16Roster(t, f, c, 4, 2)
			g16Roster(t, f, fort, 2, 0)
			var aid ReinforcementTeam
			var aidNet int64
			if scenario.withAid {
				cmd := ReinforcementCommand{Request: "g17-allied-aid", Action: "send", Alliance: ab.Alliance, Peer: fort.City, Code: "obs_shield", Quantity: 2}
				q, err := f.s.PreviewReinforcement(ctx, a, cmd)
				if err != nil {
					t.Fatal(err)
				}
				cmd.Quote = q.Version
				aid, err = f.s.ChangeReinforcement(ctx, a, cmd)
				if err != nil {
					t.Fatal(err)
				}
				aidNet = scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", a.City)
			}
			var march MarchReceipt
			var marchWake Wake
			sendSiege := func() {
				sel := marchSelectionFor(t, f, fort.City, 0)
				sel.Code, sel.Mode = "", modeSiege
				sel.Troops = []MarchTroopSelection{{"obs_shield", 4}, {"obs_light_cav", 2}}
				march, marchWake = g16Attack(t, f, c, sel, "g17-siege")
			}
			if scenario.siegeFirst {
				sendSiege()
			}
			tripCmd, quote := g17Command(t, siegeFixture{fixture: f, owner: b, branch: fort}, 2, 0, "g17-same-second")
			if scenario.siegeFirst && (quote.Incoming == nil || !quote.Incoming.Equal(quote.Arrival)) {
				t.Fatal("same-second arrival missing from preview", quote.Incoming, quote.Arrival)
			}
			trip, err := f.s.StartTroopTransfer(ctx, b, tripCmd)
			if err != nil {
				t.Fatal(err)
			}
			transferWake := g17Wake(t, siegeFixture{fixture: f}, trip, transferArrivalEvent)
			if !scenario.siegeFirst {
				sendSiege()
			}
			if (marchWake.Event < transferWake.Event) != scenario.siegeFirst || !trip.Arrival.Equal(march.Preview.Arrival) {
				t.Fatal(marchWake, transferWake, march.Preview.Arrival, trip.Arrival)
			}
			f.clock.Store(trip.Arrival.Unix())
			late := marchWake
			if scenario.siegeFirst {
				late = transferWake
			}
			for _, wake := range []Wake{late, marchWake, transferWake, late} {
				if err = f.s.HandleWake(ctx, wake); err != nil {
					t.Fatal(wake, err)
				}
			}
			reportDefense := scalar(t, db, `SELECT CAST(casualties->>'$.Defense' AS UNSIGNED) FROM battle_report WHERE world_id=? AND march_id=?`, f.world, march.MarchID)
			residents := scalar(t, db, `SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?`, fort.City)
			if reportDefense != scenario.defense || residents != scenario.resident ||
				scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE world_id=?", f.world) != 1 {
				t.Fatal(reportDefense, residents)
			}
			if scenario.siegeFirst {
				stolen := TrainingTarget{f.world, c.Player, fort.City}
				if trips, err := f.s.TroopTransfers(ctx, stolen); err != nil || len(trips) != 0 {
					t.Fatal(trips, err)
				}
				trips, err := f.s.TroopTransfers(ctx, b)
				if err != nil || len(trips) != 1 || trips[0].Status != "returning" || trips[0].Reason != "target_occupied" ||
					trips[0].Return == nil || !trips[0].Return.Equal(trip.Arrival.Add(30*time.Minute)) {
					t.Fatal(trips, err)
				}
				f.clock.Store(trips[0].Return.Unix())
				wake := g17Wake(t, siegeFixture{fixture: f}, trip, transferReturnEvent)
				if err = f.s.HandleWake(ctx, wake); err != nil {
					t.Fatal(err)
				}
				if n := scalar(t, db, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", b.City); n != 2 {
					t.Fatal(n)
				}
			} else if scalar(t, db, "SELECT COUNT(*) FROM mist_troop_transfer WHERE id=? AND status='stationed'", trip.ID) != 1 {
				t.Fatal("team did not enter the keep")
			}
			if scenario.withAid {
				if n := scalar(t, db, "SELECT quantity FROM city_reinforcement WHERE id=?", aid.ID); n != 1 {
					t.Fatal(n)
				}
				if n := scalar(t, db, "SELECT reinforcement_id FROM battle_report WHERE march_id=?", march.MarchID); n != aid.ID {
					t.Fatal(n)
				}
				if n := scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", a.City); n != aidNet {
					t.Fatal(n)
				}
				if n := scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", fort.City); n != quote.TargetNet {
					t.Fatal(n)
				}
				f.clock.Store(aid.Return.Unix())
				if err = f.s.HandleWake(ctx, hcEvent(t, f, aid.ID, 6)); err != nil {
					t.Fatal(err)
				}
				if n := scalar(t, db, "SELECT SUM(quantity) FROM city_troop WHERE city_id=?", a.City); n != 1 {
					t.Fatal(n)
				}
				if n := scalar(t, db, "SELECT crop_rate FROM city_mist_stock WHERE city_id=?", a.City); n != aidNet+models.Unit {
					t.Fatal(n)
				}
			}
			if err = f.s.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			at, heldUntil := f.clock.Load(), f.clock.Load()
			var enemyExpected int64
			if scenario.siegeFirst {
				heldUntil = trip.Arrival.Unix()
				enemyExpected = (at - heldUntil) * 12
			}
			guide, err := f.s.MistGuide(ctx, a.World, a.Player, a.City)
			if err != nil || guide.Season == nil || guide.Season.Syncing {
				t.Fatal(guide.Season, err)
			}
			scores := map[int64]int64{}
			for _, r := range guide.Season.Ranks {
				scores[r.Alliance] = r.Units
			}
			if expected := (at-harborAt)*10 + (heldUntil-fortAt)*12; scores[ab.Alliance] != expected || scores[enemy.Alliance] != enemyExpected {
				t.Fatal(scores, expected, enemyExpected)
			}
		})
	}
}
