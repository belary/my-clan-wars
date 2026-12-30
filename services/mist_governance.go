package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

const (
	governanceCommand          = 7
	governanceGoldReason       = 4
	governanceCoins      int64 = 1
)

var (
	ErrGovernanceWaiting        = errors.New("free governance switch is not available yet")
	ErrGovernanceGoldDisabled   = errors.New("paid governance switching is disabled")
	ErrGovernanceReceiptMissing = errors.New("governance receipt unavailable")
)

type GovernanceCommand struct {
	Request  string `json:"request_id"`
	Mode     string `json:"mode"`
	Payment  string `json:"payment"`
	Expected *int64 `json:"expected_version,string"`
	Price    *int64 `json:"price,string"`
	Balance  *int64 `json:"balance,string"`
	Quote    string `json:"quote_version"`
}

type GovernanceQuote struct {
	Version     int64  `json:"version,string"`
	Open        bool   `json:"open"`
	GoldEnabled bool   `json:"gold_enabled"`
	Price       int64  `json:"price,string"`
	Balance     int64  `json:"balance,string"`
	Quote       string `json:"quote_version"`
}

type GovernanceReceipt struct {
	City      int64     `json:"city_id,string"`
	Previous  string    `json:"previous_mode"`
	Mode      string    `json:"mode"`
	Version   int64     `json:"version,string"`
	Effective time.Time `json:"effective_at"`
	Available time.Time `json:"switch_available_at"`
	Charged   int64     `json:"charged,string"`
	Ledger    int64     `json:"gold_ledger_id,string,omitempty"`
	Balance   *int64    `json:"balance,string,omitempty"`
}

func governanceQuoteVersion(policy goldPolicy) string {
	return fmt.Sprintf("governance-%d-%d", policy.Revision, governanceCoins)
}

func governanceBalance(ctx context.Context, tx *sql.Tx, world, member int64, lock bool) (int64, error) {
	var balance int64
	query := "SELECT balance FROM gold_wallet WHERE world_id=? AND world_player_id=?"
	if lock {
		query += " FOR UPDATE"
	}
	err := tx.QueryRowContext(ctx, query, world, member).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return balance, err
}

func (s *GameService) GovernanceQuote(ctx context.Context, t TrainingTarget) (GovernanceQuote, error) {
	var out GovernanceQuote
	if t.check() != nil {
		return out, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	w, err := lockWorld(ctx, tx, t.World, true)
	if err != nil {
		return out, err
	}
	if w.Code != MistRuleset {
		return out, ErrForbidden
	}
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return out, err
	}
	if err = tx.QueryRowContext(ctx, "SELECT governance_version FROM city_mist_stock WHERE city_id=?", t.City).Scan(&out.Version); err != nil {
		return out, err
	}
	p, err := latestGoldPolicy(ctx, tx, t.World)
	if err != nil {
		return out, err
	}
	out.Balance, err = governanceBalance(ctx, tx, t.World, member, false)
	if err != nil {
		return out, err
	}
	at, err := s.businessTime(ctx, tx)
	if err != nil {
		return out, err
	}
	out.Open = w.commandAt(at.Truncate(time.Second)) == nil
	out.GoldEnabled, out.Price, out.Quote = out.Open && p.Spend, governanceCoins, governanceQuoteVersion(p)
	return out, nil
}

