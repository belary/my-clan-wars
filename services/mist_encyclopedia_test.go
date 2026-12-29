package services

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"my-clan-wars/internal/testdb"
)

func TestMySQLEncyclopedia(t *testing.T) {
	f := mistFixture(t)
	ctx, db := t.Context(), f.s.DB
	target := TrainingTarget{f.world, f.player, f.joined.CityID}
	before := testdb.WorldFeatureState(t, db)
	a, err := f.s.Encyclopedia(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if before != testdb.WorldFeatureState(t, db) {
		t.Fatal("book wrote state")
	}
	guide, err := f.s.MistGuide(ctx, f.world, f.player, target.City)
	if err != nil || len(a.Buildings) != len(guide.Catalog) {
		t.Fatal("catalog coverage", err)
	}
	raw, err := os.ReadFile("../web/play/world-features/contract.test.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct{ Troops []BookTroop }
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(a.Troops) != 2 || a.Troops[0] != fixture.Troops[0] || a.Troops[1].Code != "obs_light_cav" {
		t.Fatal("obsidian projection")
	}
	for _, b := range a.Buildings {
		if len(b.Levels) != len(guide.Catalog[b.Code].Levels) {
			t.Fatal(b.Code)
		}
		for _, l := range b.Levels {
			switch b.Code {
			case "wall":
				if l.Defense == nil || l.Flat == nil || *l.Flat != int64(l.Level*10) {
					t.Fatal("wall")
				}
			case "hide":
				if l.Hide == nil || *l.Hide == "0" {
					t.Fatal("hide")
				}
			case "barracks", "stable", "workshop":
				if l.Train == nil || *l.Train <= 0 {
					t.Fatal("training")
				}
			default:
				if l.Train != nil || l.Defense != nil || l.Flat != nil || l.Hide != nil {
					t.Fatal("unexpected effect")
				}
			}
		}
	}
	forest := scalar(t, db, "SELECT f.id FROM cfg_faction f JOIN game_world w ON f.ruleset_id=w.ruleset_id WHERE w.id=? AND f.code='forest'", f.world)
	p, err := f.s.CreateDevPlayer(ctx, "book-forest")
	if err != nil {
		t.Fatal(err)
	}
	j, err := f.s.JoinMist(ctx, f.world, p, forest, "forest")
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.s.Encyclopedia(ctx, TrainingTarget{f.world, p, j.CityID})
	if err != nil || len(b.Troops) != 2 || b.Troops[0] != fixture.Troops[1] || b.Troops[1].Code != "for_light_cav" || a.Version == b.Version {
		t.Fatal("forest projection", err)
	}
	for _, bad := range []TrainingTarget{{f.world, p, target.City}, {f.world + 1, p, j.CityID}} {
		if _, err = f.s.Encyclopedia(ctx, bad); !errors.Is(err, ErrForbidden) {
			t.Fatal("ownership", err)
		}
	}
	exec(t, db, "UPDATE game_world SET training_enabled=1 WHERE id=?", f.world)
	again, err := f.s.Encyclopedia(ctx, target)
	if err != nil || a.Version != again.Version {
		t.Fatal("intake changed version", err)
	}
	// Synthetic old rules in the disposable fixture only.
	exec(t, db, "DELETE FROM cfg_troop WHERE code IN ('obs_shield','obs_light_cav')")
	exec(t, db, "UPDATE cfg_building_level SET effects=JSON_REMOVE(effects,'$.wall_defense_permille','$.wall_flat_defense','$.hide_per_resource_micro')")
	legacy, err := f.s.Encyclopedia(ctx, target)
	if err != nil || legacy.Troops == nil || len(legacy.Troops) != 0 {
		t.Fatal("legacy troops", err)
	}
	for _, b := range legacy.Buildings {
		for _, l := range b.Levels {
			if l.Defense != nil || l.Flat != nil || l.Hide != nil {
				t.Fatal("invented effect")
			}
		}
	}
	exec(t, db, "UPDATE cfg_ruleset SET published_at=DATE_ADD(published_at,INTERVAL 1 SECOND) WHERE code=?", MistRuleset)
	if _, err = f.s.Encyclopedia(ctx, target); !errors.Is(err, ErrUnavailable) {
		t.Fatal("mismatched publication", err)
	}
}
