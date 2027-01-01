package services

import (
	"context"
	"database/sql"
	"fmt"
	"my-clan-wars/models"
)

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

type marchTroopRow struct {
	Troop         int64
	Code          string
	Class         int
	Initial, Live int64
}

func readMarchTroopRows(ctx context.Context, tx *sql.Tx, id int64, lock bool) ([]marchTroopRow, error) {
	query := `SELECT mt.troop_type_id,t.code,t.unit_class,mt.initial_quantity,mt.quantity
 FROM march_troop mt JOIN army_march m ON m.id=mt.march_id
 JOIN world_player wp ON wp.id=m.world_player_id AND wp.world_id=m.world_id
 LEFT JOIN cfg_troop t ON t.id=mt.troop_type_id AND t.ruleset_id=wp.ruleset_id AND t.faction_id=wp.faction_id
 WHERE mt.march_id=? ORDER BY mt.troop_type_id`
	if lock {
		query += " FOR UPDATE OF mt"
	}
	rows, err := tx.QueryContext(ctx, query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var groups []marchTroopRow
	for rows.Next() {
		var g marchTroopRow
		if err := rows.Scan(&g.Troop, &g.Code, &g.Class, &g.Initial, &g.Live); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

func verifyWeightedReceipt(ctx context.Context, tx *sql.Tx, saved MarchReceipt, terms marchSnapshot) error {
	groups, err := readMarchTroopRows(ctx, tx, saved.MarchID, false)
	if err != nil {
		return err
	}
	return checkWeightedReceipt(saved, terms, groups)
}

func checkWeightedReceipt(saved MarchReceipt, terms marchSnapshot, groups []marchTroopRow) error {
	q := saved.Preview
	totals, err := totalMarchTroops(terms.Troops)
	if err != nil {
		return err
	}
	cap := totals.Carry
	if terms.Mode == modeSiege {
		cap = 0
	}
	if terms.Formula != mistBattleWeightedVersion || q.Formula != terms.Formula ||
		len(groups) == 0 || len(groups) > 2 || len(groups) != len(terms.Troops) || len(groups) != len(q.Troops) ||
		q.Quantity != totals.Quantity || q.Speed != terms.Speed || q.Speed != totals.Speed || q.MaxCarry != cap ||
		q.TeamUpkeep != totals.Upkeep || terms.TeamUpkeep != totals.Upkeep || terms.FullCarry != totals.Carry ||
		q.AttackInf != totals.Inf || q.AttackCav != totals.Cav || q.Seconds != terms.Seconds ||
		q.Arrival.Unix()-saved.Departure.Unix() != terms.Seconds || q.ExpectedReturn.Unix()-q.Arrival.Unix() != terms.Seconds ||
		(len(groups) == 1 && saved.Code != groups[0].Code || len(groups) == 2 && saved.Code != "") {
		return fmt.Errorf("weighted march receipt differs from terms")
	}
	var last int64
	var class int
	for i, row := range groups {
		snapshot, quoted := terms.Troops[i], q.Troops[i]
		inf, cav := mistDefenseV3(row.Code)
		if row.Troop <= last || row.Troop != snapshot.Troop || row.Code != snapshot.Code || row.Class != snapshot.Class ||
			row.Class != 1 && row.Class != 3 || row.Class == class || inf == 0 || snapshot.DefInf != inf || snapshot.DefCav != cav ||
			row.Initial != snapshot.Quantity || row.Initial <= 0 || row.Live < 0 || row.Live > row.Initial ||
			snapshot.Attack <= 0 || snapshot.Speed <= 0 || snapshot.Carry <= 0 || snapshot.Upkeep <= 0 ||
			quoted.Troop != row.Troop || quoted.Code != row.Code || quoted.Quantity != row.Initial {
			return fmt.Errorf("weighted march roster differs from authority")
		}
		last, class = row.Troop, row.Class
	}
	return nil
}

func (m marchAuthority) liveRoster() []models.GarrisonTroop {
	var troops []models.GarrisonTroop
	for i, row := range m.Rows {
		if row.Live > 0 {
			troops = append(troops, models.GarrisonTroop{Troop: row.Troop, Code: row.Code, Quantity: row.Live, Upkeep: m.Terms.Troops[i].Upkeep})
		}
	}
	return troops
}
