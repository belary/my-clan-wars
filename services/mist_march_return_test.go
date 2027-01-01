package services

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestMySQLMarchReturn(t *testing.T) {
	for _, tc := range []struct {
		name                string
		late, full, offline bool
	}{{"on-time", false, false, false}, {"late", true, false, false}, {"full", false, true, false}, {"both-overdue", true, false, true}, {"actor-rollback", false, false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			f, from, to, cmd, r, wake := marchBattleFixture(t)
			db, ctx := f.s.DB, t.Context()
			const u = models.Unit
			if tc.full {
				exec(t, db, "UPDATE city_mist_stock SET wood=warehouse_capacity,clay=warehouse_capacity,iron=warehouse_capacity,crop=granary_capacity,wood_carry=0,clay_carry=0,iron_carry=0,crop_carry=0 WHERE city_id=?", from.City)
			}
			service := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
			if tc.name == "actor-rollback" {
				f.s.CityActors, f.s.FenceChecks, f.s.ActorOwner = true, true, "return-before-rollback"
				// Production v16 keeps checking the fence even with Actor disabled.
				service.FenceChecks = true
			}
			var oldReport []byte
			if !tc.offline {
				f.clock.Store(r.Preview.Arrival.Unix())
				if err := f.s.HandleWake(ctx, wake); err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRow("SELECT JSON_ARRAY(attacker_snapshot,defender_snapshot,casualties,loot,combat_log) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&oldReport); err != nil {
					t.Fatal(err)
				}
				if tc.name == "actor-rollback" {
					// The fenced arrival has committed; stop intake and do not call
					// the old Actor again. Wait for DB time, never force-expire tickets.
					exec(t, db, "UPDATE game_world SET march_enabled=0 WHERE id=?", f.world)
					if scalar(t, db, "SELECT COUNT(*) FROM city_actor_fence WHERE world_id=? AND owner=? AND epoch>0", f.world, f.s.ActorOwner) != 2 {
						t.Fatal("arrival did not acquire both fences")
					}
					start := time.Now()
					for scalar(t, db, "SELECT COUNT(*) FROM city_actor_fence WHERE world_id=? AND lease_until>UTC_TIMESTAMP(6)", f.world) != 0 {
						if time.Since(start) > 2*time.Second {
							t.Fatal("old tickets did not expire after drain")
						}
						time.Sleep(25 * time.Millisecond)
					}
					t.Logf("fenced arrival committed; intake closed, old tickets expired after %s; DB-only return", time.Since(start))
				}
				returnWake := Wake{World: f.world, City: from.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID)}
				f.clock.Store(r.Preview.ExpectedReturn.Unix() - 1)
				if err := service.HandleWake(ctx, returnWake); !errors.Is(err, ErrEarly) {
					t.Fatal(err)
				}
				if got := scalar(t, db, "SELECT quantity FROM city_troop WHERE city_id=?", from.City); got != 2 {
					t.Fatal(got)
				}
			}
			at := r.Preview.ExpectedReturn
			if tc.late {
				at = at.Add(20 * time.Minute)
			}
			f.clock.Store(at.Unix())
			if err := service.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			if err := service.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			returnWake := Wake{World: f.world, City: from.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID)}
			if err := service.HandleWake(ctx, returnWake); err != nil {
				t.Fatal(err)
			}
			if err := service.HandleWake(ctx, wake); err != nil {
				t.Fatal(err)
			}
			var raw []byte
			var got marchReturnResult
			if err := db.QueryRow("SELECT return_result FROM army_march WHERE id=? AND status=2 AND completed_at=return_at AND loot_wood+loot_clay+loot_iron+loot_crop=0", r.MarchID).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			received, overflow := models.Goods{Wood: 30 * u, Clay: 20 * u, Iron: 10 * u, Crop: 2 * u}, models.Goods{Wood: 10 * u}
			if tc.full {
				received, overflow = models.Goods{}, models.Goods{Wood: 40 * u, Clay: 20 * u, Iron: 10 * u, Crop: 2 * u}
			}
			private, readErr := service.Marches(ctx, from, FeedQuery{ID: r.MarchID})
			if readErr != nil || len(private.Items) != 1 {
				t.Fatal(private, readErr)
			}
			detail := private.Items[0]
			if detail.Kind != "returned" || detail.Quantity != "3" || detail.Received == nil || *detail.Received != received || detail.Overflow == nil || *detail.Overflow != overflow {
				t.Fatal(detail)
			}
			if got.Quantity != 3 || !got.At.Equal(r.Preview.ExpectedReturn) || got.Received != received || got.Overflow != overflow {
				t.Fatal(got)
			}
			if got := scalar(t, db, "SELECT quantity FROM city_troop WHERE city_id=?", from.City); got != 5 {
				t.Fatal(got)
			}
			if got := scalar(t, db, "SELECT quantity FROM march_troop WHERE march_id=?", r.MarchID); got != 0 {
				t.Fatal(got)
			}
			if got := scalar(t, db, "SELECT COALESCE(SUM(delta),0) FROM resource_ledger WHERE city_id=? AND source_type=2 AND source_id=? AND reason=4", from.City, returnWake.Event); got != received.Wood+received.Clay+received.Iron+received.Crop {
				t.Fatal(got)
			}
			a, err := service.City(ctx, from.World, from.Player, from.City)
			if err != nil || a.ActiveMarch != nil || a.TroopUpkeep != 5*u || a.Economy.Rate.Crop != 2*u {
				t.Fatal(a, err)
			}
			if tc.late && !tc.full {
				d, err := service.City(ctx, to.World, to.Player, to.City)
				if err != nil || a.Economy.Balance.Crop != 5166666 || d.Economy.Balance.Crop != 210166666 {
					t.Fatal(a.Economy, d.Economy, err)
				}
			}
			if oldReport != nil {
				var after []byte
				if err = db.QueryRow("SELECT JSON_ARRAY(attacker_snapshot,defender_snapshot,casualties,loot,combat_log) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&after); err != nil || string(oldReport) != string(after) {
					t.Fatal("report was modified", err)
				}
			}
			if old, err := service.March(ctx, from, cmd); err != nil || !reflect.DeepEqual(old, r) {
				t.Fatal(old, err)
			}
			if tc.name == "actor-rollback" {
				if scalar(t, db, "SELECT COUNT(*) FROM battle_report WHERE march_id=?", r.MarchID) != 1 ||
					scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE subject_id=? AND event_type IN (3,4) AND status=1", r.MarchID) != 2 {
					t.Fatal("rollback lost or duplicated battle/return")
				}
			}
		})
	}
}

