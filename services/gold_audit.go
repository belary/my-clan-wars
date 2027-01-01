package services

import (
	"context"
	"database/sql"
)

type GoldBatchAudit struct {
	Batch   string `json:"batch"`
	Members int64  `json:"members,string"`
	Coins   int64  `json:"coins,string"`
}

type GoldAudit struct {
	GoldPreview
	Batches              []GoldBatchAudit `json:"batches"`
	Wallets              int64            `json:"wallets,string"`
	Balance              int64            `json:"balance,string"`
	Credits              int64            `json:"credits,string"`
	Debits               int64            `json:"debits,string"`
	Mismatches           int64            `json:"mismatched_members,string"`
	GovernanceMismatches int64            `json:"mismatched_governance,string"`
	OrderMismatches      int64            `json:"mismatched_orders,string"`
	FirstMismatch        int64            `json:"first_mismatched_member,string,omitempty"`
}

// Compare each wallet independently so opposite errors cannot cancel out.
// Include orphaned ledger entries and check continuity from a zero opening.
// Grouping and sums use MySQL exact arithmetic. Scan fails on int64 overflow.
const governanceReceiptMatch = `cmd.command_type=7 AND cmd.effective_at=l.effective_at
    AND cmd.result->>'$.city_id'=CAST(l.city_id AS CHAR)
    AND cmd.result->>'$.version'=CAST(cmd.id AS CHAR)
    AND cmd.result->>'$.gold_ledger_id'=CAST(l.id AS CHAR)
    AND cmd.result->>'$.charged'=CAST(-l.delta AS CHAR)
    AND cmd.result->>'$.balance'=CAST(l.balance_after AS CHAR)
    AND cmd.result->>'$.effective_at'=DATE_FORMAT(l.effective_at,'%Y-%m-%dT%H:%i:%sZ')`

const goldAuditSQL = `
WITH history AS (
    SELECT l.world_player_id AS member,l.delta,l.balance_before,
        LAG(l.balance_after,1,0) OVER (PARTITION BY l.world_player_id ORDER BY l.id) AS previous,
        CASE WHEN p.revision IS NULL OR c.id IS NULL OR (l.reason IN (1,2) AND (NOT c.is_capital OR c.world_player_id<>l.world_player_id)) THEN 1
             WHEN l.reason IN (1,2) THEN
                (p.grant_enabled<>1 OR l.grant_batch<>p.grant_batch OR l.grant_batch<>? OR l.delta<>?)
             WHEN l.reason=3 THEN (p.spend_enabled<>1 OR p.quote_version<>? OR l.delta<>? OR o.id IS NULL OR cmd.id IS NULL)
             WHEN l.reason=4 THEN (p.spend_enabled<>1 OR l.delta<>? OR cmd.id IS NULL)
             ELSE 1
        END AS invalid
    FROM gold_ledger l
    LEFT JOIN world_gold_policy p ON p.world_id=l.world_id AND p.revision=l.policy_revision
    LEFT JOIN city c ON c.id=l.city_id AND c.world_id=l.world_id
    LEFT JOIN game_order o ON o.id=l.order_id AND o.world_id=l.world_id AND o.city_id=l.city_id AND o.status=1
        AND o.gold_ledger_id=l.id AND o.completed_at=l.effective_at
    LEFT JOIN command_request cmd ON cmd.world_id=l.world_id AND cmd.world_player_id=l.world_player_id
        AND cmd.request_id=l.request_id AND ((l.reason=3 AND ` + paidReceiptMatch + `)
            OR (l.reason=4 AND ` + governanceReceiptMatch + `))
    WHERE l.world_id=?
), totals AS (
    SELECT member,SUM(GREATEST(delta,0)) AS credits,SUM(GREATEST(-delta,0)) AS debits,
        MAX(invalid OR previous<>balance_before) AS invalid
    FROM history GROUP BY member
), members AS (
    SELECT world_player_id AS member FROM gold_wallet WHERE world_id=?
    UNION SELECT member FROM totals
), comparison AS (
    SELECT m.member,g.balance,t.credits,t.debits,
        (wp.id IS NULL OR g.balance IS NULL OR t.member IS NULL OR t.invalid OR g.balance<>t.credits-t.debits) AS mismatch
    FROM members m
    LEFT JOIN gold_wallet g ON g.world_id=? AND g.world_player_id=m.member
    LEFT JOIN world_player wp ON wp.world_id=? AND wp.id=m.member
    LEFT JOIN totals t ON t.member=m.member
)
SELECT COUNT(balance),COALESCE(SUM(balance),0),COALESCE(SUM(credits),0),COALESCE(SUM(debits),0),
    COALESCE(SUM(mismatch),0),COALESCE(MIN(IF(mismatch,member,NULL)),0) FROM comparison`

