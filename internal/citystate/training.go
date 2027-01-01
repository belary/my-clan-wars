package citystate

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"

	"my-clan-wars/models"
)

func (s State) Upkeep() (int64, error) {
	var last int64
	total := s.ReinforcementUpkeep
	if total < 0 {
		return 0, fmt.Errorf("invalid reinforcement upkeep")
	}
	if s.TransferUpkeep < 0 || s.TransferUpkeep > math.MaxInt64-total {
		return 0, fmt.Errorf("invalid troop transfer upkeep")
	}
	total += s.TransferUpkeep
	for _, troop := range s.Garrison {
		if troop.Troop <= last || troop.Code == "" || troop.Quantity <= 0 || troop.Upkeep <= 0 ||
			troop.Quantity > (math.MaxInt64-total)/troop.Upkeep {
			return 0, fmt.Errorf("invalid garrison")
		}
		total += troop.Quantity * troop.Upkeep
		last = troop.Troop
	}
	for _, a := range s.March.All() {
		groups := a.Troops
		if len(groups) == 0 {
			groups = []models.GarrisonTroop{{Quantity: a.Quantity, Upkeep: a.Upkeep}}
		}
		for _, g := range groups {
			if g.Quantity <= 0 || g.Upkeep <= 0 || g.Quantity > (math.MaxInt64-total)/g.Upkeep {
				return 0, fmt.Errorf("invalid march upkeep")
			}
			total += g.Quantity * g.Upkeep
		}
	}
	return total, nil
}

func (s State) Reserved() int64 {
	if s.Training == nil {
		return 0
	}
	return s.Training.Reserved
}

func (s State) validateTraining() error {
	upkeep, err := s.Upkeep()
	if err != nil || len(s.Garrison) > 2 {
		return fmt.Errorf("invalid garrison")
	}
	if (upkeep > 0 || s.Training != nil) && (s.Economy.Rate.Crop < models.Unit || s.Reserved() > s.Economy.Rate.Crop-models.Unit) {
		return fmt.Errorf("invalid training crop reserve")
	}
	if a := s.Training; a != nil && (a.ID <= 0 || a.Troop <= 0 || a.Code == "" ||
		a.Quantity < 1 || a.Quantity > 20 || a.Reserved <= 0 || !a.Finish.After(a.Start) ||
		a.Start.After(s.Economy.SettledAt) || a.Finish.Before(s.Economy.SettledAt) ||
		!s.Due.Valid || s.Due.Time.After(a.Finish)) {
		return fmt.Errorf("invalid active training")
	}
	return s.validateMarch()
}

func (s *State) deriveTraining(ctx context.Context, tx *sql.Tx, city int64) error {
	if err := s.deriveGarrison(ctx, tx, city); err != nil {
		return err
	}
	return s.deriveTrainingOrder(ctx, tx, city)
}

func (s *State) deriveGarrison(ctx context.Context, tx *sql.Tx, city int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT ct.troop_type_id,t.code,ct.quantity,t.upkeep_crop_per_hour
 FROM city_troop ct LEFT JOIN cfg_troop t ON t.id=ct.troop_type_id AND t.ruleset_id=? AND t.faction_id=?
 WHERE ct.city_id=? ORDER BY ct.troop_type_id LIMIT 3`, s.Rule, s.Faction, city)
	if err != nil {
		return err
	}
	for rows.Next() {
		var troop models.GarrisonTroop
		if err = rows.Scan(&troop.Troop, &troop.Code, &troop.Quantity, &troop.Upkeep); err != nil {
			rows.Close()
			return fmt.Errorf("garrison detail: %w", err)
		}
		s.Garrison = append(s.Garrison, troop)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	return nil
}

func (s *State) deriveTrainingOrder(ctx context.Context, tx *sql.Tx, city int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT o.id,o.troop_type_id,t.code,o.quantity,o.start_at,o.finish_at,o.training_snapshot,t.upkeep_crop_per_hour,
 t.training_building_type_id,e.id
 FROM game_order o LEFT JOIN cfg_troop t ON t.id=o.troop_type_id AND t.ruleset_id=? AND t.faction_id=?
 LEFT JOIN world_event e ON e.subject_id=o.id AND e.subject_type=1 AND e.event_type=2 AND e.priority=20
 AND e.city_id=o.city_id AND e.world_id=o.world_id AND e.world_id=? AND e.due_at=o.finish_at AND e.status IN (0,2)
 WHERE o.city_id=? AND o.queue_type=2 AND o.status=0 LIMIT 2`, s.Rule, s.Faction, s.World, city)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if s.Training != nil {
			return fmt.Errorf("multiple active training orders")
		}
		a := new(models.TrainingOrder)
		var raw []byte
		var upkeep, facility, event int64
		if err = rows.Scan(&a.ID, &a.Troop, &a.Code, &a.Quantity, &a.Start, &a.Finish, &raw, &upkeep, &facility, &event); err != nil {
			return fmt.Errorf("active training detail: %w", err)
		}
		var snapshot models.TrainingSnapshot
		if err = json.Unmarshal(raw, &snapshot); err != nil {
			return err
		}
		if snapshot.Version != 1 || !snapshot.Rules.Equal(s.Published) || snapshot.Facility != facility ||
			snapshot.Level < 1 || snapshot.Level > 20 || snapshot.Permille < 1 || snapshot.Permille > 1000 ||
			snapshot.UnitSeconds <= 0 || a.Quantity < 1 || a.Quantity > 20 ||
			snapshot.UnitSeconds != (a.Finish.Unix()-a.Start.Unix())/a.Quantity ||
			(a.Finish.Unix()-a.Start.Unix())%a.Quantity != 0 ||
			upkeep <= 0 || upkeep > math.MaxInt64/a.Quantity || snapshot.Upkeep != upkeep {
			return fmt.Errorf("invalid stored training terms")
		}
		a.Reserved = upkeep * a.Quantity
		s.Training = a
	}
	return rows.Err()
}