func TestMySQLMarchReturnBeforeAttack(t *testing.T) {
	f, from, _, _, r, wake := marchBattleFixture(t)
	db, ctx := f.s.DB, t.Context()
	f.clock.Store(r.Preview.Arrival.Unix())
	if err := f.s.HandleWake(ctx, wake); err != nil {
		t.Fatal(err)
	}
	third := addMarchAttacker(t, f, from.City, 4)
	sel := marchSelectionFor(t, f, from.City, 4)
	p, err := f.s.MarchPreview(ctx, MarchTarget(third), sel)
	if err != nil || !p.Arrival.Equal(r.Preview.ExpectedReturn) {
		t.Fatal(p, err)
	}
	second, err := f.s.March(ctx, MarchTarget(third), MarchCommand{MarchSelection: sel, Target: from.City, Request: "return-attack", Version: p.Version})
	if err != nil {
		t.Fatal(err)
	}
	attackEvent := scalar(t, db, "SELECT id FROM world_event WHERE event_type=3 AND subject_id=?", second.MarchID)
	f.clock.Store(p.Arrival.Unix())
	if err = f.s.HandleWake(ctx, Wake{World: f.world, City: from.City, Event: attackEvent}); err != nil {
		t.Fatal(err)
	}
	if got := scalar(t, db, "SELECT result FROM battle_report WHERE march_id=?", second.MarchID); got != 2 {
		t.Fatal(got)
	}
	var raw []byte
	var snapshot battleDefenderSnapshot
	if err = db.QueryRow("SELECT defender_snapshot FROM battle_report WHERE march_id=?", second.MarchID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &snapshot); err != nil || snapshot.Troop.Quantity != 5 {
		t.Fatal(snapshot, err)
	}
}
