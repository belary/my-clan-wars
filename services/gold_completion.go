package services

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Internal finalization only. The payment command supplies its locked UTC
// decision second and stages the debit and success receipt in this same tx.
type paidCompletion struct {
	World, Player, City, Order, Ledger int64
	Request                            string
	At                                 time.Time
}

// The result stores IDs and balance as decimal strings and the logical second
// as UTC RFC3339. Use the same checks when reconciling historical debits.
const paidReceiptMatch = `cmd.command_type=2 AND cmd.effective_at=l.effective_at
    AND cmd.result->>'$.order_id'=CAST(l.order_id AS CHAR)
    AND cmd.result->>'$.gold_ledger_id'=CAST(l.id AS CHAR)
    AND cmd.result->>'$.balance'=CAST(l.balance_after AS CHAR)
    AND cmd.result->>'$.completed_at'=DATE_FORMAT(l.effective_at,'%Y-%m-%dT%H:%i:%sZ')`

func (p paidCompletion) verify(ctx context.Context, tx *sql.Tx) error {
	member, _, err := authorize(ctx, tx, p.World, p.Player, p.City)
	if err != nil {
		return err
	}
	policy, err := latestGoldPolicy(ctx, tx, p.World)
	if err != nil {
		return err
	}
	if !policy.Spend {
		return ErrUnavailable
	}
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT l.id FROM gold_ledger l
        JOIN command_request cmd ON cmd.world_id=l.world_id AND cmd.world_player_id=l.world_player_id AND cmd.request_id=l.request_id
        JOIN gold_wallet g ON g.world_id=l.world_id AND g.world_player_id=l.world_player_id AND g.balance=l.balance_after
        WHERE l.id=? AND l.world_id=? AND l.world_player_id=? AND l.city_id=? AND l.order_id=? AND l.request_id=?
        AND l.reason=3 AND l.delta=? AND l.policy_revision=? AND l.effective_at=? AND `+paidReceiptMatch+` FOR UPDATE OF g`,
		p.Ledger, p.World, member, p.City, p.Order, p.Request, -trialFinishCoins, policy.Revision, p.At).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return errGoldIntegrity
	}
	return err
}

// Own the commit so failed attempts cannot publish a time-saving metric.
// Caller has already locked world, city, stock and wallet before taking At.
func (s *GameService) commitPaidCompletion(ctx context.Context, tx *sql.Tx, p paidCompletion) error {
	defer tx.Rollback()
	if p.City <= 0 || p.Ledger <= 0 || p.Request == "" || p.At.Nanosecond() != 0 {
		return ErrInvalid
	}
	w, err := lockScope(ctx, tx, p.World, p.City)
	if err != nil {
		return err
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return err
	}
	if p.At.After(now) {
		return ErrInvalid
	}
	if err = w.commandAt(p.At); err != nil {
		return err
	}
	e, err := head(ctx, tx, p.World, p.City, w.Code)
	if err != nil {
		return err
	}
	if !p.At.Before(e.Due) {
		return ErrInvalid
	}
	e, err = (FinishTarget{World: p.World, Player: p.Player, City: p.City, Order: p.Order}).payableEvent(ctx, tx, e, p.At)
	if err != nil {
		return err
	}
	return s.commitLockedPayment(ctx, tx, p, w, e, now)
}

// FinishNow already holds and has checked this scope and queue head.
func (s *GameService) commitLockedPayment(ctx context.Context, tx *sql.Tx, p paidCompletion, w world, e event, now time.Time) error {
	if err := s.completeBuilding(ctx, tx, p.World, p.City, w, e, &p, now); err != nil {
		return err
	}
	if err := s.commitCity(ctx, tx, now, w, p.World, p.City); err != nil {
		if errors.Is(err, ErrCacheGuard) || errors.Is(err, ErrClock) {
			return err
		}
		return errors.Join(ErrPaymentUncertain, err)
	}
	if s.Observer != nil {
		s.Observer.Duration("gold_time_saved", e.Due.Sub(p.At))
	}
	return nil
}
