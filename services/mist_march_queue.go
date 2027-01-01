package services

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"my-clan-wars/internal/citycache"
	"my-clan-wars/internal/citystate"
)

type scanVisitKey struct{}
type scanVisit struct {
	admit func() error
	next  event
	wake  time.Time
}

type pairedHead struct{ event }

func (*pairedHead) Error() string { return "arrival requires both city locks" }

func lockMistPair(ctx context.Context, tx *sql.Tx, worldID, first, second int64) (world, citystate.State, citystate.State, error) {
	return lockMistPairTimed(ctx, tx, worldID, first, second, nil, nil, false)
}

func lockMistPairTimed(ctx context.Context, tx *sql.Tx, worldID, first, second int64, timer *marchTimer, turn *actorTurn, exclusive bool) (world, citystate.State, citystate.State, error) {
	var a, b citystate.State
	if first <= 0 || second <= 0 || first == second {
		return world{}, a, b, ErrInvalid
	}
	timer.step("world_lock")
	w, err := lockWorld(ctx, tx, worldID, !exclusive)
	if err != nil {
		return w, a, b, err
	}
	if exclusive {
		if err = tx.QueryRowContext(ctx, "SELECT "+citycache.Columns+" FROM game_world w WHERE w.id=?", worldID).Scan(w.Guard.Dest()...); err != nil {
			return w, a, b, err
		}
	}
	timer.step("city_lock_1")
	a, err = lockMistRecord(ctx, tx, w, worldID, min(first, second), true, turn.memory(min(first, second)))
	if err != nil {
		return w, a, b, err
	}
	timer.step("city_lock_2")
	b, err = lockMistRecord(ctx, tx, w, worldID, max(first, second), true, turn.memory(max(first, second)))
	if first > second {
		a, b = b, a
	}
	return w, a, b, err
}

func pairedEvent(e event) bool {
	return e.Type == 3 || e.Type == reinforcementReturnEvent || e.Type == caravanArrivalEvent || e.Type == transferArrivalEvent
}

func earlierEvent(a, b event) bool {
	if !a.Due.Equal(b.Due) {
		return a.Due.Before(b.Due)
	}
	if a.Priority != b.Priority {
		return a.Priority < b.Priority
	}
	return a.ID < b.ID
}

// The caller has released its original locks. Each iteration chooses a
// strictly earlier dependency and releases both city locks before following it.
func (s *GameService) processMarchPrerequisite(ctx context.Context, worldID int64, e event, target int64, source string, probe time.Duration) (bool, error) {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	for range s.MaxCatchup {
		prior, err := s.marchPrerequisite(ctx, worldID, e, source, probe)
		probe = 0
		if err != nil {
			return false, err
		}
		if prior.ID == 0 {
			return target == 0 || target != e.ID, nil
		}
		if pairedEvent(prior) {
			e = prior
			continue
		}
		return s.processScopedHead(ctx, worldID, prior.City, 0, prior.ID, source)
	}
	return false, ErrBacklog
}

