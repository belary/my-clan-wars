package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

type battleReinforcement struct {
	Team     int64  `json:"team_id,string"`
	Troop    int64  `json:"troop_id,string"`
	Code     string `json:"troop_code"`
	Quantity int64  `json:"quantity,string"`
	Loss     int64  `json:"loss,string"`
}

// Caller holds the destination city. Changes to arrival, departure or roster
// also require that city lock. Reading the supplying city takes no row lock.
func addBattleReinforcement(ctx context.Context, tx *sql.Tx, city int64, s citystate.State, at time.Time, scout bool, d *battleDefenderSnapshot) error {
	var g battleDefenderTroop
	var aid battleReinforcement
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.troop_type_id,t.code,r.quantity,t.upkeep_crop_per_hour,t.defense
 FROM city_reinforcement r
 JOIN alliance l ON l.id=r.alliance_id AND l.world_id=r.world_id AND l.status=1
 JOIN alliance_member a ON a.alliance_id=l.id AND a.world_id=l.world_id AND a.world_player_id=r.source_member_id
 JOIN alliance_member b ON b.alliance_id=l.id AND b.world_id=l.world_id AND b.world_player_id=r.target_member_id
 JOIN city target ON target.id=r.target_city_id AND target.world_id=r.world_id
  AND (r.target_occupation_report_id IS NULL OR r.target_occupation_report_id=target.occupation_report_id)
 JOIN city home ON home.id=r.source_city_id AND home.world_id=r.world_id AND home.capital_owner_id=r.source_member_id
 JOIN cfg_troop t ON t.id=r.troop_type_id AND t.ruleset_id=? AND t.faction_id=? AND t.upkeep_crop_per_hour=r.upkeep
 WHERE r.world_id=? AND r.target_city_id=? AND r.target_member_id=? AND r.settled_at IS NULL
 AND r.arrival_at<=? AND r.leave_at>? AND r.quantity>0 FOR UPDATE OF r`, s.Rule, s.Faction, s.World, city, s.Member, at, at).
		Scan(&aid.Team, &g.Troop.Troop, &g.Troop.Code, &g.Troop.Quantity, &g.Troop.Upkeep, &g.Defense)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	aid.Troop, aid.Code, aid.Quantity = g.Troop.Troop, g.Troop.Code, g.Troop.Quantity
	combined, err := mistMarchSum(d.Troop.Quantity, aid.Quantity)
	if err != nil {
		return err
	}
	if scout {
		d.Troop.Quantity = combined
		return nil
	}
	groups := d.groups()
	merged := false
	for i := range groups {
		if groups[i].Troop.Troop == g.Troop.Troop {
			if groups[i].Defense != g.Defense || groups[i].Troop.Upkeep != g.Troop.Upkeep {
				return ErrInvalid
			}
			groups[i].Troop.Quantity, err = mistMarchSum(groups[i].Troop.Quantity, g.Troop.Quantity)
			if err != nil {
				return err
			}
			merged = true
			break
		}
	}
	if !merged {
		groups = append(groups, g)
		slices.SortFunc(groups, func(a, b battleDefenderTroop) int {
			if a.Troop.Troop < b.Troop.Troop {
				return -1
			}
			if a.Troop.Troop > b.Troop.Troop {
				return 1
			}
			return 0
		})
	}
	d.Troop = models.GarrisonTroop{Quantity: combined}
	d.Defense = 0
	d.Troops = groups
	d.Aid = &aid
	return nil
}

func reinforcementLoss(a battleReinforcement, groups []battleDefenderTroop) (int64, error) {
	for _, g := range groups {
		if g.Troop.Troop != a.Troop {
			continue
		}
		if a.Team <= 0 || a.Code != g.Troop.Code || a.Quantity <= 0 || a.Quantity > g.Troop.Quantity {
			return 0, ErrInvalid
		}
		aid, aidRemainder, err := mulDivNonnegative(g.Loss, a.Quantity, g.Troop.Quantity)
		if err != nil {
			return 0, err
		}
		local, localRemainder, err := mulDivNonnegative(g.Loss, g.Troop.Quantity-a.Quantity, g.Troop.Quantity)
		if err != nil {
			return 0, err
		}
		if aid+local < g.Loss && aidRemainder > localRemainder {
			aid++
		}
		return aid, nil
	}
	return 0, fmt.Errorf("missing reinforced troop in battle snapshot")
}

func saveDefenderCasualties(ctx context.Context, tx *sql.Tx, city int64, d citystate.State, groups []battleDefenderTroop, aid *battleReinforcement) ([]models.GarrisonTroop, error) {
	if aid != nil && aid.Loss > 0 {
		row, err := tx.ExecContext(ctx, `UPDATE city_reinforcement SET quantity=? WHERE id=? AND target_city_id=? AND quantity=? AND settled_at IS NULL`,
			aid.Quantity-aid.Loss, aid.Team, city, aid.Quantity)
		if err != nil {
			return nil, err
		}
		if n, err := row.RowsAffected(); err != nil || n != 1 {
			return nil, errors.Join(err, fmt.Errorf("reinforcement roster changed"))
		}
	}
	var survivors []models.GarrisonTroop
	for _, g := range d.Garrison {
		var lost int64
		for _, group := range groups {
			if group.Troop.Troop != g.Troop {
				continue
			}
			lost = group.Loss
			if aid != nil && aid.Troop == g.Troop {
				lost -= aid.Loss
			}
			break
		}
		remaining := g.Quantity - lost
		if lost < 0 || remaining < 0 {
			return nil, fmt.Errorf("invalid city defense casualty share")
		}
		if err := changeDefenderTroops(ctx, tx, city, g, remaining); err != nil {
			return nil, err
		}
		if remaining > 0 {
			g.Quantity = remaining
			survivors = append(survivors, g)
		}
	}
	return survivors, nil
}
