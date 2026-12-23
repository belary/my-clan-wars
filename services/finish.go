package services

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var (
	ErrFinishDisabled   = errors.New("gold spending disabled")
	ErrFinishType       = errors.New("unsupported building")
	ErrGoldFunds        = errors.New("insufficient gold")
	ErrQuoteChanged     = errors.New("quote changed")
	ErrBalanceChanged   = errors.New("gold balance changed")
	ErrPaymentUncertain = errors.New("check original payment result")
)

type FinishTarget struct{ World, Player, City, Order int64 }
type FinishCommand struct {
	Request, Version string
	Price, Balance   int64
}
type FinishQuote struct {
	Order     int64     `json:"order_id,string"`
	Building  int64     `json:"building_id,string"`
	Code      string    `json:"building_code"`
	Level     int       `json:"current_level"`
	Target    int       `json:"target_level"`
	Finish    time.Time `json:"finish_at"`
	Remaining int64     `json:"remaining_seconds"`
	Available bool      `json:"available"`
	Reason    string    `json:"reason"`
	Version   string    `json:"quote_version"`
	Price     int64     `json:"price,string"`
	Balance   int64     `json:"balance,string"`
	After     *int64    `json:"balance_after,string"`
}

type FinishResult struct {
	Result    string     `json:"result"`
	Order     int64      `json:"order_id,string"`
	Charged   int64      `json:"charged,string"`
	Ledger    int64      `json:"gold_ledger_id,string,omitempty"`
	Balance   *int64     `json:"balance,string,omitempty"`
	Completed *time.Time `json:"completed_at,omitempty"`
	Saved     int64      `json:"saved_seconds,omitempty"`
}

type finishOrder struct {
	FinishQuote
	completed sql.NullTime
	ledger    sql.NullInt64
}

func (t FinishTarget) readOrder(ctx context.Context, tx *sql.Tx) (finishOrder, error) {
	var o finishOrder
	o.Order = t.Order
	err := tx.QueryRowContext(ctx, `SELECT o.building_id,b.code,o.expected_level,o.target_level,o.finish_at,o.completed_at,o.gold_ledger_id
 FROM game_order o JOIN city_building cb ON cb.id=o.building_id AND cb.city_id=o.city_id
 JOIN cfg_building b ON b.id=cb.building_type_id
 JOIN game_world w ON w.id=o.world_id AND w.ruleset_id=b.ruleset_id
 JOIN cfg_ruleset r ON r.id=w.ruleset_id AND r.code=?
 WHERE o.world_id=? AND o.city_id=? AND o.id=? AND o.queue_type=1`, MistRuleset, t.World, t.City, t.Order).
		Scan(&o.Building, &o.Code, &o.Level, &o.Target, &o.Finish, &o.completed, &o.ledger)
	if errors.Is(err, sql.ErrNoRows) {
		return o, ErrForbidden
	}
	return o, err
}

func (o finishOrder) result() FinishResult {
	r := FinishResult{Order: o.Order, Result: "pending"}
	if o.completed.Valid {
		r.Completed = &o.completed.Time
		r.Result = "completed_naturally"
		if o.ledger.Valid {
			r.Result = "already_paid"
		}
	}
	return r
}

func (s *GameService) readFinish(ctx context.Context, t FinishTarget, fn func(*sql.Tx, int64, finishOrder) error) error {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return err
	}
	o, err := t.readOrder(ctx, tx)
	if err != nil {
		return err
	}
	return fn(tx, member, o)
}

func blockedFinish(e event, now time.Time) bool {
	return e.Global || e.Status != 0 || e.Retry.Valid && e.Retry.Time.After(now)
}

func (s *GameService) FinishQuote(ctx context.Context, t FinishTarget) (q FinishQuote, err error) {
	err = s.readFinish(ctx, t, func(tx *sql.Tx, member int64, o finishOrder) error {
		var w world
		var enabled bool
		var balance int64
		err := tx.QueryRowContext(ctx, `SELECT w.status,w.speed_multiplier,w.start_at,w.end_at,s.settled_at,
 COALESCE(g.balance,0),COALESCE((SELECT spend_enabled AND quote_version=? AND grant_batch=? FROM world_gold_policy
 WHERE world_id=w.id ORDER BY revision DESC LIMIT 1),0)
 FROM game_world w JOIN city_mist_stock s ON s.world_id=w.id AND s.city_id=? AND s.world_player_id=?
 LEFT JOIN gold_wallet g ON g.world_id=w.id AND g.world_player_id=s.world_player_id WHERE w.id=?`,
			trialQuoteVersion, trialGrantBatch, t.City, member, t.World).Scan(&w.Status, &w.Speed, &w.Start, &w.End, &w.Through, &balance, &enabled)
		if err != nil {
			return err
		}
		e, err := head(ctx, tx, t.World, t.City, MistRuleset)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		ref, err := s.businessTime(ctx, tx)
		if err != nil {
			return err
		}
		now := ref.Truncate(time.Second)
		paymentEvent, eventErr := t.payableEvent(ctx, tx, e, now)
		if eventErr != nil && !errors.Is(eventErr, ErrBlocked) {
			return eventErr
		}
		q = o.FinishQuote
		q.Balance, q.Version, q.Price = balance, trialQuoteVersion, trialFinishCoins
		q.Remaining = max(0, q.Finish.Unix()-now.Unix())
		switch {
		case o.completed.Valid:
			q.Reason = o.result().Result
			q.Remaining = 0
		case w.commandAt(now) != nil:
			q.Reason = "world_unavailable"
		case q.Remaining == 0:
			q.Reason = "settling"
		case !trialFinishType(q.Code):
			q.Reason = "unsupported_building"
		case !enabled:
			q.Reason = "finish_disabled"
		case eventErr != nil || !paymentEvent.Due.Equal(q.Finish):
			q.Reason = "queue_blocked"
		case balance < q.Price:
			q.Reason = "insufficient_gold"
		default:
			after := balance - q.Price
			q.After = &after
			q.Available = true
		}
		return nil
	})
	return
}

func (s *GameService) FinishResult(ctx context.Context, t FinishTarget, request string) (out FinishResult, err error) {
	err = s.readFinish(ctx, t, func(tx *sql.Tx, member int64, o finishOrder) error {
		if request != "" {
			if !validRequestID(request) {
				return ErrInvalid
			}
			found, e := t.receipt(ctx, tx, member, buildKey{id: request}, &out)
			if found || e != nil {
				return e
			}
		}
		out = o.result()
		return nil
	})
	return
}

func (s *GameService) FinishNow(ctx context.Context, t FinishTarget, c FinishCommand) (FinishResult, error) {
	var out FinishResult
	key, err := t.key(c)
	if err != nil {
		return out, err
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	for n := 0; n <= s.MaxCatchup; n++ {
		result, due, err := s.finishAttempt(ctx, t, c, key)
		if errors.Is(err, errCommandRace) {
			err = s.readWinner(ctx, func(tx *sql.Tx) (bool, error) {
				member, _, e := authorize(ctx, tx, t.World, t.Player, t.City)
				if e != nil {
					return false, e
				}
				return t.receipt(ctx, tx, member, key, &out)
			})
			return out, err
		}
		if err != nil || due == 0 {
			return result, err
		}
		if n == s.MaxCatchup {
			return out, ErrBacklog
		}
		// Roll back before catch-up. A concurrent Worker may already have
		// finished this event. The explicit ID prevents draining its successor.
		if _, err = s.processHead(ctx, t.World, t.City, due, "catchup"); err != nil {
			return out, err
		}
	}
	return out, ErrBacklog
}
