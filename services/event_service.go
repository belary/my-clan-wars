package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"my-clan-wars/models"
	"time"
)

func (s *GameService) ProcessOne(ctx context.Context, worldID int64) (bool, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	var city int64
	err := s.DB.QueryRowContext(ctx, "SELECT city_id FROM world_event WHERE world_id=? AND status<>1 ORDER BY due_at,priority,id LIMIT 1", worldID).Scan(&city)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	return s.processHead(ctx, worldID, city, 0, "manual")
}

// A delivery may wake a queue. Only the due database head can commit.
// target=0 is used by the scanner and synchronous catch-up.
func (s *GameService) processHead(ctx context.Context, worldID, scope, target int64, source string) (bool, error) {
	// Consume a hint once. It selects the lock pair only. The normal arrival
	// transaction still checks the event, both ordered heads and business time.
	if visit, _ := ctx.Value(scanVisitKey{}).(*scanVisit); visit != nil && (source == "scan" || source == "consumer") && target == 0 {
		h := visit.next
		visit.next = event{}
		if h.Type == 3 && h.City == scope && h.Peer > 0 {
			if s.Ready != nil {
				if err := s.Ready(ctx); err != nil {
					return false, err
				}
			}
			if source == "consumer" {
				s.count("march_consumer_hint")
			} else {
				s.count("march_scan_hint")
			}
			return s.processMarchPrerequisite(ctx, worldID, h, 0, source, 0)
		}
	}
	var probe time.Time
	if s.Observer != nil {
		probe = time.Now()
	}
	advanced, err := s.processScopedHead(ctx, worldID, scope, target, 0, source)
	var pair *pairedHead
	if errors.As(err, &pair) {
		var elapsed time.Duration
		if s.Observer != nil {
			elapsed = time.Since(probe)
			s.Observer.Duration("march_probe_"+marchSource(source), elapsed)
		}
		return s.processMarchPrerequisite(ctx, worldID, pair.event, target, source, elapsed)
	}
	if s.Observer != nil && err != nil {
		s.count("head_error_" + marchSource(source) + "_" + marchError(err))
	}
	return advanced, err
}

func (s *GameService) processScopedHead(ctx context.Context, worldID, scope, target, expected int64, source string) (bool, error) {
	advanced, err := s.processScopedEvent(ctx, worldID, scope, target, expected, source, false)
	var founding *settlementHead
	if errors.As(err, &founding) {
		return s.processScopedEvent(ctx, worldID, scope, target, founding.ID, source, true)
	}
	return advanced, err
}

