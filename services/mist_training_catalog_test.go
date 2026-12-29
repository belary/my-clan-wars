package services

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"my-clan-wars/models"
)

func TestMistTrainingCatalog(t *testing.T) {
	dir := os.DirFS("../docs/design")
	catalog, err := prepareMistTraining(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := prepareMistTraining(dir)
	if err != nil || !reflect.DeepEqual(again, catalog) {
		t.Fatalf("preparing twice: %v, equal=%t", err, reflect.DeepEqual(again, catalog))
	}
	want := [20]int64{1000, 900, 810, 729, 656, 590, 531, 478, 430, 387, 349, 314, 282, 254, 229, 206, 185, 167, 150, 135}
	for _, facility := range []string{"barracks", "stable", "workshop"} {
		if got := catalog.Permille[facility]; got != want {
			t.Errorf("%s training factors %v, want %v", facility, got, want)
		}
	}
	if catalog.Troops[0].Code != "obs_shield" || catalog.Troops[1].Code != "for_spear" {
		t.Fatalf("unexpected starter roster: %+v", catalog.Troops)
	}
	for _, troop := range catalog.Troops[:2] {
		if troop.BaseSeconds != 300 || troop.Upkeep != models.Unit ||
			troop.Cost.Array() != [4]int64{50000000, 40000000, 60000000, 25000000} {
			t.Errorf("opening costs differ: %+v", troop)
		}
	}
	for _, troop := range catalog.Troops[2:] {
		if troop.UnitClass != 3 || troop.Facility != "stable" || troop.BaseSeconds != 480 || troop.Upkeep != 2*models.Unit ||
			troop.Cost.Array() != [4]int64{80000000, 55000000, 85000000, 50000000} {
			t.Errorf("cavalry terms differ: %+v", troop)
		}
	}
	for _, tc := range []struct {
		name string
		edit func([]mistTroopDefinition)
	}{
		{"duplicate code", func(troops []mistTroopDefinition) { troops[1].Code = troops[0].Code }},
		{"other faction", func(troops []mistTroopDefinition) { troops[0].Faction = "forest" }},
		{"unknown faction", func(troops []mistTroopDefinition) { troops[0].Faction = "other" }},
		{"unknown facility", func(troops []mistTroopDefinition) { troops[0].Facility = "farm" }},
		{"zero upkeep", func(troops []mistTroopDefinition) { troops[0].Upkeep = 0 }},
		{"zero cost", func(troops []mistTroopDefinition) { troops[0].Cost.Crop = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			troops := append([]mistTroopDefinition(nil), catalog.Troops...)
			tc.edit(troops)
			if err := validateMistStarterTroops(troops, catalog.Permille); err == nil {
				t.Fatal("invalid starter roster accepted")
			}
		})
	}
}

func TestMistTrainingFactorsRejectInvalidTable(t *testing.T) {
	rows, err := mistBuildingLevels(os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, field, value, cause string }{
		{"bad fraction", "factor", "72.99", "invalid training percent"},
		{"zero", "factor", "0.0", "invalid training percent"},
		{"too high", "factor", "100.1", "invalid training percent"},
		{"signed", "factor", "+90", "invalid training percent"},
		{"scientific notation", "factor", "9e1", "invalid training percent"},
		{"blank", "factor", "", "invalid training percent"},
		{"duplicate level", "level", "1", "duplicate training level"},
		{"level out of range", "level", "21", "invalid training level"},
		{"missing level", "code", "other", "missing training level"},
		{"wrong effect", "effect", "普通建造时间%", "invalid training level"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := append([][]string(nil), rows...)
			for i, row := range input {
				if row[2] == "barracks" && row[3] == "2" {
					input[i] = append([]string(nil), row...)
					input[i][map[string]int{"code": 2, "level": 3, "effect": 12, "factor": 13}[tc.field]] = tc.value
					break
				}
			}
			if _, err := mistTrainingFactors(input); err == nil || !strings.Contains(err.Error(), tc.cause) {
				t.Fatalf("got %v, want %q", err, tc.cause)
			}
		})
	}
}
