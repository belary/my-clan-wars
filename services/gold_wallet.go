package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"
)

const (
	goldFounding = 1
	goldBackfill = 2
)

var errGoldIntegrity = errors.New("gold wallet or ledger inconsistent")

type GoldBalance struct {
	Balance int64 `json:"balance,string"`
}

// Gold is shared by a member's cities. Resolve the owner from the authenticated
// player in the same read as the balance, never from client-supplied member IDs.
func (s *GameService) Gold(ctx context.Context, worldID, playerID int64) (GoldBalance, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	var out GoldBalance
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(g.balance,0) FROM city c `+cityRelations+`
        JOIN cfg_ruleset r ON r.id=w.ruleset_id
        LEFT JOIN gold_wallet g ON g.world_id=w.id AND g.world_player_id=wp.id
        WHERE w.id=? AND wp.player_id=? AND r.code=? AND c.is_capital=1 AND c.status=1 AND wp.status=1 AND p.status=1`, worldID, playerID, MistRuleset).Scan(&out.Balance)
	if errors.Is(err, sql.ErrNoRows) {
		return GoldBalance{}, ErrForbidden
	}
	return out, err
}

func goldAfter(before, delta int64) (int64, error) {
	if before < 0 || delta == 0 || delta < -before || delta > math.MaxInt64-before {
		return 0, errGoldIntegrity
	}
	return before + delta, nil
}

// The caller holds the world lock and has established ownership of the
// capital in this transaction. Backfill also holds its batch cursor lock.
// A zero balance is still an existing wallet, never evidence of eligibility.
func grantWelcome(ctx context.Context, tx *sql.Tx, worldID, member, city int64, p goldPolicy, reason int, now time.Time) (bool, error) {
	if !p.Grant || p.Batch != trialGrantBatch || p.Revision < 1 || worldID < 1 || member < 1 || city < 1 || (reason != goldFounding && reason != goldBackfill) {
		return false, ErrInvalid
	}
	var before int64
	err := tx.QueryRowContext(ctx, `SELECT balance FROM gold_wallet WHERE world_id=? AND world_player_id=? FOR UPDATE`, worldID, member).Scan(&before)
	fresh := errors.Is(err, sql.ErrNoRows)
	if err != nil && !fresh {
		return false, err
	}
	var granted bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM gold_ledger WHERE world_id=? AND grant_batch=? AND world_player_id=?)`, worldID, p.Batch, member).Scan(&granted); err != nil {
		return false, err
	}
	// The welcome batch is the only credit source in this release. A wallet
	// without its receipt (or vice versa) needs investigation, not a top-up.
	if granted == fresh {
		return false, errGoldIntegrity
	}
	if granted {
		return false, nil
	}
	after, err := goldAfter(before, trialGrantCoins)
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO gold_wallet(world_id,world_player_id,balance) VALUES (?,?,?)`, worldID, member, after)
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO gold_ledger
        (world_id,world_player_id,policy_revision,reason,grant_batch,city_id,delta,balance_before,balance_after,effective_at)
        VALUES (?,?,?,?,?,?,?,?,?,?)`, worldID, member, p.Revision, reason, p.Batch, city, trialGrantCoins, before, after, now.UTC().Truncate(time.Second))
	if err != nil {
		return false, fmt.Errorf("record gold grant: %w", err)
	}
	return true, nil
}
