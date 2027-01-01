package services

const mistBattleWeightedVersion = "mist-battle-v3"

type marchTroopTerms struct {
	Troop    int64  `json:"troop_id,string"`
	Code     string `json:"troop_code"`
	Class    int    `json:"unit_class"`
	Quantity int64  `json:"quantity,string"`
	Attack   int    `json:"attack"`
	Defense  int    `json:"defense"`
	DefInf   int64  `json:"def_inf_x2,string"`
	DefCav   int64  `json:"def_cav_x2,string"`
	Speed    int64  `json:"speed_milli"`
	Carry    int64  `json:"carry_per_troop,string"`
	Upkeep   int64  `json:"upkeep_per_troop,string"`
}

type marchTotals struct{ Quantity, Speed, Carry, Upkeep, Inf, Cav int64 }

func totalMarchTroops(troops []marchTroopTerms) (marchTotals, error) {
	var out marchTotals
	for _, troop := range troops {
		if out.Speed == 0 {
			out.Speed = troop.Speed
		} else {
			out.Speed = min(out.Speed, troop.Speed)
		}
		attack := &out.Inf
		if troop.Class == 3 {
			attack = &out.Cav
		}
		for _, field := range []struct {
			total *int64
			per   int64
		}{
			{&out.Quantity, 1}, {&out.Carry, troop.Carry}, {&out.Upkeep, troop.Upkeep}, {attack, int64(troop.Attack)},
		} {
			value, _, err := mulDivNonnegative(troop.Quantity, field.per, 1)
			if err != nil {
				return out, err
			}
			*field.total, err = mistMarchSum(*field.total, value)
			if err != nil {
				return out, err
			}
		}
	}
	_, err := mistMarchSum(out.Inf, out.Cav)
	return out, err
}

func mistDefenseV3(code string) (int64, int64) {
	switch code {
	case "obs_shield":
		return 84, 105
	case "for_spear":
		return 68, 85
	case "obs_light_cav":
		return 44, 44
	case "for_light_cav":
		return 40, 40
	}
	return 0, 0
}

func mistCampDefenseV3(camp campDefinition) [2]int64 {
	base := 2 * camp.Quantity * camp.Defense
	if camp.Code == "bandit" {
		return [2]int64{base, 76}
	}
	return [2]int64{base, base}
}