func (s *GameService) marchPrerequisite(ctx context.Context, worldID int64, e event, source string, probe time.Duration) (next event, resultErr error) {
	var timer *marchTimer
	if e.Type == 3 {
		timer = s.startMarch(worldID, e, source, probe)
	}
	turn, err := s.enterCities(ctx, worldID, e.City, e.Peer)
	if err != nil {
		return event{}, err
	}
	committed := false
	defer func() { turn.finish(committed) }()
	ctx = s.fencedContext(ctx, turn)
	begin := s.DB.BeginTx
	var conn *sql.Conn
	if timer != nil {
		defer func() { timer.publish(s.Observer, resultErr) }()
		var err error
		conn, err = s.DB.Conn(ctx)
		if err != nil {
			return event{}, err
		}
		defer func() {
			if conn != nil {
				conn.Close()
			}
		}()
		begin = conn.BeginTx
		timer.step("begin")
	}
	tx, err := begin(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return event{}, err
	}
	defer tx.Rollback()
	if timer != nil {
		defer func() {
			if resultErr != nil {
				timer.stop(marchError(resultErr))
			}
		}()
	}
	var siege bool
	if e.Type == 3 {
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM army_march WHERE world_id=? AND id=? AND (terms_snapshot->>'$.mode'='siege' OR return_city_id IS NOT NULL))`, worldID, e.Subject).Scan(&siege)
		if err != nil {
			return event{}, err
		}
	}
	w, main, peer, err := lockMistPairTimed(ctx, tx, worldID, e.City, e.Peer, timer, turn, siege)
	if err != nil {
		return event{}, err
	}
	timer.step("heads")
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return event{}, err
	}
	var current event
	err = tx.QueryRowContext(ctx, `SELECT status,due_at,priority,subject_type,subject_id,retry_after,retry_count
 FROM world_event WHERE world_id=? AND id=? AND city_id=? AND peer_city_id=? AND event_type=?`,
		worldID, e.ID, e.City, e.Peer, e.Type).Scan(&current.Status, &current.Due, &current.Priority, &current.SubjectType, &current.Subject, &current.Retry, &current.Retries)
	if err == nil && current.Status == 1 {
		timer.stop("duplicate")
		noteDuplicate(ctx, worldID, e, source)
		return event{}, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return event{}, ErrBacklog
	}
	if err != nil {
		return event{}, err
	}
	subjectType := 2
	if e.Type == reinforcementReturnEvent {
		subjectType = 3
	} else if e.Type == caravanArrivalEvent {
		subjectType = caravanSubject
	} else if e.Type == transferArrivalEvent {
		subjectType = transferSubject
	}
	if w.Status != 1 || w.Speed != "1.00" || current.Status != 0 || current.SubjectType != subjectType ||
		current.Subject != e.Subject || !current.Due.Equal(e.Due) || current.Priority != e.Priority ||
		current.Due.After(now) || current.Retry.Valid && current.Retry.Time.After(now) {
		return event{}, ErrBlocked
	}
	if current.Due.Before(main.Economy.SettledAt) || current.Due.Before(peer.Economy.SettledAt) {
		return event{}, ErrTime
	}
	var prior event
	for _, city := range []int64{e.City, e.Peer} {
		h, err := head(ctx, tx, worldID, city, w.Code)
		if err != nil {
			return event{}, err
		}
		if h.ID == e.ID {
			continue
		}
		if !earlierEvent(h, e) {
			return event{}, ErrBacklog
		}
		if prior.ID == 0 || earlierEvent(h, prior) {
			prior = h
		}
	}
	if prior.ID == 0 {
		e.Retries = current.Retries
		if timer != nil {
			timer.sample.Retrying = current.Retries > 0
		}
		timer.step("verify")
		var hint event
		if e.Type == reinforcementReturnEvent {
			err = completeReinforcementReturn(ctx, tx, e, main, peer, now)
		} else if e.Type == caravanArrivalEvent {
			err = completeCaravanArrival(ctx, tx, worldID, e, peer, main, now)
		} else if e.Type == transferArrivalEvent {
			err = completeTransferArrival(ctx, tx, e, peer, main, now)
		} else {
			err = s.completeMarchArrival(ctx, tx, w, e, peer, main, now, timer, &hint, turn)
		}
		if err != nil {
			if timer != nil {
				timer.stop(marchError(err))
			}
			tx.Rollback()
			if Transient(err) || ctx.Err() != nil {
				return event{}, err
			}
			// recordFailure takes a new connection, even in a one-slot pool.
			if conn != nil {
				conn.Close()
				conn = nil
			}
			if recordErr := s.recordFailure(ctx, worldID, e.City, e, err); recordErr != nil {
				return event{}, errors.Join(err, recordErr)
			}
			return event{}, err
		}
		s.count("event_precommit")
		if err = s.commitCitiesTimed(ctx, tx, now, w, worldID, timer, e.City, e.Peer); err != nil {
			return event{}, err
		}
		committed = true
		if visit, _ := ctx.Value(scanVisitKey{}).(*scanVisit); visit != nil {
			visit.wake = time.Time{}
			if hint.City == e.City && hint.Type == 3 && hint.Status == 0 && (!hint.Retry.Valid || !hint.Retry.Time.After(now)) {
				visit.wake = hint.Due
				if !hint.Due.After(now) {
					visit.next = hint
				}
			}
		}
		s.count("event_committed")
		return event{}, nil
	}
	if prior.Global || prior.Status != 0 || prior.Retry.Valid && prior.Retry.Time.After(now) {
		// An earlier blocked event must remain at the head.
		return event{}, ErrBlocked
	}
	timer.stop("dependency")
	return prior, nil
}
