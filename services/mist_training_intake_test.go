package services

import (
	"errors"
	"reflect"
	"testing"

	"my-clan-wars/models"
)

func TestMySQLTrainingIntakeRollout(t *testing.T) {
	f := mistFixture(t)
	s, ctx, db := f.s, t.Context(), f.s.DB
	target := TrainingTarget{f.world, f.player, f.joined.CityID}
	options, err := s.TrainingOptions(ctx, target)
	if err != nil || options.Enabled || len(options.Options) != 1 {
		t.Fatal(options, err)
	}
	if _, err := s.TrainingPreview(ctx, target, "obs_shield", 1); !errors.Is(err, ErrTrainingDisabled) {
		t.Fatal(err)
	}
	if err := s.SetTrainingIntake(ctx, f.world, true); err != nil {
		t.Fatal(err)
	}
	o := trainingBarracks(t, f, target)
	f.clock.Store(o.FinishAt.Unix())
	if err := s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	command, batch := orderTroops(t, f, target, "obs_shield", "rollout-one", 3)
	before := f.city(t)
	if err := s.SetTrainingIntake(ctx, f.world, false); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, f.city(t)) {
		t.Fatal("intake shutdown changed city")
	}
	// A fresh service uses durable receipts and training state.
	f.s = &GameService{DB: db, Now: s.Now, MaxCatchup: 64}
	replay, err := f.s.Train(ctx, target, command)
	if err != nil || replay != batch {
		t.Fatal(replay, err)
	}
	unknown := command
	unknown.Request = "new-while-closed"
	if _, err := f.s.Train(ctx, target, unknown); !errors.Is(err, ErrTrainingDisabled) {
		t.Fatal(err)
	}
	f.clock.Store(batch.Order.Finish.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	city := f.city(t)
	if len(city.Garrison) != 1 || city.Garrison[0].Quantity != 3 || city.Economy.Rate.Crop != 4*models.Unit {
		t.Fatal(city)
	}
	result, err := f.s.TrainingResult(ctx, target, command.Request)
	if err != nil || result != batch {
		t.Fatal(result, err)
	}
	compareTrainingProjection(t, f, target)
	if err := f.s.SetTrainingIntake(ctx, f.world, true); err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE city_mist_stock SET iron=120000000 WHERE city_id=?", target.City)
	_, next := orderTroops(t, f, target, "obs_shield", "rollout-two", 1)
	if err := f.s.SetTrainingIntake(ctx, f.world, false); err != nil {
		t.Fatal(err)
	}
	f.clock.Store(next.Order.Finish.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if f.city(t).Garrison[0].Quantity != 4 {
		t.Fatal("second activation issued wrong count")
	}
	compareTrainingProjection(t, f, target)

	exec(t, db, "UPDATE cfg_troop SET upkeep_crop_per_hour=NULL WHERE code='for_spear'")
	if err := f.s.SetTrainingIntake(ctx, f.world, true); err == nil {
		t.Fatal("missing upkeep opened intake")
	}
	if scalar(t, db, "SELECT training_enabled FROM game_world WHERE id=?", f.world) != 0 {
		t.Fatal("failed enable changed flag")
	}
	exec(t, db, "UPDATE cfg_troop SET upkeep_crop_per_hour=1000000 WHERE code='for_spear'")
	exec(t, db, "UPDATE cfg_building_level l JOIN cfg_building b ON b.id=l.building_type_id SET l.effects=JSON_REMOVE(l.effects,'$.train_permille') WHERE b.code='stable' AND l.level=20 AND b.ruleset_id=(SELECT ruleset_id FROM game_world WHERE id=?)", f.world)
	if err := f.s.SetTrainingIntake(ctx, f.world, true); err == nil {
		t.Fatal("missing training factor opened intake")
	}
	if err := f.s.SetTrainingIntake(ctx, f.world, false); err != nil {
		t.Fatal("incomplete definitions prevented intake shutdown", err)
	}
}
