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
			if err != nil || q.Facility != 1 || q.UnitSeconds != 480 || q.Cost != cost ||
				q.Max != 0 || !slices.Contains(q.Reasons, "crop_capacity") {
				t.Fatal(q, err)
			}
			farm := trainingBuild(t, f, target, SiteCommand{2, "crop", 1})
			f.clock.Store(farm.FinishAt.Unix())
			if err = f.s.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			q, err = f.s.TrainingPreview(ctx, target, cavalry, 1)
			if err != nil || q.CropAfter == nil || *q.CropAfter != q.CropNet-2*models.Unit || *q.CropAfter < models.Unit || q.Version == "" || q.Max < 1 {
				t.Fatal(q, err)
			}
			before := f.city(t)
			if _, err = f.s.Train(ctx, target, TrainingCommand{Request: "g06-not-yet", Code: cavalry, Quantity: 1, Version: "not-issued"}); !errors.Is(err, ErrQuoteChanged) {
				t.Fatal("forged cavalry quote accepted", err)
			}
			if !reflect.DeepEqual(before, f.city(t)) {
				t.Fatal("rejected cavalry changed the city")
			}
			_, receipt := orderTroops(t, f, target, cavalry, "g06-open-cavalry", 1)
			scoutAdvance(t, f, receipt.Order.Finish)
			if c := f.city(t); len(c.Garrison) != 1 || c.Garrison[0].Code != cavalry || c.Garrison[0].Quantity != 1 || c.TroopUpkeep != 2*models.Unit {
				t.Fatal(c.Garrison, c.TroopUpkeep)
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
	if scalar(t, db, "SELECT COUNT(*) FROM schema_migration") != settings.SchemaVersion ||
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

func TestMySQLG06MixedTrainingAndMarch(t *testing.T) {
	f, target := readyTraining(t)
	ctx, s, db := t.Context(), f.s, f.s.DB
	const u = models.Unit
	refill := func() {
		exec(t, db, "UPDATE city_mist_stock SET wood=700000000,clay=700000000,iron=700000000,crop=700000000 WHERE city_id=?", target.City)
	}
	refill()
	stable := trainingBuild(t, f, target, SiteCommand{20, "stable", 1})
	scoutAdvance(t, f, stable.FinishAt)
	for _, level := range []int{1, 2} {
		farm := trainingBuild(t, f, target, SiteCommand{2, "crop", level})
		scoutAdvance(t, f, farm.FinishAt)
	}
	refill()
	_, infantry := orderTroops(t, f, target, "obs_shield", "g06-2-infantry", 6)
	q, err := s.TrainingPreview(ctx, target, "obs_light_cav", 2)
	if err != nil || q.Max != 0 || !slices.Contains(q.Reasons, "queue_busy") {
		t.Fatal(q, err)
	}
	if _, err = s.Train(ctx, target, TrainingCommand{Request: "g06-2-busy", Code: "obs_light_cav", Quantity: 2, Version: q.Version}); !errors.Is(err, ErrTrainingPending) {
		t.Fatal(err)
	}
	if c := f.city(t); c.TroopReserved != 6*u || c.TroopUpkeep != 0 {
		t.Fatal(c.TroopReserved, c.TroopUpkeep)
	}
	scoutAdvance(t, f, infantry.Order.Finish)
	_, cavalry := orderTroops(t, f, target, "obs_light_cav", "g06-2-cavalry", 2)
	if cavalry.Cost != (models.Goods{Wood: 160 * u, Clay: 110 * u, Iron: 170 * u, Crop: 100 * u}) ||
		cavalry.Order.Finish.Sub(cavalry.Order.Start).Seconds() != 960 || cavalry.Order.Reserved != 4*u {
		t.Fatal(cavalry)
	}
	if c := f.city(t); c.TroopReserved != 4*u || c.TroopUpkeep != 6*u || len(c.Garrison) != 1 {
		t.Fatal(c.TroopReserved, c.TroopUpkeep, c.Garrison)
	}
	// A fresh service must still finish accepted training.
	f.s = &GameService{DB: db, Now: s.Now, MaxCatchup: 64}
	scoutAdvance(t, f, cavalry.Order.Finish)
	c := f.city(t)
	if c.ActiveTraining != nil || c.TroopReserved != 0 || c.TroopUpkeep != 10*u || len(c.Garrison) != 2 ||
		c.Garrison[0].Code != "obs_shield" || c.Garrison[0].Quantity != 6 || c.Garrison[1].Code != "obs_light_cav" || c.Garrison[1].Quantity != 2 {
		t.Fatal(c.ActiveTraining, c.Garrison, c.TroopReserved, c.TroopUpkeep)
	}
	compareTrainingProjection(t, f, target)
	s = f.s
	exec(t, db, "UPDATE game_world SET march_enabled=1 WHERE id=?", target.World)
	home := MarchTarget(target)
	camps := map[string]MarchSelection{}
	var scoutBandit MarchSelection
	for _, sel := range scoutCamps(t, f, home) {
		if sel.CampCode == "bandit" && camps[sel.CampCode].CampCode != "" {
			scoutBandit = camps[sel.CampCode]
		}
		camps[sel.CampCode] = sel
	}
	invalid := camps["mine"]
	invalid.Code = "obs_light_cav"
	if _, err = s.MarchPreview(ctx, home, invalid); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	raid, attack, scout := camps["goblin"], camps["bandit"], scoutBandit
	raid.Scout, raid.Quantity, raid.Mode = false, 3, modeRaid
	attack.Scout, attack.Code, attack.Quantity = false, "obs_light_cav", 2
	var sx, sy int
	if err = db.QueryRow("SELECT t.x,t.y FROM city c JOIN map_tile t ON t.id=c.tile_id WHERE c.id=?", target.City).Scan(&sx, &sy); err != nil {
		t.Fatal(err)
	}
	var receipts []MarchReceipt
	for i, tc := range []struct {
		sel                     MarchSelection
		request                 string
		speed, carry, remaining int64
		used, limit             int
	}{{raid, "g06-2-raid", 6000, 72 * u, 3, 0, 5}, {attack, "g06-2-attack", 10000, 112 * u, 0, 1, 5}, {scout, "g06-2-scout", 6000, 0, 2, 0, 3}} {
		q, err := s.MarchPreview(ctx, home, tc.sel)
		seconds, speedErr := mistMarchSeconds(sx, sy, tc.sel.X, tc.sel.Y, tc.speed)
		if err != nil || speedErr != nil || q.Seconds != seconds || q.MaxCarry != tc.carry || q.Remaining != tc.remaining || q.Upkeep != 10*u || q.Used != tc.used || q.Limit != tc.limit {
			t.Fatal(i, q, err, speedErr)
		}
		r, err := s.March(ctx, home, MarchCommand{MarchSelection: tc.sel, Request: tc.request, Version: q.Version})
		if err != nil || r.Code != tc.sel.Code || scalar(t, db, "SELECT COUNT(*) FROM march_troop WHERE march_id=?", r.MarchID) != 1 {
			t.Fatal(r, err)
		}
		receipts = append(receipts, r)
	}
	c = f.city(t)
	if len(c.Garrison) != 1 || c.Garrison[0].Quantity != 2 || c.TroopUpkeep != 10*u || len(c.ActiveMarch.All()) != 3 {
		t.Fatal(c.Garrison, c.TroopUpkeep, c.ActiveMarch)
	}
	for _, r := range receipts {
		m := c.ActiveMarch.Find(r.MarchID)
		if m == nil || m.Quantity != r.Preview.Quantity {
			t.Fatal(m, r)
		}
		code := m.Code
		if len(m.Troops) == 1 {
			code = m.Troops[0].Code
		}
		if code != r.Code {
			t.Fatal(m, r)
		}
	}
	compareTrainingProjection(t, f, target)
	// Lose the in-memory service, close new intake, then settle arrivals and returns.
	f.s = &GameService{DB: db, Now: s.Now, MaxCatchup: 64}
	exec(t, db, "UPDATE game_world SET march_enabled=0 WHERE id=?", target.World)
	last := receipts[0].Preview.ExpectedReturn
	for _, r := range receipts[1:] {
		if r.Preview.ExpectedReturn.After(last) {
			last = r.Preview.ExpectedReturn
		}
	}
	scoutAdvance(t, f, last)
	final := f.city(t)
	if final.ActiveMarch != nil || len(final.Garrison) != 2 || final.Garrison[0].Quantity != 6 || final.Garrison[1].Quantity != 2 || final.TroopUpkeep != 10*u || final.Economy.Rate.Crop != c.Economy.Rate.Crop {
		t.Fatal(final.ActiveMarch, final.Garrison, final.TroopUpkeep, final.Economy.Rate.Crop)
	}
	compareTrainingProjection(t, f, target)
	page, err := f.s.Reports(ctx, home, FeedQuery{Limit: 10})
	if err != nil || len(page.Items) != 3 {
		t.Fatal(page, err)
	}
	for _, report := range page.Items {
		switch report.MarchID {
		case receipts[1].MarchID:
			if report.AttackPower != "80" || report.DefensePower != "38" || report.AttackLoss != 0 || report.DefenseLoss != 4 || report.Formula != mistBattleWeightedVersion {
				t.Fatal(report)
			}
		case receipts[2].MarchID:
			if report.Intel == nil || report.Intel.GuardType != "loose" || report.Intel.Stock == nil {
				t.Fatal(report)
			}
		}
	}
	for i, r := range receipts {
		page, err := f.s.Marches(ctx, home, FeedQuery{ID: r.MarchID})
		if err != nil || len(page.Items) != 1 {
			t.Fatal(page, err)
		}
		v := page.Items[0]
		if v.Kind != "returned" || v.Troop != r.Code || v.Quantity != []string{"3", "2", "1"}[i] {
			t.Fatal(v)
		}
		if r.Preview.Scout {
			if v.Cargo != nil || v.Received != nil || v.Overflow != nil {
				t.Fatal(v)
			}
			continue
		}
		if v.Received == nil || v.Overflow == nil || *v.Overflow != (models.Goods{}) {
			t.Fatal(v)
		}
		if received := v.Received.Wood + v.Received.Clay + v.Received.Iron + v.Received.Crop; received != []int64{36 * u, 112 * u}[i] {
			t.Fatal(v)
		}
	}
	wake := Wake{World: home.World, City: home.City, Event: scalar(t, db, "SELECT id FROM world_event WHERE event_type=4 AND subject_id=?", receipts[1].MarchID)}
	if err = f.s.HandleWake(ctx, wake); err != nil || !reflect.DeepEqual(final, f.city(t)) {
		t.Fatal("duplicate return changed the city", err)
	}
}
