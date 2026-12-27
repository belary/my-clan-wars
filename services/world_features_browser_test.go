package services

import (
	"bytes"
	"encoding/json"
	"os"
	osexec "os/exec"
	"testing"
)

// The browser receives only the fields the standalone book may use.
func TestMySQLWorldFeaturesBrowser(t *testing.T) {
	if os.Getenv("SLG_TEST_BROWSER") != "1" {
		t.Skip("requires local Chrome and Playwright")
	}
	f := mistFixture(t)
	ctx := t.Context()
	exec(t, f.s.DB, "UPDATE game_world SET training_enabled=1 WHERE id=?", f.world)
	type sample struct {
		Supplement Encyclopedia              `json:"supplement"`
		Catalog    map[string]*MistBlueprint `json:"catalog"`
		Options    []TrainingOption          `json:"options"`
	}
	samples := []sample{}
	for _, tc := range []struct{ faction, code string }{{"obsidian", "obs_shield"}, {"forest", "for_spear"}} {
		faction := scalar(t, f.s.DB, "SELECT f.id FROM cfg_faction f JOIN game_world w ON f.ruleset_id=w.ruleset_id WHERE w.id=? AND f.code=?", f.world, tc.faction)
		player, err := f.s.CreateDevPlayer(ctx, "book-"+tc.faction)
		if err != nil {
			t.Fatal(err)
		}
		joined, err := f.s.JoinMist(ctx, f.world, player, faction, "book-"+tc.faction)
		if err != nil {
			t.Fatal(err)
		}
		guide, err := f.s.MistGuide(ctx, f.world, player, joined.CityID)
		if err != nil {
			t.Fatal(err)
		}
		q, err := f.s.TrainingPreview(ctx, TrainingTarget{f.world, player, joined.CityID}, tc.code, 1)
		if err != nil || len(q.Options) != 1 || q.Options[0].Code != tc.code {
			t.Fatal("filtered training data", err)
		}
		book, err := f.s.Encyclopedia(ctx, TrainingTarget{f.world, player, joined.CityID})
		if err != nil {
			t.Fatal(err)
		}
		samples = append(samples, sample{book, guide.Catalog, q.Options})
	}
	input, err := json.Marshal(samples)
	if err != nil {
		t.Fatal(err)
	}
	cmd := osexec.CommandContext(ctx, "node", "../scripts/check-world-features.js")
	cmd.Stdin = bytes.NewReader(input)
	b, err := cmd.CombinedOutput()
	t.Log(string(b))
	if err != nil {
		t.Fatal(err)
	}
}
