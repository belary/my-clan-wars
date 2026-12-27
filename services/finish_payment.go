package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/go-sql-driver/mysql"
	"time"
)

// One locked decision per transaction. A nonzero event ID requests a
// separate natural settlement, followed by a fresh authorization and quote.
func (s *GameService) finishAttempt(ctx context.Context, t FinishTarget, c FinishCommand, k buildKey) (out FinishResult, due int64, err error) {
	turn, err := s.enterCities(ctx, t.World, t.City, 0)
	if err != nil {
		return out, 0, err
	}
	defer turn.finish(false)
	defer s.releaseActorTickets(ctx, turn)
	ctx = s.fencedContext(ctx, turn)
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return out, 0, err
	}
	defer tx.Rollback()
	w, err := s.timedLock(ctx, tx, t.World, t.City)
	if err != nil {
		return out, 0, err
	}
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return out, 0, err
	}
	if found, e := t.receipt(ctx, tx, member, k, &out); found || e != nil {
		if found {
			s.count("replay")
		} else if errors.Is(e, ErrConflict) {
			s.count("request_conflict")
		}
		return out, 0, e
	}
	o, err := t.readOrder(ctx, tx)
	if err != nil {
		return out, 0, err
	}
	if o.completed.Valid {
		return o.result(), 0, nil
	}
	var balance int64
	err = tx.QueryRowContext(ctx, "SELECT balance FROM gold_wallet WHERE world_id=? AND world_player_id=? FOR UPDATE", t.World, member).Scan(&balance)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, 0, err
	}
	ref, err := s.businessTime(ctx, tx)
	if err != nil {
		return out, 0, err
	}
	at := ref.Truncate(time.Second)
	if err = w.commandAt(at); err != nil {
		return out, 0, err
	}
	e, err := head(ctx, tx, t.World, t.City, w.Code)
	if errors.Is(err, sql.ErrNoRows) {
		return out, 0, ErrBlocked
	}
	if err != nil {
		return out, 0, err
	}
	if blockedFinish(e, at) {
		return out, 0, ErrBlocked
	}
	if !e.Due.After(at) {
		return out, e.ID, nil
	}
	e, err = t.payableEvent(ctx, tx, e, at)
	if err != nil {
		return out, 0, err
	}
	if !e.Due.Equal(o.Finish) {
		return out, 0, ErrBlocked
	}
	if !trialFinishType(o.Code) {
		return out, 0, ErrFinishType
	}
	policy, err := latestGoldPolicy(ctx, tx, t.World)
	if err != nil {
		return out, 0, err
	}
	if !policy.Spend {
		return out, 0, ErrFinishDisabled
	}
	if c.Version != policy.Quote || c.Price != trialFinishCoins {
		return out, 0, ErrQuoteChanged
	}
	if balance != c.Balance {
		return out, 0, ErrBalanceChanged
	}
	if balance < trialFinishCoins {
		return out, 0, ErrGoldFunds
	}
	r, err := t.debit(ctx, tx, k, member, policy.Revision, balance, at, e.Due)
	if err != nil {
		return out, 0, err
	}
	p := paidCompletion{World: t.World, Player: t.Player, City: t.City, Order: t.Order, Ledger: r.Ledger, Request: k.id, At: at}
	if err = s.commitLockedPayment(ctx, tx, p, w, e, ref); err != nil {
		return out, 0, err
	}
	return r, 0, nil
}

func (t FinishTarget) debit(ctx context.Context, tx *sql.Tx, k buildKey, member, revision, before int64, at, due time.Time) (FinishResult, error) {
	var r FinishResult
	after, err := goldAfter(before, -trialFinishCoins)
	if err != nil {
		return r, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE gold_wallet SET balance=? WHERE world_id=? AND world_player_id=? AND balance=?`, after, t.World, member, before)
	if err != nil {
		return r, err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return r, errGoldIntegrity
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO gold_ledger(world_id,world_player_id,policy_revision,reason,city_id,order_id,request_id,delta,balance_before,balance_after,effective_at)
 VALUES(?,?,?,3,?,?,?,?,?,?,?)`, t.World, member, revision, t.City, t.Order, k.id, -trialFinishCoins, before, after, at)
	if err != nil {
		return r, commandInsertError(err)
	}
	ledger, err := res.LastInsertId()
	if err != nil {
		return r, err
	}
	r = FinishResult{Result: "paid", Order: t.Order, Charged: trialFinishCoins, Ledger: ledger, Balance: &after, Completed: &at, Saved: due.Unix() - at.Unix()}
	raw, err := json.Marshal(r)
	if err != nil {
		return r, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO command_request(world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result)
 VALUES(?,?,?,2,?,?,?)`, t.World, member, k.id, k.hash, at, raw)
	return r, commandInsertError(err)
}

func commandInsertError(err error) error {
	var dbErr *mysql.MySQLError
	if errors.As(err, &dbErr) && dbErr.Number == 1062 {
		return errCommandRace
	}
	return err
}
