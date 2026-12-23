package services

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestMySQLTrainingFirstVillage(t *testing.T) {
	var common models.MistEconomy
	for _, forest := range []bool{false, true} {
		for _, offline := range []bool{false, true} {
			t.Run(fmt.Sprintf("forest=%v/offline=%v", forest, offline), func(t *testing.T) {
				f, target := trainingFixture(t)
				ctx, db := t.Context(), f.s.DB
				code := "obs_shield"
				if forest {
					var err error
					f.player, err = f.s.CreateDevPlayer(ctx, "first-forest")
					if err != nil {
						t.Fatal(err)
					}
					f.faction = scalar(t, db, "SELECT id FROM cfg_faction WHERE code='forest' AND ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?)", f.world)
					f.joined, err = f.s.JoinMist(ctx, f.world, f.player, f.faction, "林地首村")
					if err != nil {
						t.Fatal(err)
					}
					target = TrainingTarget{f.world, f.player, f.joined.CityID}
					code = "for_spear"
				}
				start := f.s.now()
				stages := []struct {
					command   SiteCommand
					at        int64
					stock     [4]int64
					rate, pop int64
				}{
					{SiteCommand{29, "main", 2}, 2620, [4]int64{668733333, 708733333, 683733333, 735188888}, 13, 5},
					{SiteCommand{29, "main", 3}, 5840, [4]int64{564466666, 654466666, 594466666, 711816666}, 12, 6},
					{SiteCommand{30, "rally", 1}, 7700, [4]int64{460666666, 500666666, 510666666, 648016666}, 11, 7},
					{SiteCommand{19, "barracks", 1}, 9560, [4]int64{256866666, 366866666, 256866666, 533700000}, 7, 11},
				}
				for i, stage := range stages {
					order, err := f.s.Build(ctx, f.world, f.player, target.City, stage.command, fmt.Sprintf("first-%d", i))
					if err != nil {
						t.Fatal(err)
					}
					if order.FinishAt.Unix()-start.Unix() != stage.at {
						t.Fatal(order)
					}
					f.clock.Store(order.FinishAt.Unix())
					if err := f.s.Tick(ctx); err != nil {
						t.Fatal(err)
					}
					city := f.city(t)
					if city.Economy.Balance.Array() != stage.stock || city.Economy.Rate.Crop != stage.rate*models.Unit || city.Economy.Population != stage.pop {
						t.Fatalf("stage %d: %+v", i, city.Economy)
					}
					compareTrainingProjection(t, f, target)
				}
				q, err := f.s.TrainingPreview(ctx, target, code, 3)
				if err != nil || q.Max != 4 || q.UnitSeconds != 300 {
					t.Fatal(q, err)
				}
				command, batch := orderTroops(t, f, target, code, "first-troops", 3)
				if batch.Order.Finish.Unix()-start.Unix() != 10460 {
					t.Fatal(batch)
				}
				paid := f.city(t)
				if paid.Economy.Balance.Array() != [4]int64{106866666, 246866666, 76866666, 458700000} || paid.TroopReserved != 3000000 || paid.Economy.Rate.Crop != 7000000 {
					t.Fatal(paid)
				}
				finish := batch.Order.Finish
				if offline {
					f.clock.Store(finish.Add(time.Hour).Unix())
					if err := f.s.Tick(ctx); err != nil {
						t.Fatal(err)
					}
				} else {
					f.clock.Store(finish.Unix())
					if err := f.s.Tick(ctx); err != nil {
						t.Fatal(err)
					}
					f.clock.Add(3600)
				}
				city := f.city(t)
				expected := [4]int64{121866666, 261866666, 91866666, 464450000}
				if city.Economy.Balance.Array() != expected || city.Economy.Carry != [4]int64{2400, 2400, 2400, 0} ||
					city.Economy.Rate.Crop != 4000000 || city.Garrison[0].Quantity != 3 || city.TroopReserved != 0 {
					t.Fatalf("one hour later: %+v %+v", city, city.Economy)
				}
				economy := *city.Economy
				// Compare every group at a common relative timestamp.
				economy.SettledAt = time.Time{}
				if !forest && !offline {
					common = economy
				} else if !reflect.DeepEqual(common, economy) {
					t.Fatal("online/offline or faction economy differs", common, economy)
				}
				replay, err := f.s.Train(ctx, target, command)
				if err != nil || replay != batch {
					t.Fatal(replay, err)
				}
				farm, err := f.s.Build(ctx, f.world, f.player, target.City, SiteCommand{2, "crop", 1}, "continue-farm")
				if err != nil {
					t.Fatal("cannot continue farming", err)
				}
				f.clock.Store(farm.FinishAt.Unix())
				if err := f.s.Tick(ctx); err != nil {
					t.Fatal(err)
				}
				city = f.city(t)
				if city.Economy.Rate.Crop != 8000000 || city.Garrison[0].Quantity != 3 {
					t.Fatal(city)
				}
				compareTrainingProjection(t, f, target)
				history, err := f.s.History(ctx, f.world, f.player, target.City, 0, 100)
				if err != nil || len(history.Items) != 5 {
					t.Fatal(history, err)
				}
				for _, row := range history.Items {
					if row.ID == batch.Order.ID {
						t.Fatal("troop order in construction history")
					}
				}
				// Ledger sums reconcile the stored balances, excluding read-only projections.
				var mismatch int64
				if err := db.QueryRow(`SELECT COUNT(*) FROM (
 SELECT resource_type,SUM(delta) balance FROM resource_ledger WHERE city_id=? GROUP BY resource_type
 ) l JOIN city_mist_stock s ON s.city_id=? WHERE l.balance<>CASE l.resource_type
 WHEN 1 THEN s.wood WHEN 6 THEN s.clay WHEN 3 THEN s.iron WHEN 4 THEN s.crop END`, target.City, target.City).Scan(&mismatch); err != nil || mismatch != 0 {
					t.Fatal(mismatch, err)
				}
				if scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE city_id=? AND status=0", target.City) != 0 ||
					scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE city_id=? AND status<>1", target.City) != 0 ||
					scalar(t, db, "SELECT COUNT(*) FROM gold_ledger WHERE world_id=? AND reason=3", f.world) != 0 {
					t.Fatal("order, event or gold audit mismatch")
				}
				t.Logf("first troops 02:54:20, one hour stock=%v carry=%v, continuation farm net=8/h", expected, city.Economy.Carry)
			})
		}
	}
}
