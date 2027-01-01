package services

import (
	"context"
	"database/sql"
	"errors"
)

// Revision zero represents a world without a published policy. Only new
// grants and new charges use these switches. Replays and reads bypass them.
type goldPolicy struct {
	Revision     int64
	Grant, Spend bool
	Batch, Quote string
}

// SetGoldSpending preserves the grant flag at the revision being changed.
// Only an audited and fully funded trial world can open spending.
func (s *GameService) SetGoldSpending(ctx context.Context, worldID, expected int64, enabled bool) (int64, error) {
	var preview GoldPreview
	var err error
	if enabled {
		var audit GoldAudit
		audit, err = s.AuditGold(ctx, worldID)
		if err != nil {
			return 0, err
		}
		preview = audit.GoldPreview
		if preview.Revision != expected {
			return 0, ErrConflict
		}
		if !preview.Grant || preview.PendingCoins != 0 || audit.Mismatches != 0 || audit.OrderMismatches != 0 || audit.GovernanceMismatches != 0 {
			return 0, ErrGoldRollout
		}
	} else {
		preview, err = s.PreviewGold(ctx, worldID)
		if err != nil {
			return 0, err
		}
		if preview.Revision != expected {
			return 0, ErrConflict
		}
	}
	p, err := s.changeGoldPolicy(ctx, worldID, expected, preview.Grant, enabled)
	return p.Revision, err
}

var ErrGoldRollout = errors.New("enable grants, complete backfill, and clear gold audit discrepancies before enabling spending")

// Read within the business transaction. The world lock serializes a policy
// change against active commands. Locking reads also avoid stale MVCC snapshots.
func readGoldPolicy(ctx context.Context, tx *sql.Tx, worldID int64) (goldPolicy, error) {
	var rule string
	err := tx.QueryRowContext(ctx, `SELECT r.code FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id
        WHERE w.id=? FOR SHARE OF w`, worldID).Scan(&rule)
	if errors.Is(err, sql.ErrNoRows) {
		return goldPolicy{}, ErrUnavailable
	}
	if err != nil {
		return goldPolicy{}, err
	}
	if rule != MistRuleset {
		return goldPolicy{}, nil
	}
	return latestGoldPolicy(ctx, tx, worldID)
}

// Caller holds a shared or exclusive lock on the matching mist world.
func latestGoldPolicy(ctx context.Context, tx *sql.Tx, worldID int64) (goldPolicy, error) {
	var p goldPolicy
	err := tx.QueryRowContext(ctx, `SELECT revision,grant_enabled,spend_enabled,grant_batch,quote_version
        FROM world_gold_policy WHERE world_id=? ORDER BY revision DESC LIMIT 1 FOR SHARE`, worldID).
		Scan(&p.Revision, &p.Grant, &p.Spend, &p.Batch, &p.Quote)
	if errors.Is(err, sql.ErrNoRows) {
		return goldPolicy{}, nil
	}
	if err != nil {
		return goldPolicy{}, err
	}
	if welcomeCoins(p.Batch) == 0 || p.Quote != trialQuoteVersion {
		return goldPolicy{}, ErrUnavailable
	}
	return p, nil
}

// Internal rollout only. Opening spend requires an already committed grant
// stage. Once open, either switch can be stopped independently.
func (s *GameService) changeGoldPolicy(ctx context.Context, worldID, expected int64, grant, spend bool) (goldPolicy, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return goldPolicy{}, err
	}
	defer tx.Rollback()
	w, err := lockScope(ctx, tx, worldID, 0)
	if err != nil {
		return goldPolicy{}, err
	}
	if w.Code != MistRuleset {
		return goldPolicy{}, ErrInvalid
	}
	old, err := latestGoldPolicy(ctx, tx, worldID)
	if err != nil {
		return goldPolicy{}, err
	}
	if expected != old.Revision {
		return goldPolicy{}, ErrConflict
	}
	if spend && !old.Spend && !old.Grant {
		return goldPolicy{}, ErrInvalid
	}
	if old.Grant == grant && old.Spend == spend {
		return old, nil
	}
	batch := old.Batch
	if batch == "" {
		batch = trialGrantBatch
	}
	next := goldPolicy{Revision: old.Revision + 1, Grant: grant, Spend: spend, Batch: batch, Quote: trialQuoteVersion}
	_, err = tx.ExecContext(ctx, `INSERT INTO world_gold_policy(world_id,revision,grant_enabled,spend_enabled,grant_batch,quote_version)
        VALUES (?,?,?,?,?,?)`, worldID, next.Revision, next.Grant, next.Spend, next.Batch, next.Quote)
	if err != nil {
		return goldPolicy{}, err
	}
	if err = tx.Commit(); err != nil {
		return goldPolicy{}, err
	}
	return next, nil
}
