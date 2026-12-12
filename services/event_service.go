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
	var city int64
	err := s.DB.QueryRowContext(ctx, "SELECT city_id FROM world_event WHERE world_id=? AND status<>1 ORDER BY due_at,priority,id LIMIT 1", worldID).Scan(&city)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	return s.processScope(ctx, worldID, city)
}

func (s *GameService) processScope(ctx context.Context, worldID, scope int64) (bool, error) {
	return s.processHead(ctx, worldID, scope, 0)
}

// A delivery may wake a queue. Only the due database head can commit.
// target=0 is used by the scanner and synchronous catch-up.
func (s *GameService) processHead(ctx context.Context, worldID, scope, target int64) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	w, err := lockScope(ctx, tx, worldID, scope)
	if err != nil {
		return false, err
	}
	if w.Status != 1 || w.Speed != "1.00" {
		return false, ErrUnavailable
	}
	if target != 0 {
		var status int
		var due time.Time
		err = tx.QueryRowContext(ctx, "SELECT status,due_at FROM world_event WHERE id=? AND world_id=? AND city_id=?", target, worldID, scope).Scan(&status, &due)
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrInvalid
		}
		if err != nil {
			return false, err
		}
		if status == 1 || status == 2 {
			return false, nil
		}
		if due.After(s.now()) {
			return false, ErrEarly
		}
	}
	e, err := head(ctx, tx, worldID, scope, w.Code)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if e.Due.After(s.now()) {
		return false, nil
	}
	if e.Global || e.Status == 2 || (e.Retry.Valid && e.Retry.Time.After(s.Now().UTC())) {
		return false, ErrBlocked
	}
	if w.Through.Valid && e.Due.Before(w.Through.Time) {
		return false, ErrTime
	}
	err = s.completeBuilding(ctx, tx, worldID, scope, w.Code, e)
	if err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", s.Now().UTC(), e.ID)
	}
	if err == nil && scope == 0 {
		err = watermark(ctx, tx, worldID, e.Due)
	}
	if err != nil {
		tx.Rollback()
		if recordErr := s.recordFailure(ctx, worldID, scope, e, err); recordErr != nil {
			return false, errors.Join(err, recordErr)
		}
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	// For an explicit wake, continue only if we settled an earlier head.
	return target == 0 || target != e.ID, nil
}

func (s *GameService) completeBuilding(ctx context.Context, tx *sql.Tx, worldID, scope int64, ruleCode string, e event) error {
	if e.Type != 1 || e.SubjectType != 1 || e.Priority != 10 {
		return fmt.Errorf("unsupported event type or priority")
	}
	var orderWorld, city, building int64
	var level, target, status int
	var finish time.Time
	var effects []byte
	var ruleset, worldRuleset int64
	err := tx.QueryRowContext(ctx, `SELECT o.world_id,o.city_id,o.building_id,o.expected_level,o.target_level,o.status,o.finish_at,l.effects,b.ruleset_id,w.ruleset_id FROM game_order o
 JOIN city c ON c.id=o.city_id AND c.world_id=o.world_id `+cityRelations+`
 JOIN city_building cb ON cb.id=o.building_id AND cb.city_id=o.city_id
 JOIN cfg_building b ON b.id=cb.building_type_id AND (b.faction_id IS NULL OR b.faction_id=wp.faction_id)
 JOIN cfg_building_level l ON l.building_type_id=b.id AND l.level=o.target_level
 WHERE o.id=? AND o.queue_type=1`, e.Subject).Scan(&orderWorld, &city, &building, &level, &target, &status, &finish, &effects, &ruleset, &worldRuleset)
	if err != nil {
		return err
	}
	if (ruleCode == MistRuleset && scope != city) || orderWorld != worldID || status != 0 || !finish.Equal(e.Due) || target != level+1 || ruleset != worldRuleset {
		return fmt.Errorf("event/order invariant violated")
	}
	var actual int
	if err = tx.QueryRowContext(ctx, "SELECT level FROM city_building WHERE id=?", building).Scan(&actual); err != nil {
		return err
	}
	if actual != level {
		return fmt.Errorf("unexpected effective building level")
	}
	if ruleCode == MistRuleset {
		if err = settleMistEvent(ctx, tx, worldID, city, ruleset, e); err != nil {
			return err
		}
	} else {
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
	}
	if _, err = tx.ExecContext(ctx, "UPDATE city_building SET level=? WHERE id=?", target, building); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE game_order SET status=1,completed_at=finish_at WHERE id=?", e.Subject)
	return err
}

// The failed business transaction has rolled back. Retry metadata takes the same world lock.
func (s *GameService) recordFailure(ctx context.Context, worldID, scope int64, failed event, cause error) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	w, err := lockScope(ctx, tx, worldID, scope)
	if err != nil {
		return err
	}
	current, err := head(ctx, tx, worldID, scope, w.Code)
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

// Tick discovers due queues. A failed city never hides another city.
func (s *GameService) Tick(ctx context.Context) error {
	return s.scan(ctx, false)
}

func (s *GameService) TickLegacy(ctx context.Context) error { return s.scan(ctx, true) }

func (s *GameService) scan(ctx context.Context, legacyOnly bool) error {
	query := "SELECT DISTINCT e.world_id,e.city_id FROM world_event e JOIN game_world w ON w.id=e.world_id WHERE w.status=1 AND e.status=0 AND e.due_at<=?"
	if legacyOnly {
		query += " AND e.city_id=0"
	}
	rows, err := s.DB.QueryContext(ctx, query+" ORDER BY e.world_id,e.city_id", s.now())
	if err != nil {
		return err
	}
	type queue struct{ world, city int64 }
	var ids []queue
	for rows.Next() {
		var id queue
		if err = rows.Scan(&id.world, &id.city); err != nil {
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
			done, e := s.processScope(ctx, id.world, id.city)
			if e != nil {
				failures = append(failures, fmt.Errorf("world %d city %d: %w", id.world, id.city, e))
				break
			}
			if !done {
				break
			}
		}
	}
	return errors.Join(failures...)
}
