package services

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"reflect"
	"sort"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

// The city lock and verified durable head belong to processHead. Each
// completion settles at its original due second and commits independently.
func (s *GameService) completeTraining(ctx context.Context, tx *sql.Tx, worldID, city int64, w world, e event, processed time.Time) error {
	if w.Code != MistRuleset || city <= 0 || e.Type != 2 || e.SubjectType != 1 || e.Priority != 20 || processed.Before(e.Due) {
		return fmt.Errorf("invalid training event")
	}
	state, err := citystate.Derive(ctx, tx, city, w.State.Economy)
	if err != nil {
		return err
	}
	state.Revision = w.State.Revision
	if !reflect.DeepEqual(state, w.State) || state.World != worldID || state.Training == nil ||
		state.Training.ID != e.Subject || !state.Training.Finish.Equal(e.Due) {
		return fmt.Errorf("training details and projection disagree")
	}
	a := *state.Training
	var rawCost, rawSnapshot []byte
	var status int
	if err := tx.QueryRowContext(ctx, `SELECT cost_snapshot,training_snapshot,status FROM game_order
 WHERE id=? AND world_id=? AND city_id=? AND queue_type=2 AND order_type=3 AND gold_ledger_id IS NULL`,
		a.ID, worldID, city).Scan(&rawCost, &rawSnapshot, &status); err != nil {
		return err
	}
	var snapshot models.TrainingSnapshot
	var cost models.Goods
	if err := decode(rawSnapshot, &snapshot); err != nil {
		return err
	}
	if err := decode(rawCost, &cost); err != nil {
		return err
	}
	configs, err := trainingConfigs(ctx, tx, state)
	if err != nil {
		return err
	}
	var found bool
	for _, config := range configs {
		if config.id != a.Troop {
			continue
		}
		terms, err := prepareMistTrainingTerms(config.definition, snapshot.Permille, a.Quantity)
		if err != nil || terms.Cost != cost || terms.UnitSeconds != snapshot.UnitSeconds ||
			terms.Seconds != a.Finish.Unix()-a.Start.Unix() || terms.Upkeep != a.Reserved || status != 0 {
			return fmt.Errorf("invalid training completion terms")
		}
		found = true
	}
	if !found {
		return fmt.Errorf("training troop configuration missing")
	}
	settled, err := state.Economy.At(e.Due)
	if err != nil {
		return err
	}
	if err := models.MistLedger(ctx, tx, worldID, city, 2, e.ID, 1, 1, state.Economy.Balance, settled.Balance, e.Due); err != nil {
		return err
	}
	var quantity int64
	var index = -1
	for i, troop := range state.Garrison {
		if troop.Troop == a.Troop {
			quantity, index = troop.Quantity, i
		}
	}
	if quantity > math.MaxInt64-a.Quantity || settled.Rate.Crop < a.Reserved+models.Unit {
		return fmt.Errorf("training quantity or crop capacity overflow")
	}
	quantity += a.Quantity
	if _, err := tx.ExecContext(ctx, `INSERT INTO city_troop(city_id,troop_type_id,quantity) VALUES(?,?,?)
 ON DUPLICATE KEY UPDATE quantity=?`, city, a.Troop, quantity, quantity); err != nil {
		return err
	}
	s.count("training_garrison_written")
	if _, err := tx.ExecContext(ctx, "UPDATE game_order SET status=1,completed_at=finish_at WHERE id=? AND status=0", a.ID); err != nil {
		return err
	}
	s.count("training_order_closed")
	if _, err := tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", processed, e.ID); err != nil {
		return err
	}
	troop := models.GarrisonTroop{Troop: a.Troop, Code: a.Code, Quantity: quantity, Upkeep: snapshot.Upkeep}
	if index < 0 {
		state.Garrison = append(state.Garrison, troop)
		sort.Slice(state.Garrison, func(i, j int) bool { return state.Garrison[i].Troop < state.Garrison[j].Troop })
	} else {
		state.Garrison[index] = troop
	}
	state.Training = nil
	settled.Rate.Crop -= a.Reserved
	state.Economy = settled
	return state.Save(ctx, tx, city, false)
}
