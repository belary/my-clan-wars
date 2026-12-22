package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

func (t FinishTarget) key(c FinishCommand) (buildKey, error) {
	if !validRequestID(c.Request) || !validRequestID(c.Version) || c.Price < 0 || c.Balance < 0 || t.World <= 0 || t.City <= 0 || t.Player <= 0 || t.Order <= 0 {
		return buildKey{}, ErrInvalid
	}
	return commandKey(c.Request, struct {
		Type               string
		World, City, Order int64
		Version            string
		Price, Balance     int64
	}{"finish-now", t.World, t.City, t.Order, c.Version, c.Price, c.Balance})
}

// Authorize the member and city before calling. A result-only GET has no
// payload hash, but must still match the exact paid order in this city.
func (t FinishTarget) receipt(ctx context.Context, tx *sql.Tx, member int64, k buildKey, out *FinishResult) (bool, error) {
	var kind int
	var hash string
	var raw []byte
	var matches bool
	err := tx.QueryRowContext(ctx, `SELECT cmd.command_type,cmd.payload_hash,cmd.result,
 COALESCE(o.id=? AND o.city_id=? AND o.completed_at=cmd.effective_at AND `+paidReceiptMatch+`,0)
 FROM command_request cmd
 LEFT JOIN gold_ledger l ON l.world_id=cmd.world_id AND l.world_player_id=cmd.world_player_id AND l.request_id=cmd.request_id AND l.reason=3
 LEFT JOIN game_order o ON o.world_id=l.world_id AND o.city_id=l.city_id AND o.id=l.order_id AND o.gold_ledger_id=l.id
 WHERE cmd.world_id=? AND cmd.world_player_id=? AND cmd.request_id=?`, t.Order, t.City, t.World, member, k.id).Scan(&kind, &hash, &raw, &matches)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if kind != 2 || k.hash != "" && k.hash != hash {
		return false, ErrConflict
	}
	var r FinishResult
	if err = json.Unmarshal(raw, &r); err != nil {
		return false, err
	}
	if r.Order != t.Order {
		return false, ErrConflict
	}
	if !matches || r.Completed == nil || r.Balance == nil || r.Ledger <= 0 || r.Result != "paid" || r.Charged <= 0 {
		return false, errGoldIntegrity
	}
	*out = r
	return true, nil
}
