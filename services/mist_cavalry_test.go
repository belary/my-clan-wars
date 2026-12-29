package services

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"my-clan-wars/models"
	"my-clan-wars/settings"
)

func TestMySQLG06CavalryCatalogAndStable(t *testing.T) {
	for _, forest := range []bool{false, true} {
		name, cavalry := "obsidian", "obs_light_cav"
		if forest {
			name, cavalry = "forest", "for_light_cav"
		}
		t.Run(name, func(t *testing.T) {
			f, target, infantry := trainingFaction(t, forest)
			ctx, db := t.Context(), f.s.DB
			if err := f.s.SetTrainingIntake(ctx, f.world, true); err != nil {
				t.Fatal(err)
			}
			options, err := f.s.TrainingOptions(ctx, target)
			cost := models.GoodsFrom([4]int64{80000000, 55000000, 85000000, 50000000})
			if err != nil || len(options.Options) != 2 || options.Options[0].Code != infantry ||
				options.Options[1].Code != cavalry || options.Options[1].Cost != cost ||
				options.Options[1].Upkeep != 2*models.Unit || options.Options[1].Requirements["stable"] != 1 {
				t.Fatal(options, err)
			}
			missing, err := f.s.TrainingPreview(ctx, target, cavalry, 1)
			if err != nil || missing.Max != 0 || !slices.Contains(missing.Reasons, "missing_prerequisite") {
				t.Fatal(missing, err)
			}
			exec(t, db, "UPDATE city_mist_stock SET wood=700000000,clay=700000000,iron=700000000,crop=700000000 WHERE city_id=?", target.City)
			// Main 3 and barracks 1 were built by the shared test fixture; neither
			// academy nor smithy is present. The real building command must accept.
			stable := trainingBuild(t, f, target, SiteCommand{20, "stable", 1})
			f.clock.Store(stable.FinishAt.Unix())
			if err = f.s.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			q, err := f.s.TrainingPreview(ctx, target, cavalry, 1)
			if err != nil || q.Facility != 1 || q.UnitSeconds != 480 || q.Cost != cost || q.Version != "" ||
				q.Max != 0 || !slices.Contains(q.Reasons, "crop_capacity") || !slices.Contains(q.Reasons, "troop_pending") {
				t.Fatal(q, err)
			}
			farm := trainingBuild(t, f, target, SiteCommand{2, "crop", 1})
			f.clock.Store(farm.FinishAt.Unix())
			if err = f.s.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			q, err = f.s.TrainingPreview(ctx, target, cavalry, 1)
			if err != nil || q.CropAfter == nil || *q.CropAfter != q.CropNet-2*models.Unit || *q.CropAfter < models.Unit || q.Version != "" {
				t.Fatal(q, err)
			}
			before := f.city(t)
			if _, err = f.s.Train(ctx, target, TrainingCommand{Request: "g06-not-yet", Code: cavalry, Quantity: 1, Version: "not-issued"}); !errors.Is(err, ErrPrerequisite) {
				t.Fatal("cavalry intake must stay closed until combat supports it", err)
			}
			if !reflect.DeepEqual(before, f.city(t)) {
				t.Fatal("rejected cavalry changed the city")
			}
		})
	}
}

func TestMySQLG06V19CatalogMigration(t *testing.T) {
	f, target := readyTraining(t)
	ctx, db := t.Context(), f.s.DB
	// v20 only changes catalog data. Restore the v19 catalog in this test DB,
	// then accept a real old order before the upgrade.
	exec(t, db, "DELETE FROM cfg_troop WHERE unit_class=3")
	exec(t, db, "UPDATE cfg_building SET requirements=JSON_OBJECT('smithy',3,'academy',5) WHERE code='stable'")
	exec(t, db, "DELETE FROM schema_migration WHERE version=20")
	oldID := scalar(t, db, "SELECT id FROM cfg_troop WHERE code='obs_shield'")
	cmd, receipt := orderTroops(t, f, target, "obs_shield", "g06-old-training", 1)
	for range 2 {
		if err := settings.MigrateMist(ctx, db, "../migrations"); err != nil {
			t.Fatal(err)
		}
	}
	if scalar(t, db, "SELECT COUNT(*) FROM schema_migration") != 20 ||
		scalar(t, db, "SELECT id FROM cfg_troop WHERE code='obs_shield'") != oldID ||
		scalar(t, db, "SELECT COUNT(*) FROM cfg_troop WHERE unit_class=3 AND train_seconds=480 AND upkeep_crop_per_hour=2000000") != 2 ||
		scalar(t, db, "SELECT COUNT(*) FROM cfg_building WHERE code='stable' AND requirements=JSON_OBJECT('main',3,'barracks',1)") != 1 {
		t.Fatal("v20 catalog mismatch")
	}
	if replay, err := f.s.Train(ctx, target, cmd); err != nil || replay != receipt {
		t.Fatal(replay, err)
	}
	f.clock.Store(receipt.Order.Finish.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if c := f.city(t); c.ActiveTraining != nil || len(c.Garrison) != 1 || c.Garrison[0].Quantity != 1 || c.TroopUpkeep != models.Unit {
		t.Fatal(c.ActiveTraining, c.Garrison, c.TroopUpkeep)
	}
}
