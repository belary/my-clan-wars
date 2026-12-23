package services

import (
	"context"
	"database/sql"

	"my-clan-wars/internal/citystate"
)

type TrainingOptions struct {
	Enabled bool             `json:"enabled"`
	Options []TrainingOption `json:"options"`
}

// Options is private to the authenticated city. It also describes troops
// when intake is closed, so existing garrisons remain understandable.
func (s *GameService) TrainingOptions(ctx context.Context, t TrainingTarget) (TrainingOptions, error) {
	out := TrainingOptions{Options: []TrainingOption{}}
	if t.check() != nil {
		return out, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	_, faction, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return out, err
	}
	w, enabled, err := loadTrainingWorld(ctx, tx, t)
	if err != nil {
		return out, err
	}
	if w.Code != MistRuleset {
		return out, ErrInvalid
	}
	configs, err := trainingConfigs(ctx, tx, citystate.State{Rule: w.Ruleset, Faction: faction})
	if err != nil {
		return out, err
	}
	out.Enabled = enabled
	for _, config := range configs {
		out.Options = append(out.Options, config.option)
	}
	return out, nil
}