func (s *GameService) AuditGold(ctx context.Context, worldID int64) (GoldAudit, error) {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return GoldAudit{}, err
	}
	defer tx.Rollback()
	preview, err := previewGold(ctx, tx, worldID)
	if err != nil {
		return GoldAudit{}, err
	}
	out := GoldAudit{GoldPreview: preview, Batches: []GoldBatchAudit{}}
	err = tx.QueryRowContext(ctx, goldAuditSQL, preview.Batch, welcomeCoins(preview.Batch), trialQuoteVersion, -trialFinishCoins, -governanceCoins,
		worldID, worldID, worldID, worldID).Scan(&out.Wallets, &out.Balance, &out.Credits, &out.Debits, &out.Mismatches, &out.FirstMismatch)
	if err != nil {
		return GoldAudit{}, err
	}
	// Start from orders too: a deleted debit cannot be found by scanning the ledger.
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM game_order o
        LEFT JOIN world_event e ON e.world_id=o.world_id AND e.city_id=o.city_id AND e.event_type=1
             AND e.subject_type=1 AND e.subject_id=o.id AND e.due_at=o.finish_at AND e.status=1 AND e.processed_at>=o.completed_at
        LEFT JOIN gold_ledger l ON l.id=o.gold_ledger_id AND l.reason=3 AND l.world_id=o.world_id
             AND l.city_id=o.city_id AND l.order_id=o.id AND l.effective_at=o.completed_at
        WHERE o.world_id=? AND o.queue_type=1 AND o.status=1 AND
             (e.id IS NULL OR (o.gold_ledger_id IS NULL AND o.completed_at<>o.finish_at)
              OR (o.gold_ledger_id IS NOT NULL AND (l.id IS NULL OR o.completed_at<o.start_at OR o.completed_at>=o.finish_at)))`, worldID).Scan(&out.OrderMismatches)
	if err != nil {
		return GoldAudit{}, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM command_request cmd
        LEFT JOIN gold_ledger l ON l.world_id=cmd.world_id AND l.world_player_id=cmd.world_player_id
            AND l.request_id=cmd.request_id AND l.reason=4 AND `+governanceReceiptMatch+`
        WHERE cmd.world_id=? AND cmd.command_type=7 AND
          (COALESCE(cmd.result->>'$.charged','') NOT IN ('0',?) OR
           (cmd.result->>'$.charged'=? AND l.id IS NULL))`,
		worldID, governanceCoins, governanceCoins).Scan(&out.GovernanceMismatches)
	if err != nil {
		return GoldAudit{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT grant_batch,COUNT(DISTINCT world_player_id),SUM(delta)
        FROM gold_ledger WHERE world_id=? AND grant_batch IS NOT NULL GROUP BY grant_batch ORDER BY grant_batch`, worldID)
	if err != nil {
		return GoldAudit{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var b GoldBatchAudit
		if err = rows.Scan(&b.Batch, &b.Members, &b.Coins); err != nil {
			return GoldAudit{}, err
		}
		out.Batches = append(out.Batches, b)
	}
	return out, rows.Err()
}
