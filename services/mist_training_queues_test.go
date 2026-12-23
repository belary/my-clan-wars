package services

import (
	"errors"
	"reflect"
	"testing"

	"my-clan-wars/models"
)

func TestMySQLTrainingSameSecondQueues(t *testing.T) {
	f, target := readyTraining(t)
	ctx := t.Context()
	exec(t, f.s.DB, "UPDATE city_mist_stock SET wood=1200000000,clay=1200000000,iron=1200000000,crop=1200000000 WHERE city_id=?", target.City)
	_, receipt := orderTroops(t, f, target, "obs_shield", "first", 3)
	nextCommand := trainingCommand(t, f, target, "new-same-second", 1)
	f.clock.Add(760)
	farm := trainingBuild(t, f, target, SiteCommand{2, "crop", 1})
	if !farm.FinishAt.Equal(receipt.Order.Finish) {
		t.Fatal("expected same-second events")
	}
	f.clock.Store(receipt.Order.Finish.Unix())
	// Stop between independent event transactions. Reopening the service
	// must preserve the completed building while completing training once.
	if done, err := f.s.ProcessOne(ctx, f.world); err != nil || !done {
		t.Fatal(done, err)
	}
	first := f.city(t)
	if first.ActiveOrder != nil || first.ActiveTraining == nil || len(first.Garrison) != 0 || first.Economy.Rate.Crop != 11*models.Unit {
		t.Fatal(first)
	}
	compareTrainingProjection(t, f, target)
	restarted := &GameService{DB: f.s.DB, Now: f.s.Now, MaxCatchup: 64}
	f.s = restarted
	next, err := f.s.Train(ctx, target, nextCommand)
	if err != nil {
		t.Fatal(err)
	}
	city := f.city(t)
	if city.Garrison[0].Quantity != 3 || city.ActiveTraining.ID != next.Order.ID ||
		city.Economy.Rate.Crop != 8*models.Unit || !next.Order.Start.Equal(receipt.Order.Finish) {
		t.Fatal(city)
	}
	compareTrainingProjection(t, f, target)
	history, err := f.s.History(ctx, f.world, f.player, target.City, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range history.Items {
		if order.ID == receipt.Order.ID || order.ID == next.Order.ID {
			t.Fatal("training mixed into building history", order)
		}
	}
	finish := FinishTarget{f.world, f.player, target.City, next.Order.ID}
	if _, err := f.s.FinishQuote(ctx, finish); !errors.Is(err, ErrForbidden) {
		t.Fatal("training received a gold quote", err)
	}
	if _, err := f.s.FinishNow(ctx, finish, confirmed("no-training-gold")); !errors.Is(err, ErrForbidden) {
		t.Fatal("training charged gold", err)
	}
}

func TestMySQLTrainingUpgradeAndReservations(t *testing.T) {
	t.Run("paid-upgrade-preserves-batch", func(t *testing.T) {
		f, target := readyTraining(t)
		ctx, db := t.Context(), f.s.DB
		exec(t, db, "UPDATE city_mist_stock SET wood=1200000000,clay=1200000000,iron=1200000000,crop=1200000000 WHERE city_id=?", target.City)
		if _, err := f.s.SetGoldGrants(ctx, f.world, 0, true); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.BackfillGoldPage(ctx, f.world, 1, 50); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.changeGoldPolicy(ctx, f.world, 1, true, true); err != nil {
			t.Fatal(err)
		}
		_, batch := orderTroops(t, f, target, "obs_shield", "old-speed", 3)
		up := trainingBuild(t, f, target, SiteCommand{19, "barracks", 2})
		price, err := f.s.FinishQuote(ctx, FinishTarget{f.world, f.player, target.City, up.ID})
		if err != nil || !price.Available {
			t.Fatal(price, err)
		}
		if _, err := f.s.FinishNow(ctx, FinishTarget{f.world, f.player, target.City, up.ID}, confirmed("speed-only-building")); err != nil {
			t.Fatal(err)
		}
		q, err := f.s.TrainingPreview(ctx, target, "obs_shield", 1)
		if err != nil || q.UnitSeconds != 270 || q.Facility != 2 {
			t.Fatal(q, err)
		}
		city := f.city(t)
		if city.ActiveTraining == nil || !reflect.DeepEqual(*city.ActiveTraining, batch.Order) || city.Economy.Rate.Crop != 5*models.Unit {
			t.Fatal(city)
		}
		f.clock.Store(batch.Order.Finish.Unix())
		if err := f.s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		city = f.city(t)
		if city.Economy.Rate.Crop != 2*models.Unit || city.TroopUpkeep != 3*models.Unit {
			t.Fatal(city)
		}
		compareTrainingProjection(t, f, target)
		shadowCity(t, f, city.ReadRevision)
	})
	for _, buildFirst := range []bool{false, true} {
		t.Run(map[bool]string{true: "market-first", false: "training-first"}[buildFirst], func(t *testing.T) {
			f, target := readyTraining(t)
			ctx, db := t.Context(), f.s.DB
			exec(t, db, "UPDATE city_mist_stock SET wood=1200000000,clay=1200000000,iron=1200000000,crop=1200000000 WHERE city_id=?", target.City)
			command := trainingCommand(t, f, target, "reserved", 3)
			if buildFirst {
				trainingBuild(t, f, target, SiteCommand{20, "market", 1})
				q, err := f.s.TrainingPreview(ctx, target, command.Code, 3)
				if err != nil || q.Max != 2 {
					t.Fatal(q, err)
				}
				if _, err := f.s.Train(ctx, target, command); !errors.Is(err, ErrCrop) {
					t.Fatal(err)
				}
			} else {
				if _, err := f.s.Train(ctx, target, command); err != nil {
					t.Fatal(err)
				}
				if _, err := f.order(SiteCommand{20, "market", 1}, "market"); !errors.Is(err, ErrCrop) {
					t.Fatal(err)
				}
			}
			compareTrainingProjection(t, f, target)
		})
	}
}
