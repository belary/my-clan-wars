package services

import (
	"context"
	"database/sql"
	"errors"
	"math"
)

// Keep administrative operations off the player API. Publishing grants via
// this stage's CLI can never enable spending.
func (s *GameService) SetGoldGrants(ctx context.Context, worldID, expected int64, enabled bool) (int64, error) {
	p, err := s.changeGoldPolicy(ctx, worldID, expected, enabled, false)
	return p.Revision, err
}

type GoldPreview struct {
	WorldID      int64  `json:"world_id,string"`
	Batch        string `json:"batch"`
	Revision     int64  `json:"revision,string"`
	Grant        bool   `json:"grant_enabled"`
	Spend        bool   `json:"spend_enabled"`
	Eligible     int64  `json:"eligible,string"`
	Granted      int64  `json:"granted,string"`
	PendingCoins int64  `json:"pending_coins,string"`
	Cursor       int64  `json:"cursor,string"`
}

// Same active capital and owner checks as joining. Only the original batch
// receipt, never the remaining balance, determines whether someone was paid.
const goldCandidates = ` FROM city c ` + cityRelations + `
    LEFT JOIN gold_ledger l ON l.world_id=w.id AND l.grant_batch=? AND l.world_player_id=wp.id
    WHERE wp.world_id=? AND c.is_capital=1 AND c.status=1 AND wp.status=1 AND p.status=1`

func previewGold(ctx context.Context, tx *sql.Tx, worldID int64) (GoldPreview, error) {
	out := GoldPreview{WorldID: worldID, Batch: trialGrantBatch}
	var batch, quote string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(g.revision,0),COALESCE(g.grant_enabled,0),COALESCE(g.spend_enabled,0),
        COALESCE(g.grant_batch,''),COALESCE(g.quote_version,''),COALESCE(b.last_member_id,0)
        FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id
        LEFT JOIN world_gold_policy g ON g.world_id=w.id
        LEFT JOIN gold_backfill b ON b.world_id=w.id AND b.grant_batch=g.grant_batch
        WHERE w.id=? AND r.code=? ORDER BY g.revision DESC LIMIT 1`, worldID, MistRuleset).
		Scan(&out.Revision, &out.Grant, &out.Spend, &batch, &quote, &out.Cursor)
	if errors.Is(err, sql.ErrNoRows) {
		return GoldPreview{}, ErrInvalid
	}
	if err != nil {
		return GoldPreview{}, err
	}
	if out.Revision > 0 {
		if welcomeCoins(batch) == 0 || quote != trialQuoteVersion {
			return GoldPreview{}, ErrUnavailable
		}
		out.Batch = batch
	}
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*),COUNT(l.id)"+goldCandidates, out.Batch, worldID).Scan(&out.Eligible, &out.Granted); err != nil {
		return GoldPreview{}, err
	}
	pending := out.Eligible - out.Granted
	coins := welcomeCoins(out.Batch)
	if pending > math.MaxInt64/coins {
		return GoldPreview{}, errGoldIntegrity
	}
	out.PendingCoins = pending * coins
	return out, nil
}

func (s *GameService) PreviewGold(ctx context.Context, worldID int64) (GoldPreview, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return GoldPreview{}, err
	}
	defer tx.Rollback()
	return previewGold(ctx, tx, worldID)
}

type GoldPage struct {
	Granted int   `json:"granted"`
	Cursor  int64 `json:"cursor,string"`
	Done    bool  `json:"done"`
}

// Serialize only a single batch page. Policy changes and founding take the
// exclusive world lock. Ordinary city commands can still run concurrently.
func (s *GameService) BackfillGoldPage(ctx context.Context, worldID, expected int64, limit int) (GoldPage, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	var page GoldPage
	if limit < 1 || limit > 200 || expected < 1 {
		return page, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	policy, err := readGoldPolicy(ctx, tx, worldID)
	if err != nil {
		return page, err
	}
	if !policy.Grant || policy.Spend {
		return page, ErrUnavailable
	}
	if policy.Revision != expected {
		return page, ErrConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO gold_backfill(world_id,grant_batch) VALUES(?,?) ON DUPLICATE KEY UPDATE last_member_id=last_member_id`, worldID, policy.Batch)
	if err != nil {
		return page, err
	}
	var cursor int64
	if err = tx.QueryRowContext(ctx, `SELECT last_member_id FROM gold_backfill WHERE world_id=? AND grant_batch=? FOR UPDATE`, worldID, policy.Batch).Scan(&cursor); err != nil {
		return page, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT wp.id,c.id,l.id IS NOT NULL"+goldCandidates+" AND wp.id>? ORDER BY wp.id LIMIT ?", policy.Batch, worldID, cursor, limit+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	type candidate struct {
		member, city int64
		paid         bool
	}
	var list []candidate
	for rows.Next() {
		var c candidate
		if err = rows.Scan(&c.member, &c.city, &c.paid); err != nil {
			return page, err
		}
		list = append(list, c)
	}
	if err = rows.Err(); err != nil {
		return page, err
	}
	now := s.now()
	page.Done = len(list) <= limit
	for _, c := range list[:min(limit, len(list))] {
		if !page.Done {
			page.Cursor = c.member
		}
		if c.paid {
			continue
		}
		added, err := grantWelcome(ctx, tx, worldID, c.member, c.city, policy, goldBackfill, now)
		if err != nil {
			return GoldPage{}, err
		}
		if added {
			page.Granted++
		}
	}
	// On completion reset the scan position so a later run can pick up
	// repaired or reactivated members whose IDs precede the last page.
	if _, err = tx.ExecContext(ctx, `UPDATE gold_backfill SET last_member_id=? WHERE world_id=? AND grant_batch=?`, page.Cursor, worldID, policy.Batch); err != nil {
		return GoldPage{}, err
	}
	if err = tx.Commit(); err != nil {
		return GoldPage{}, err
	}
	return page, nil
}
