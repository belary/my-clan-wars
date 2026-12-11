package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"my-clan-wars/models"
	"time"
)

func (s *GameService) ProcessOne(ctx context.Context, worldID int64) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	w, err := lockWorld(ctx, tx, worldID)
	if err != nil {
		return false, err
	}
	if w.Status != 1 || w.Speed != "1.00" {
		return false, ErrUnavailable
	}
	e, err := head(ctx, tx, worldID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if e.Due.After(s.now()) {
		return false, nil
	}
	if e.Status == 2 || (e.Retry.Valid && e.Retry.Time.After(s.Now().UTC())) {
		return false, ErrBlocked
	}
	if w.Through.Valid && e.Due.Before(w.Through.Time) {
		return false, ErrTime
	}
	err = s.completeBuilding(ctx, tx, worldID, e)
	if err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", s.Now().UTC(), e.ID)
	}
	if err == nil {
		err = watermark(ctx, tx, worldID, e.Due)
	}
	if err != nil {
		tx.Rollback()
		if recordErr := s.recordFailure(ctx, worldID, e, err); recordErr != nil {
			return false, errors.Join(err, recordErr)
		}
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *GameService) completeBuilding(ctx context.Context, tx *sql.Tx, worldID int64, e event) error {
	if e.Type != 1 || e.SubjectType != 1 || e.Priority != 10 {
		return fmt.Errorf("unsupported event type or priority")
	}
	var orderWorld, city, building int64
	var level, target, status int
	var finish time.Time
	var effects []byte
	var ruleset, worldRuleset int64
	err := tx.QueryRowContext(ctx, `SELECT o.world_id,o.city_id,o.building_id,o.expected_level,o.target_level,o.status,o.finish_at,l.effects,b.ruleset_id,w.ruleset_id FROM game_order o JOIN city_building cb ON cb.id=o.building_id AND cb.city_id=o.city_id JOIN cfg_building b ON b.id=cb.building_type_id JOIN cfg_building_level l ON l.building_type_id=b.id AND l.level=o.target_level JOIN game_world w ON w.id=o.world_id WHERE o.id=? AND o.queue_type=1`, e.Subject).Scan(&orderWorld, &city, &building, &level, &target, &status, &finish, &effects, &ruleset, &worldRuleset)
	if err != nil {
		return err
	}
	if orderWorld != worldID || status != 0 || !finish.Equal(e.Due) || target != level+1 || ruleset != worldRuleset {
		return fmt.Errorf("event/order invariant violated")
	}
	var actual int
	if err = tx.QueryRowContext(ctx, "SELECT level FROM city_building WHERE id=?", building).Scan(&actual); err != nil {
		return err
	}
	if actual != level {
		return fmt.Errorf("unexpected effective building level")
	}
	r, err := models.LoadResources(ctx, tx, city)
	if err != nil {
		return err
	}
	settled, err := r.At(e.Due)
	if err != nil {
		return err
	}
	after, err := applyEffects(settled, effects)
	if err != nil {
		return err
	}
	if err = models.Ledger(ctx, tx, worldID, city, 2, e.ID, 1, 1, r.Balance, settled.Balance, e.Due); err != nil {
		return err
	}
	if err = models.SaveResources(ctx, tx, city, after); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE city_building SET level=? WHERE id=?", target, building); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE game_order SET status=1,completed_at=finish_at WHERE id=?", e.Subject)
	return err
}

// The failed business transaction has rolled back. Retry metadata takes the same world lock.
func (s *GameService) recordFailure(ctx context.Context, worldID int64, failed event, cause error) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = lockWorld(ctx, tx, worldID); err != nil {
		return err
	}
	current, err := head(ctx, tx, worldID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if current.ID != failed.ID || current.Status != 0 || current.Retries != failed.Retries {
		return nil
	}
	status := 0
	if current.Retries+1 >= 3 {
		status = 2
	}
	message := []rune(cause.Error())
	if len(message) > 1024 {
		message = message[:1024]
	}
	_, err = tx.ExecContext(ctx, "UPDATE world_event SET retry_count=retry_count+1,retry_after=?,last_error=?,status=? WHERE id=?", s.Now().UTC().Add(time.Second), string(message), status, failed.ID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Tick discovers due worlds, not all cities. A blocked world does not stop other worlds.
func (s *GameService) Tick(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT e.world_id FROM world_event e JOIN game_world w ON w.id=e.world_id WHERE w.status=1 AND e.status=0 AND e.due_at<=? ORDER BY e.world_id`, s.now())
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		for n := 0; n < s.MaxCatchup; n++ {
			done, e := s.ProcessOne(ctx, id)
			if e != nil {
				failures = append(failures, fmt.Errorf("world %d: %w", id, e))
				break
			}
			if !done {
				break
			}
		}
	}
	return errors.Join(failures...)
}
