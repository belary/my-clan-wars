package services

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Payment may finish the active building while a training event is in the
// future. Due, deferred, terminal and global heads remain barriers.
func (t FinishTarget) payableEvent(ctx context.Context, tx *sql.Tx, head event, at time.Time) (event, error) {
	if blockedFinish(head, at) || !head.Due.After(at) {
		return event{}, ErrBlocked
	}
	e := head
	if e.Type == 2 || pairedEvent(e) || e.Type == 4 || e.Type == campArrivalEvent || e.Type == transferReturnEvent {
		err := tx.QueryRowContext(ctx, `SELECT id,subject_id,event_type,subject_type,priority,status,retry_count,due_at,retry_after
 FROM world_event WHERE world_id=? AND city_id=? AND event_type=1 AND subject_type=1 AND subject_id=?`,
			t.World, t.City, t.Order).Scan(&e.ID, &e.Subject, &e.Type, &e.SubjectType, &e.Priority, &e.Status, &e.Retries, &e.Due, &e.Retry)
		if errors.Is(err, sql.ErrNoRows) {
			return event{}, ErrBlocked
		}
		if err != nil {
			return event{}, err
		}
	}
	if e.Subject != t.Order || e.Type != 1 || e.SubjectType != 1 || e.Priority != 10 || e.Status != 0 ||
		blockedFinish(e, at) || !e.Due.After(at) {
		return event{}, ErrBlocked
	}
	return e, nil
}
