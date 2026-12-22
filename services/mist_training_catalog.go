package services

import (
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"my-clan-wars/models"
)

const mistTrainingFacilityLevels = 20

type mistTroopDefinition struct {
	Code, Name, Faction, Facility string
	UnitClass, RequiredLevel      int
	Cost                          models.Goods
	BaseSeconds, Upkeep           int64
	Attack, Defense, Speed        int
	Carry                         int64
}

type mistTrainingCatalog struct {
	Permille map[string][mistTrainingFacilityLevels]int64
	Troops   []mistTroopDefinition
}

// prepareMistTraining produces the data for a new ruleset. Stage B will bind
// the faction and facility codes to database IDs during publication.
func prepareMistTraining(dir fs.FS) (mistTrainingCatalog, error) {
	levels, err := mistBuildingLevels(dir)
	if err != nil {
		return mistTrainingCatalog{}, err
	}
	permille, err := mistTrainingFactors(levels)
	if err != nil {
		return mistTrainingCatalog{}, err
	}
	const unit = models.Unit
	cost := models.GoodsFrom([4]int64{50 * unit, 40 * unit, 60 * unit, 25 * unit})
	troops := []mistTroopDefinition{
		{Code: "obs_shield", Name: "岩盾卫", Faction: "obsidian", Facility: "barracks", UnitClass: 1, RequiredLevel: 1,
			Cost: cost, BaseSeconds: 300, Upkeep: unit, Attack: 26, Defense: 42, Speed: 6, Carry: 24 * unit},
		{Code: "for_spear", Name: "枝矛手", Faction: "forest", Facility: "barracks", UnitClass: 1, RequiredLevel: 1,
			Cost: cost, BaseSeconds: 300, Upkeep: unit, Attack: 32, Defense: 34, Speed: 7, Carry: 28 * unit},
	}
	if err := validateMistStarterTroops(troops, permille); err != nil {
		return mistTrainingCatalog{}, err
	}
	return mistTrainingCatalog{Permille: permille, Troops: troops}, nil
}

func mistTrainingFactors(levels [][]string) (map[string][mistTrainingFacilityLevels]int64, error) {
	effectName := map[string]string{"barracks": "步兵训练时间%", "stable": "骑兵训练时间%", "workshop": "工坊训练时间%"}
	result := make(map[string][mistTrainingFacilityLevels]int64, len(effectName))
	for _, row := range levels {
		if len(row) <= 13 {
			return nil, fmt.Errorf("incomplete building level row")
		}
		code := row[2]
		effect, ok := effectName[code]
		if !ok {
			continue
		}
		values := result[code]
		level, err := strconv.Atoi(row[3])
		if err != nil || level < 1 || level > len(values) || row[12] != effect {
			return nil, fmt.Errorf("invalid training level %s %q", code, row[3])
		}
		if values[level-1] != 0 {
			return nil, fmt.Errorf("duplicate training level %s %d", code, level)
		}
		p, err := mistTrainingPermille(row[13])
		if err != nil {
			return nil, fmt.Errorf("%s level %d: %w", code, level, err)
		}
		values[level-1] = p
		result[code] = values
	}
	for _, code := range []string{"barracks", "stable", "workshop"} {
		for level, p := range result[code] {
			if p == 0 {
				return nil, fmt.Errorf("missing training level %s %d", code, level+1)
			}
		}
	}
	return result, nil
}

func mistTrainingPermille(value string) (int64, error) {
	invalid := fmt.Errorf("invalid training percent %q", value)
	whole, fraction, hasFraction := strings.Cut(value, ".")
	if len(whole) < 1 || len(whole) > 3 || strings.Trim(whole, "0123456789") != "" {
		return 0, invalid
	}
	part, _ := strconv.ParseInt(whole, 10, 64) // At most three ASCII digits.
	p := part * 10
	if hasFraction {
		if len(fraction) != 1 || fraction[0] < '0' || fraction[0] > '9' {
			return 0, invalid
		}
		p += int64(fraction[0] - '0')
	}
	if p < 1 || p > 1000 {
		return 0, invalid
	}
	return p, nil
}

func validateMistStarterTroops(troops []mistTroopDefinition, facilities map[string][mistTrainingFacilityLevels]int64) error {
	expectedFaction := map[string]string{"obs_shield": "obsidian", "for_spear": "forest"}
	if len(troops) != len(expectedFaction) {
		return fmt.Errorf("expected one starter troop per mist faction")
	}
	seen := make(map[string]bool, len(troops))
	for _, troop := range troops {
		faction, ok := expectedFaction[troop.Code]
		if !ok || seen[troop.Code] || faction != troop.Faction {
			return fmt.Errorf("invalid starter troop or faction: %s (%s)", troop.Code, troop.Faction)
		}
		seen[troop.Code] = true
		levels, ok := facilities[troop.Facility]
		if !ok || troop.Facility != "barracks" || troop.RequiredLevel != 1 || levels[0] == 0 ||
			troop.Name == "" || troop.UnitClass != 1 || troop.BaseSeconds <= 0 || troop.Upkeep <= 0 ||
			troop.Speed <= 0 || troop.Attack < 0 || troop.Defense < 0 || troop.Carry < 0 {
			return fmt.Errorf("invalid starter troop parameters: %s", troop.Code)
		}
		for _, price := range troop.Cost.Array() {
			if price <= 0 {
				return fmt.Errorf("invalid starter troop cost: %s", troop.Code)
			}
		}
	}
	return nil
}
