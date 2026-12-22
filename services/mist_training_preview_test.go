package services

import (
	"errors"
	"reflect"
	"strconv"
	"testing"

	"my-clan-wars/models"
)

func trainingFixture(t *testing.T) (*fixture, TrainingTarget) {
	t.Helper()
	f := mistFixture(t)
	exec(t, f.s.DB, "UPDATE game_world SET training_enabled=1 WHERE id=?", f.world)
	return f, TrainingTarget{f.world, f.player, f.joined.CityID}
}

func trainingBuild(t *testing.T, f *fixture, target TrainingTarget, c SiteCommand) models.Order {
	t.Helper()
	key := "training-build-" + c.Code + "-" + strconv.Itoa(c.TargetLevel)
	order, err := f.s.Build(t.Context(), target.World, target.Player, target.City, c, key)
	if err != nil {
		t.Fatal(err)
	}
	return order
}

func trainingBarracks(t *testing.T, f *fixture, target TrainingTarget) models.Order {
	t.Helper()
	for _, c := range []SiteCommand{{mainSlot, "main", 2}, {mainSlot, "main", 3}, {rallySlot, "rally", 1}} {
		o := trainingBuild(t, f, target, c)
		f.clock.Store(o.FinishAt.Unix())
		if err := f.s.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	return trainingBuild(t, f, target, SiteCommand{19, "barracks", 1})
}

func TestMySQLTrainingPreview(t *testing.T) {
	f, target := trainingFixture(t)
	db, ctx := f.s.DB, t.Context()
	exec(t, db, "UPDATE game_world SET training_enabled=0 WHERE id=?", f.world)
	if _, err := f.s.TrainingPreview(ctx, target, "obs_shield", 1); !errors.Is(err, ErrTrainingDisabled) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE game_world SET training_enabled=1 WHERE id=?", f.world)
	preview := func(code string, quantity int64) TrainingPreview {
		t.Helper()
		q, err := f.s.TrainingPreview(ctx, target, code, quantity)
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	if q := preview("obs_shield", 3); q.Max != 0 || !reflect.DeepEqual(q.Reasons, []string{"missing_prerequisite"}) || len(q.Options) != 1 {
		t.Fatal(q)
	}
	for _, tc := range []struct {
		target TrainingTarget
		code   string
	}{
		{target, "for_spear"},
		{TrainingTarget{f.world, f.player + 1, target.City}, "obs_shield"},
		{TrainingTarget{f.world + 1, f.player, target.City}, "obs_shield"},
	} {
		if _, err := f.s.TrainingPreview(ctx, tc.target, tc.code, 1); !errors.Is(err, ErrForbidden) {
			t.Fatal(tc, err)
		}
	}
	forest := scalar(t, db, "SELECT f.id FROM cfg_faction f JOIN game_world w ON w.ruleset_id=f.ruleset_id WHERE w.id=? AND f.code='forest'", f.world)
	player, err := f.s.CreateDevPlayer(ctx, "forest-preview")
	if err != nil {
		t.Fatal(err)
	}
	joined, err := f.s.JoinMist(ctx, f.world, player, forest, "林间村")
	if err != nil {
		t.Fatal(err)
	}
	qForest, err := f.s.TrainingPreview(ctx, TrainingTarget{f.world, player, joined.CityID}, "for_spear", 1)
	if err != nil || len(qForest.Options) != 1 || qForest.Options[0].Code != "for_spear" {
		t.Fatal(qForest, err)
	}
	building := trainingBarracks(t, f, target)
	if q := preview("obs_shield", 3); q.Facility != 0 || q.Max != 0 {
		t.Fatal(q)
	}
	f.clock.Store(building.FinishAt.Unix())
	if err = f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	before := f.city(t)
	q, again := preview("obs_shield", 3), preview("obs_shield", 3)
	if !reflect.DeepEqual(q, again) || q.Max != 4 || q.UnitSeconds != 300 || q.CropNet != 7000000 ||
		q.CropAfter == nil || *q.CropAfter != 4000000 || q.Cost.Iron != 180000000 ||
		q.Version == "" || q.Finish == nil || q.Finish.Unix() != f.clock.Load()+900 || !reflect.DeepEqual(before, f.city(t)) {
		t.Fatal(q, again)
	}
	exec(t, db, "UPDATE city_mist_stock SET iron=59999999,iron_carry=0 WHERE city_id=?", target.City)
	if q := preview("obs_shield", 1); q.Max != 0 || !reflect.DeepEqual(q.Reasons, []string{"iron"}) {
		t.Fatal(q)
	}
	exec(t, db, "UPDATE city_mist_stock SET wood=500000000,clay=500000000,iron=500000000 WHERE city_id=?", target.City)
	upgrade := trainingBuild(t, f, target, SiteCommand{19, "barracks", 2})
	if pending := preview("obs_shield", 1); pending.UnitSeconds != 300 || pending.Facility != 1 {
		t.Fatal("in-progress facility level became effective early", pending)
	}
	f.clock.Store(upgrade.FinishAt.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if up := preview("obs_shield", 1); up.UnitSeconds != 270 || up.Facility != 2 || up.Version == q.Version {
		t.Fatal("completed facility did not change the quote", up)
	}

	forestTarget := TrainingTarget{f.world, player, joined.CityID}
	forestBuild := trainingBarracks(t, f, forestTarget)
	f.clock.Store(forestBuild.FinishAt.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	qForest, err = f.s.TrainingPreview(ctx, forestTarget, "for_spear", 3)
	if err != nil || qForest.Facility != 1 || qForest.UnitSeconds != 300 || qForest.Max < 3 {
		t.Fatal(qForest, err)
	}
	exec(t, db, "UPDATE world_player SET ruleset_id=90000 WHERE id=?", joined.WorldPlayerID)
	if _, err := f.s.TrainingPreview(ctx, forestTarget, "for_spear", 3); !errors.Is(err, ErrForbidden) {
		t.Fatal("forged ruleset admitted", err)
	}
}