func (s *GameService) processScopedEvent(ctx context.Context, worldID, scope, target, expected int64, source string, founding bool) (bool, error) {
	if s.Ready != nil {
		if err := s.Ready(ctx); err != nil {
			return false, err
		}
	}
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	turn, err := s.enterCities(ctx, worldID, scope, 0)
	if err != nil {
		return false, err
	}
	defer turn.finish(false)
	ctx = s.fencedContext(ctx, turn)
	turn.setReadOnly(true)
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	started := time.Now()
	var w world
	if founding {
		w, err = lockSettlementScope(ctx, tx, worldID, scope)
	} else {
		w, err = s.timedLock(ctx, tx, worldID, scope)
	}
	if target != 0 && (errors.Is(err, ErrUnavailable) || errors.Is(err, ErrForbidden)) {
		return false, ErrInvalid
	}
	if err != nil {
		return false, err
	}
	now, err := s.businessTime(ctx, tx)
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
			if status == 1 {
				s.count("wake_duplicate")
				if s.Observer != nil {
					s.count("head_duplicate_" + marchSource(source))
				}
			}
			return false, nil
		}
		if due.After(now) {
			return false, ErrEarly
		}
	}
	e, err := head(ctx, tx, worldID, scope, w.Code)
	if errors.Is(err, sql.ErrNoRows) {
		if s.Observer != nil {
			s.count("head_idle_" + marchSource(source))
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if e.Due.After(now) {
		if s.Observer != nil {
			s.count("head_idle_" + marchSource(source))
		}
		return false, nil
	}
	if e.Global || e.Status == 2 || (e.Retry.Valid && e.Retry.Time.After(now)) {
		return false, ErrBlocked
	}
	if expected != 0 && expected != e.ID {
		return false, ErrBacklog
	}
	if pairedEvent(e) {
		return false, &pairedHead{e}
	}
	if e.Type == settlementArrivalEvent && !founding {
		return false, &settlementHead{e.ID}
	}
	turn.setReadOnly(false)
	var newCity int64
	if w.Through.Valid && e.Due.Before(w.Through.Time) {
		err = ErrTime
	} else {
		if e.Type == settlementArrivalEvent || e.Type == settlementReturnEvent {
			newCity, err = completeSettlement(ctx, tx, worldID, w, e, now)
		} else if e.Type == caravanReturnEvent {
			err = completeCaravanReturn(ctx, tx, worldID, w, e, now)
		} else if e.Type == transferReturnEvent {
			err = completeTransferReturn(ctx, tx, e, w.State, now)
		} else if e.Type == 4 {
			err = s.completeMarchReturn(ctx, tx, worldID, scope, w, e, now)
		} else if e.Type == campArrivalEvent {
			err = s.completeCampArrival(ctx, tx, w, e, now)
		} else if e.Type == 2 {
			err = s.completeTraining(ctx, tx, worldID, scope, w, e, now)
		} else {
			err = s.completeBuilding(ctx, tx, worldID, scope, w, e, nil, now)
		}
	}
	if err == nil && scope == 0 {
		err = watermark(ctx, tx, worldID, e.Due)
	}
	if err != nil {
		tx.Rollback()
		if errors.Is(err, ErrBacklog) || Transient(err) || ctx.Err() != nil {
			return false, err
		}
		if recordErr := s.recordFailure(ctx, worldID, scope, e, err); recordErr != nil {
			return false, errors.Join(err, recordErr)
		}
		return false, err
	}
	s.count("event_precommit")
	if err = s.commitCities(ctx, tx, now, w, worldID, scope, newCity); err != nil {
		return false, err
	}
	s.count("event_committed")
	if s.Observer != nil {
		s.Observer.Duration("event_tx", time.Since(started))
		s.Observer.Duration("completion_"+source, now.Sub(e.Due))
	}
	// For an explicit wake, continue only if we settled an earlier head.
	return target == 0 || target != e.ID, nil
}

func (s *GameService) completeBuilding(ctx context.Context, tx *sql.Tx, worldID, scope int64, w world, e event, paid *paidCompletion, processed time.Time) error {
	ruleCode := w.Code
	if e.Type != 1 || e.SubjectType != 1 || e.Priority != 10 {
		return fmt.Errorf("unsupported event type or priority")
	}
	var orderWorld, city, building int64
	var level, target, status int
	var start, finish time.Time
	var code string
	var effects []byte
	var ruleset, worldRuleset int64
	err := tx.QueryRowContext(ctx, `SELECT o.world_id,o.city_id,o.building_id,o.expected_level,o.target_level,o.status,o.start_at,o.finish_at,l.effects,b.ruleset_id,w.ruleset_id,b.code FROM game_order o
 JOIN city c ON c.id=o.city_id AND c.world_id=o.world_id `+cityRelations+`
 JOIN city_building cb ON cb.id=o.building_id AND cb.city_id=o.city_id
 JOIN cfg_building b ON b.id=cb.building_type_id AND (b.faction_id IS NULL OR b.faction_id=wp.faction_id)
 JOIN cfg_building_level l ON l.building_type_id=b.id AND l.level=o.target_level
 WHERE o.id=? AND o.queue_type=1`, e.Subject).Scan(&orderWorld, &city, &building, &level, &target, &status, &start, &finish, &effects, &ruleset, &worldRuleset, &code)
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
	effective := e.Due
	var charge sql.NullInt64
	if paid != nil {
		if ruleCode != MistRuleset || !trialFinishType(code) || paid.At.Before(start) || !paid.At.Before(finish) ||
			paid.Order != e.Subject || paid.City != city || paid.World != worldID {
			return ErrInvalid
		}
		if err = paid.verify(ctx, tx); err != nil {
			return err
		}
		effective = paid.At
		charge = sql.NullInt64{Int64: paid.Ledger, Valid: true}
	}
	if ruleCode == MistRuleset {
		if err = settleMistEvent(ctx, tx, &w, city, building, e, effective, effects); err != nil {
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
	if _, err = tx.ExecContext(ctx, "UPDATE game_order SET status=1,completed_at=?,gold_ledger_id=? WHERE id=?", effective, charge, e.Subject); err != nil {
		return err
	}

	if processed.Before(effective) {
		return ErrTime
	}
	_, err = tx.ExecContext(ctx, "UPDATE world_event SET status=1,processed_at=?,retry_after=NULL,last_error='' WHERE id=?", processed, e.ID)
	if err == nil && ruleCode == MistRuleset {
		return w.State.Save(ctx, tx, city, true)
	}
	return err
}

// The failed business transaction has rolled back. Retry metadata takes the same world lock.
func (s *GameService) recordFailure(ctx context.Context, worldID, scope int64, failed event, cause error) error {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var w world
	if pairedEvent(failed) {
		w, _, _, err = lockMistPair(ctx, tx, worldID, failed.City, failed.Peer)
		if err == nil {
			peer, peerErr := head(ctx, tx, worldID, failed.Peer, w.Code)
			if errors.Is(peerErr, sql.ErrNoRows) {
				return nil
			}
			if peerErr != nil {
				return peerErr
			}
			if peer.ID != failed.ID || peer.Status != 0 || peer.Retries != failed.Retries {
				return nil
			}
		}
	} else {
		w, err = lockScope(ctx, tx, worldID, scope)
	}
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
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return err
	}
	status := 0
	if current.Retries+1 >= 3 {
		status = 2
	}
	message := []rune(cause.Error())
	if len(message) > 1024 {
		message = message[:1024]
	}
	_, err = tx.ExecContext(ctx, "UPDATE world_event SET retry_count=retry_count+1,retry_after=?,last_error=?,status=? WHERE id=?", now.Add(time.Second), string(message), status, failed.ID)
	if err != nil {
		return err
	}
	if err = s.commitAt(ctx, tx, now); err != nil {
		return err
	}
	if status == 2 {
		s.count("event_terminal")
		slog.Error("terminal event blocks queue", "world", worldID, "city", scope, "event", failed.ID, "order", failed.Subject, "attempts", current.Retries+1, "cause", string(message))
	}
	return nil
}
