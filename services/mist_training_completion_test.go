package services

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/models"
)

func trainingFaction(t *testing.T, forest bool) (*fixture, TrainingTarget, string) {
	t.Helper()
	if !forest {
		f, target := readyTraining(t)
		return f, target, "obs_shield"
	}
	f, _ := trainingFixture(t)
	var err error
	f.player, err = f.s.CreateDevPlayer(t.Context(), "training-forest")
	if err != nil {
		t.Fatal(err)
	}
	f.faction = scalar(t, f.s.DB, "SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code='forest'", f.world)
	f.joined, err = f.s.JoinMist(t.Context(), f.world, f.player, f.faction, "训练林城")
	if err != nil {
		t.Fatal(err)
	}
	target := TrainingTarget{f.world, f.player, f.joined.CityID}
	o := trainingBarracks(t, f, target)
	f.clock.Store(o.FinishAt.Unix())
	if err := f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	return f, target, "for_spear"
}

func orderTroops(t *testing.T, f *fixture, target TrainingTarget, code, request string, quantity int64) (TrainingCommand, TrainingReceipt) {
	t.Helper()
	q, err := f.s.TrainingPreview(t.Context(), target, code, quantity)
	if err != nil || q.Version == "" || q.Max < quantity {
		t.Fatal(q, err)
	}
	c := TrainingCommand{Request: request, Code: code, Quantity: quantity, Version: q.Version}
	r, err := f.s.Train(t.Context(), target, c)
	if err != nil {
		t.Fatal(err)
	}
	return c, r
}

func trainingWake(t *testing.T, f *fixture, receipt TrainingReceipt) Wake {
	t.Helper()
	return Wake{World: f.world, City: receipt.City, Event: scalar(t, f.s.DB, "SELECT id FROM world_event WHERE event_type=2 AND subject_id=?", receipt.Order.ID)}
}

func TestMySQLTrainingCompletion(t *testing.T) {
	for _, forest := range []bool{false, true} {
		for _, late := range []bool{false, true} {
			t.Run(fmt.Sprintf("forest=%v/late=%v", forest, late), func(t *testing.T) {
				f, target, code := trainingFaction(t, forest)
				ctx, db := t.Context(), f.s.DB
				command, receipt := orderTroops(t, f, target, code, "first", 3)
				wake := trainingWake(t, f, receipt)
				f.clock.Store(receipt.Order.Finish.Unix() - 1)
				if err := f.s.HandleWake(ctx, wake); !errors.Is(err, ErrEarly) {
					t.Fatal(err)
				}
				city := f.city(t)
				if city.ActiveTraining == nil || len(city.Garrison) != 0 || city.Economy.Rate.Crop != 7000000 {
					t.Fatal(city)
				}
				when := receipt.Order.Finish
				if late {
					when = when.Add(time.Hour)
				}
				f.clock.Store(when.Unix())
				if err := f.s.HandleWake(ctx, wake); err != nil {
					t.Fatal(err)
				}
				city = f.city(t)
				crop := int64(460450000)
				if late {
					crop = 464450000
				}
				if city.ActiveTraining != nil || len(city.Garrison) != 1 || city.Garrison[0].Quantity != 3 ||
					city.TroopReserved != 0 || city.TroopUpkeep != 3000000 || city.Economy.Rate.Crop != 4000000 ||
					city.Economy.Balance.Crop != crop || city.Economy.Population != 11 {
					t.Fatalf("unexpected training completion: %+v economy %+v", city, city.Economy)
				}
				compareTrainingProjection(t, f, target)
				shadowCity(t, f, city.ReadRevision)
				if scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE id=? AND status=1 AND completed_at=finish_at AND gold_ledger_id IS NULL", receipt.Order.ID) != 1 ||
					scalar(t, db, "SELECT COUNT(*) FROM gold_ledger WHERE reason=3") != 0 {
					t.Fatal("incorrect completed order or gold ledger")
				}
				for range 3 {
					if err := f.s.HandleWake(ctx, wake); err != nil {
						t.Fatal(err)
					}
				}
				if !reflect.DeepEqual(city, f.city(t)) {
					t.Fatal("duplicate completion changed city")
				}
				replay, err := f.s.Train(ctx, target, command)
				if err != nil || replay != receipt {
					t.Fatal(replay, err)
				}
				exec(t, db, "UPDATE city_mist_stock SET iron=120000000 WHERE city_id=?", target.City)
				_, next := orderTroops(t, f, target, code, "second", 1)
				f.clock.Store(next.Order.Finish.Unix())
				// Old completed notifications cannot settle an already due successor.
				if err := f.s.HandleWake(ctx, wake); err != nil {
					t.Fatal(err)
				}
				if scalar(t, db, "SELECT quantity FROM city_troop WHERE city_id=?", target.City) != 3 {
					t.Fatal("old wake issued troops for a new order")
				}
				if err := f.s.HandleWake(ctx, trainingWake(t, f, next)); err != nil {
					t.Fatal(err)
				}
				city = f.city(t)
				if city.Garrison[0].Quantity != 4 || city.Economy.Rate.Crop != 3*models.Unit {
					t.Fatal(city)
				}
				compareTrainingProjection(t, f, target)
			})
		}
	}
}
