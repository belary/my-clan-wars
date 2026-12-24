package services

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

// Independently rebuild from relational authority and reconcile ledger entries
// for just the two events, excluding any fixture setup or earlier commands.
func TestMySQLMarchAuditRebuild(t *testing.T) {
	type result struct {
		Source, Target models.MistEconomy
		Report         mistBattleResult
		Loot           models.Goods
		Return         marchReturnResult
	}
	var online result
	for _, offline := range []bool{false, true} {
		name := "online"
		if offline {
			name = "offline"
		}
		t.Run(name, func(t *testing.T) {
			f, from, to, _, r, wake := marchBattleFixture(t)
			db, ctx := f.s.DB, t.Context()
			read := func(city int64) models.MistEconomy {
				tx, e := db.BeginTx(ctx, nil)
				if e != nil {
					t.Fatal(e)
				}
				defer tx.Rollback()
				raw, e := models.LoadMist(ctx, tx, city)
				if e != nil {
					t.Fatal(e)
				}
				rebuilt, e := citystate.Derive(ctx, tx, city, raw)
				if e != nil {
					t.Fatal(e)
				}
				if rebuilt.Economy.Balance != raw.Balance || rebuilt.Economy.Carry != raw.Carry || !rebuilt.Economy.SettledAt.Equal(raw.SettledAt) {
					t.Fatal("rebuild", rebuilt.Economy, raw)
				}
				return rebuilt.Economy
			}
			initialA, initialD := read(from.City), read(to.City)
			if !offline {
				f.clock.Store(r.Preview.Arrival.Unix())
				if e := f.s.HandleWake(ctx, wake); e != nil {
					t.Fatal(e)
				}
				f.clock.Store(r.Preview.ExpectedReturn.Unix())
				if e := f.s.Tick(ctx); e != nil {
					t.Fatal(e)
				}
			}
			f.clock.Store(r.Preview.ExpectedReturn.Add(20 * time.Minute).Unix())
			s := &GameService{DB: db, Now: f.s.Now, MaxCatchup: 64}
			if e := s.Tick(ctx); e != nil {
				t.Fatal(e)
			}
			if e := s.Tick(ctx); e != nil {
				t.Fatal(e)
			}
			var got result
			var loss, loot, ret []byte
			if e := db.QueryRow("SELECT b.casualties,b.loot,m.return_result FROM battle_report b JOIN army_march m ON m.id=b.march_id WHERE m.id=?", r.MarchID).Scan(&loss, &loot, &ret); e != nil {
				t.Fatal(e)
			}
			for _, x := range []struct {
				raw []byte
				out any
			}{{loss, &got.Report}, {loot, &got.Loot}, {ret, &got.Return}} {
				if e := json.Unmarshal(x.raw, x.out); e != nil {
					t.Fatal(e)
				}
			}
			check := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			trail := scalar(t, db, "SELECT quantity FROM march_troop WHERE march_id=?", r.MarchID)
			check((mistMarchAudit{Sent: 4, Lost: got.Report.AttackerLoss, Returned: got.Return.Quantity, InTransit: trail}).check())
			check((mistMarchLootAudit{Taken: got.Loot, Received: got.Return.Received, Overflow: got.Return.Overflow}).check())
			for _, x := range []struct {
				city            int64
				initial         models.MistEconomy
				a, d            int64
				result          *models.MistEconomy
				received, taken models.Goods
			}{
				{from.City, initialA, got.Report.AttackerLoss, 0, &got.Source, got.Return.Received, models.Goods{}},
				{to.City, initialD, 0, got.Report.DefenderLoss, &got.Target, models.Goods{}, got.Loot},
			} {
				trained := scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM game_order WHERE city_id=? AND order_type=3 AND status=1", x.city)
				accepted := scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM game_order WHERE city_id=? AND order_type=3", x.city)
				pending := scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM game_order WHERE city_id=? AND order_type=3 AND status=0", x.city)
				home := scalar(t, db, "SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", x.city)
				check(checkMistMarchTraining(accepted, trained, pending))
				check((mistMarchTroopAudit{Trained: trained, AttackLoss: x.a, DefenseLoss: x.d, Forces: mistMarchForces{Garrison: home}}).check())
				var produced [4]int64
				for i, kind := range []int{1, 6, 3, 4} {
					produced[i] = scalar(t, db, "SELECT COALESCE(SUM(l.delta),0) FROM resource_ledger l JOIN world_event e ON e.id=l.source_id WHERE l.city_id=? AND l.source_type=2 AND l.reason=1 AND e.subject_type=2 AND e.subject_id=? AND l.resource_type=?", x.city, r.MarchID, kind)
				}
				raw := read(x.city)
				check((mistMarchStockAudit{Initial: x.initial.Balance, Final: raw.Balance, Produced: models.GoodsFrom(produced), Received: x.received, Taken: x.taken}).check())
				projected, e := raw.At(time.Unix(f.clock.Load(), 0).UTC())
				check(e)
				*x.result = projected
			}
			a, e := s.City(ctx, from.World, from.Player, from.City)
			check(e)
			d, e := s.City(ctx, to.World, to.Player, to.City)
			check(e)
			if !reflect.DeepEqual(*a.Economy, got.Source) || !reflect.DeepEqual(*d.Economy, got.Target) {
				t.Fatal("read and rebuild differ", a.Economy, d.Economy, got)
			}
			if !offline {
				online = got
			} else if !reflect.DeepEqual(online, got) {
				t.Fatal("online/offline differ", online, got)
			}
			t.Logf("source crop=%d carry=%v rate=%v; target crop=%d carry=%v rate=%v", got.Source.Balance.Crop, got.Source.Carry, got.Source.Rate, got.Target.Balance.Crop, got.Target.Carry, got.Target.Rate)
		})
	}
}

