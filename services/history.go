package services

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/models"
)

type CompletedOrder struct {
	models.Order
	CompletedAt time.Time `json:"completed_at"`
}
type OrderHistory struct {
	Items []CompletedOrder `json:"items"`
	Next  *string          `json:"next_before_id"`
}

// History uses the same ownership snapshot for authorization and keyset pagination.
func (s *GameService) History(ctx context.Context, worldID, playerID, cityID, before int64, limit int) (OrderHistory, error) {
	out := OrderHistory{Items: []CompletedOrder{}}
	if before < 0 || limit < 1 || limit > 100 {
		return out, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if _, _, err = authorize(ctx, tx, worldID, playerID, cityID); err != nil {
		return out, err
	}
	q := `SELECT o.id,o.building_id,o.target_level,o.status,o.start_at,o.finish_at,o.completed_at
 FROM game_order o JOIN city_building cb ON cb.id=o.building_id AND cb.city_id=o.city_id
 WHERE o.city_id=? AND o.world_id=? AND o.queue_type=1 AND o.status=1`
	args := []any{cityID, worldID}
	if before != 0 {
		q += " AND o.id<?"
		args = append(args, before)
	}
	rows, err := tx.QueryContext(sqlstats.Stage(ctx, "history"), q+" ORDER BY o.id DESC LIMIT ?", append(args, limit+1)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Items) == limit {
			next := strconv.FormatInt(out.Items[limit-1].ID, 10)
			out.Next = &next
			break
		}
		var o CompletedOrder
		if err := rows.Scan(&o.ID, &o.BuildingID, &o.TargetLevel, &o.Status, &o.StartAt, &o.FinishAt, &o.CompletedAt); err != nil {
			return out, err
		}
		out.Items = append(out.Items, o)
	}
	return out, rows.Err()
}