func governanceReceipt(ctx context.Context, tx *sql.Tx, t TrainingTarget, key buildKey, out *GovernanceReceipt) (bool, error) {
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return false, err
	}
	var kind int
	var hash string
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT command_type,payload_hash,result FROM command_request
        WHERE world_id=? AND world_player_id=? AND request_id=?`, t.World, member, key.id).Scan(&kind, &hash, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if kind != governanceCommand || key.hash != "" && key.hash != hash {
		return false, ErrConflict
	}
	if err = json.Unmarshal(raw, out); err != nil {
		return false, err
	}
	if out.City != t.City {
		return false, ErrConflict
	}
	return true, nil
}

func (s *GameService) GovernanceResult(ctx context.Context, t TrainingTarget, request string) (GovernanceReceipt, error) {
	var out GovernanceReceipt
	if t.check() != nil || !validRequestID(request) {
		return out, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	found, err := governanceReceipt(ctx, tx, t, buildKey{id: request}, &out)
	if err == nil && !found {
		err = ErrGovernanceReceiptMissing
	}
	return out, err
}

func (s *GameService) SwitchGovernance(ctx context.Context, t TrainingTarget, c GovernanceCommand) (GovernanceReceipt, error) {
	var out GovernanceReceipt
	paid := c.Payment == "gold"
	if t.check() != nil || !validRequestID(c.Request) || !models.SelectableGovernance(c.Mode) ||
		c.Expected == nil || *c.Expected < 0 ||
		paid && (c.Price == nil || *c.Price <= 0 || c.Balance == nil || *c.Balance < 0 || !validRequestID(c.Quote)) ||
		!paid && (c.Payment != "free" || c.Price != nil || c.Balance != nil || c.Quote != "") {
		return out, ErrInvalid
	}
	key, err := commandKey(c.Request, struct {
		World, City int64
		Command     GovernanceCommand
	}{t.World, t.City, c})
	if err != nil {
		return out, err
	}
	replay := func(tx *sql.Tx) (bool, error) {
		return governanceReceipt(ctx, tx, t, key, &out)
	}
	var before int64
	var prepare func(*sql.Tx, world) error
	if paid {
		prepare = func(tx *sql.Tx, w world) error {
			var err error
			before, err = governanceBalance(ctx, tx, t.World, w.State.Member, true)
			return err
		}
	}
	err = s.mutatePrepared(ctx, t.World, t.City, replay, prepare, func(tx *sql.Tx, w world, at time.Time) error {
		state := w.State
		old := state.Governance
		if state.Player != t.Player || w.Code != MistRuleset {
			return ErrForbidden
		}
		if old.Version != *c.Expected || old.Mode == c.Mode {
			return ErrConflict
		}
		var policy goldPolicy
		charge := at.Before(old.AvailableAt())
		if charge {
			if !paid {
				return ErrGovernanceWaiting
			}
			var err error
			policy, err = latestGoldPolicy(ctx, tx, t.World)
			if err != nil {
				return err
			}
			if !policy.Spend {
				return ErrGovernanceGoldDisabled
			}
			if c.Quote != governanceQuoteVersion(policy) || *c.Price != governanceCoins {
				return ErrQuoteChanged
			}
			if before != *c.Balance {
				return ErrBalanceChanged
			}
			if before < governanceCoins {
				return ErrGoldFunds
			}
		}
		var err error
		out, err = persistGovernance(ctx, tx, t, state, key, c.Mode, at, policy, before, charge)
		return err
	})
	if errors.Is(err, errCommandRace) {
		out = GovernanceReceipt{}
		err = s.readWinner(ctx, replay)
	}
	return out, err
}

func persistGovernance(ctx context.Context, tx *sql.Tx, t TrainingTarget, state citystate.State, key buildKey,
	mode string, at time.Time, policy goldPolicy, before int64, charge bool) (GovernanceReceipt, error) {
	out := GovernanceReceipt{City: t.City, Previous: state.Governance.View().Mode, Mode: mode, Effective: at, Available: at.Add(models.GovernanceWait)}
	stock := state.Economy
	settled, err := stock.At(at)
	if err != nil {
		return out, err
	}
	insert, err := tx.ExecContext(ctx, `INSERT INTO command_request
        (world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result) VALUES(?,?,?,?,?,?,'{}')`,
		t.World, state.Member, key.id, governanceCommand, key.hash, at)
	if err != nil {
		return out, commandInsertError(err)
	}
	out.Version, err = insert.LastInsertId()
	if err != nil {
		return out, err
	}
	if charge {
		out.Ledger, out.Balance, err = debitGovernance(ctx, tx, t, state.Member, key.id, policy.Revision, before, at)
		if err != nil {
			return out, err
		}
		out.Charged = governanceCoins
	}
	if err = models.MistLedger(ctx, tx, t.World, t.City, 1, out.Version, 1, 1, stock.Balance, settled.Balance, at); err != nil {
		return out, err
	}
	sites, err := citystate.ReadSites(ctx, tx, t.City, state.Rule)
	if err != nil {
		return out, err
	}
	state.Governance = models.Governance{Mode: mode, Effective: sql.NullTime{Time: at, Valid: true}, Version: out.Version}
	state.Economy = settled
	if err = state.SetSites(sites); err != nil {
		return out, err
	}
	if err = state.Save(ctx, tx, t.City, false); err != nil {
		return out, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE command_request SET result=? WHERE id=?", raw, out.Version)
	return out, err
}

func debitGovernance(ctx context.Context, tx *sql.Tx, t TrainingTarget, member int64, request string,
	revision, before int64, at time.Time) (int64, *int64, error) {
	after, err := goldAfter(before, -governanceCoins)
	if err != nil {
		return 0, nil, err
	}
	res, err := tx.ExecContext(ctx, "UPDATE gold_wallet SET balance=? WHERE world_id=? AND world_player_id=? AND balance=?", after, t.World, member, before)
	if err != nil {
		return 0, nil, err
	}
	if n, e := res.RowsAffected(); e != nil || n != 1 {
		return 0, nil, errGoldIntegrity
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO gold_ledger(world_id,world_player_id,policy_revision,reason,city_id,request_id,delta,balance_before,balance_after,effective_at)
        VALUES(?,?,?,?,?,?,?,?,?,?)`, t.World, member, revision, governanceGoldReason, t.City, request, -governanceCoins, before, after, at)
	if err != nil {
		return 0, nil, commandInsertError(err)
	}
	ledger, err := res.LastInsertId()
	return ledger, &after, err
}