func TestMySQLMarchTamperRejected(t *testing.T) {
	for _, tc := range []struct {
		name, statement string
		returning       bool
	}{
		{"quantity", "UPDATE march_troop SET quantity=quantity-1 WHERE march_id=?", false},
		{"formula", "UPDATE army_march SET terms_snapshot=JSON_SET(terms_snapshot,'$.formula','bogus') WHERE id=?", false},
		{"snapshot", "UPDATE army_march SET terms_snapshot=JSON_SET(terms_snapshot,'$.attack',999) WHERE id=?", false},
		{"target", "UPDATE army_march SET target_city_id=source_city_id WHERE id=?", false},
		{"event", "UPDATE world_event SET priority=41 WHERE event_type=3 AND subject_id=?", false},
		{"casualties", "UPDATE battle_report SET casualties=JSON_SET(casualties,'$.AttackerLoss',99) WHERE march_id=?", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, from, _, _, r, wake := marchBattleFixture(t)
			db, ctx := f.s.DB, t.Context()
			f.clock.Store(r.Preview.Arrival.Unix())
			if tc.returning {
				if e := f.s.HandleWake(ctx, wake); e != nil {
					t.Fatal(e)
				}
				f.clock.Store(r.Preview.ExpectedReturn.Unix())
				wake = Wake{World: f.world, City: from.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID)}
			}
			// A database constraint rejection is also a successful detection,
			// but do not count it as a service-path rejection.
			if _, e := db.Exec(tc.statement, r.MarchID); e != nil {
				t.Logf("database rejected corruption: %v", e)
				return
			}
			before := scalar(t, db, "SELECT COUNT(*) FROM resource_ledger")
			e := f.s.HandleWake(ctx, wake)
			if e == nil || scalar(t, db, "SELECT status FROM world_event WHERE id=?", wake.Event) != 0 || scalar(t, db, "SELECT COUNT(*) FROM resource_ledger") != before {
				t.Fatal("corruption not rejected without effects", e)
			}
			t.Logf("service rejected corruption: %v", e)
		})
	}
}

func TestMySQLMarchReverseFactions(t *testing.T) {
	f, from, to, _, r, wake := marchBattleFixture(t)
	ctx, db := t.Context(), f.s.DB
	f.clock.Store(r.Preview.ExpectedReturn.Unix())
	if e := f.s.Tick(ctx); e != nil {
		t.Fatal(e)
	}
	// Forest now attacks the original obsidian source, using trained troops.
	exec(t, db, "UPDATE city_mist_stock SET wood=warehouse_capacity,clay=warehouse_capacity,iron=warehouse_capacity,crop=granary_capacity,wood_carry=0,clay_carry=0,iron_carry=0,crop_carry=0 WHERE city_id=?", to.City)
	_, batch := orderTroops(t, f, TrainingTarget(to), "for_spear", "reverse-training", 4)
	f.clock.Store(batch.Order.Finish.Unix())
	if e := f.s.Tick(ctx); e != nil {
		t.Fatal(e)
	}
	sel := marchSelectionFor(t, f, from.City, 4)
	sel.Code = "for_spear"
	q, e := f.s.MarchPreview(ctx, to, sel)
	if e != nil {
		t.Fatal(e)
	}
	reversed, e := f.s.March(ctx, to, MarchCommand{MarchSelection: sel, Target: from.City, Request: "reverse", Version: q.Version})
	if e != nil {
		t.Fatal(e)
	}
	if reversed.Preview.Seconds != 2572 {
		t.Fatal(reversed)
	}
	f.clock.Store(reversed.Preview.ExpectedReturn.Unix())
	if e = f.s.Tick(ctx); e != nil {
		t.Fatal(e)
	}
	var raw []byte
	var losses mistBattleResult
	if e = db.QueryRow("SELECT casualties FROM battle_report WHERE march_id=? AND attacker_city_id=? AND defender_city_id=?", reversed.MarchID, to.City, from.City).Scan(&raw); e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(raw, &losses); e != nil {
		t.Fatal(e)
	}
	if losses.Winner != 2 || losses.AttackerLoss != 4 {
		t.Fatal(losses)
	}
	if scalar(t, db, "SELECT status FROM army_march WHERE id=?", reversed.MarchID) != 2 || scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE event_type=4 AND subject_id=?", reversed.MarchID) != 0 {
		t.Fatal("reverse defeat must not return")
	}
	if e = f.s.HandleWake(ctx, wake); e != nil {
		t.Fatal(e)
	}
	t.Logf("forest attack versus obsidian: %+v", losses)
}
