package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"my-clan-wars/internal/citystate"
)

// SetTrainingIntake is an administrative service operation. It takes the same
// world maintenance lock used by publishing, and has no player HTTP route.
func (s *GameService) SetTrainingIntake(ctx context.Context, worldID int64, enabled bool) error {
	if worldID <= 0 {
		return ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var rule int64
	var code string
	var status, published int
	err = tx.QueryRowContext(ctx, `SELECT w.ruleset_id,r.code,w.status,r.status
 FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE w.id=? FOR UPDATE OF w`, worldID).Scan(&rule, &code, &status, &published)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUnavailable
	}
	if err != nil {
		return err
	}
	if code != MistRuleset || published != 1 {
		return ErrInvalid
	}
	if enabled {
		if status != 1 {
			return ErrUnavailable
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cfg_building_level l
 JOIN cfg_building b ON b.id=l.building_type_id
 WHERE b.ruleset_id=? AND b.code IN ('barracks','stable','workshop')
 AND JSON_EXTRACT(l.effects,'$.train_permille') BETWEEN 1 AND 1000`, rule).Scan(&n); err != nil {
			return err
		}
		if n != 60 {
			return fmt.Errorf("published training factors incomplete")
		}
		rows, err := tx.QueryContext(ctx, "SELECT id,code FROM cfg_faction WHERE ruleset_id=? ORDER BY id", rule)
		if err != nil {
			return err
		}
		type faction struct {
			id   int64
			code string
		}
		var factions []faction
		for rows.Next() {
			var f faction
			if err = rows.Scan(&f.id, &f.code); err != nil {
				rows.Close()
				return err
			}
			factions = append(factions, f)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		if len(factions) != 2 {
			return fmt.Errorf("published training factions incomplete")
		}
		expected := map[string][2]string{"obsidian": {"obs_shield", "obs_light_cav"}, "forest": {"for_spear", "for_light_cav"}}
		for _, f := range factions {
			configs, err := trainingConfigs(ctx, tx, citystate.State{Rule: rule, Faction: f.id})
			if err != nil {
				return err
			}
			if len(configs) != 2 || configs[0].definition.Code != expected[f.code][0] || configs[1].definition.Code != expected[f.code][1] {
				return fmt.Errorf("published training roster incomplete")
			}
			for _, config := range configs {
				if _, err := prepareMistTrainingTerms(config.definition, 1000, 1); err != nil {
					return err
				}
			}
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE game_world SET training_enabled=? WHERE id=?", enabled, worldID); err != nil {
		return err
	}
	return tx.Commit()
}
