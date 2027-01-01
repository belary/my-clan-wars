package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

func (s *GameService) MarketCaravans(ctx context.Context, t TrainingTarget) ([]MarketCaravan, error) {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	c, err := marketRead(ctx, tx, t)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, marketCaravanSelect+` WHERE t.world_id=? AND
 (source_city_id=? AND (source_member_id=? OR status<2)
 OR target_city_id=? AND (receiver_member_id=? OR status=0))
 ORDER BY (status<2) DESC,id DESC LIMIT 50`, c.World, c.ID, c.Member, c.ID, c.Member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MarketCaravan{}
	for rows.Next() {
		trip, err := scanMarketCaravan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, trip)
	}
	return out, rows.Err()
}

const marketCaravanSelect = `SELECT t.id,source_city_id,target_city_id,cargo,received,overflow,merchant_count,
 departed_at,arrival_at,return_at,t.status,COALESCE(receiver_occupation<>target_occupation,0) FROM mist_caravan t`

func scanMarketCaravan(row interface{ Scan(...any) error }) (MarketCaravan, error) {
	var trip MarketCaravan
	var cargo, received, overflow []byte
	if err := row.Scan(&trip.ID, &trip.Source, &trip.Target, &cargo, &received, &overflow, &trip.Merchants,
		&trip.Departure, &trip.Arrival, &trip.Return, &trip.Status, &trip.ChangedOwner); err != nil {
		return trip, err
	}
	if err := json.Unmarshal(cargo, &trip.Cargo); err != nil {
		return trip, err
	}
	if len(received) > 0 {
		if err := json.Unmarshal(received, &trip.Received); err != nil {
			return trip, err
		}
		if err := json.Unmarshal(overflow, &trip.Overflow); err != nil {
			return trip, err
		}
	}
	return trip, nil
}

func (s *GameService) MarketResult(ctx context.Context, t TrainingTarget, request string) (MarketReceipt, error) {
	var out MarketReceipt
	if !validRequestID(request) {
		return out, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	kind, _, raw, err := findMarketReceipt(ctx, tx, t, request)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (kind < marketShipmentCommand || kind > marketAcceptCommand) {
		return out, ErrUnavailable
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	for i, original := range out.Caravans {
		trip, err := scanMarketCaravan(tx.QueryRowContext(ctx, marketCaravanSelect+` WHERE t.world_id=? AND t.id=?
 AND EXISTS(SELECT 1 FROM world_player m WHERE m.world_id=t.world_id AND m.player_id=?
 AND m.id IN (t.source_member_id,t.receiver_member_id))`, t.World, original.ID, t.Player))
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return out, err
		}
		out.Caravans[i] = trip
	}
	return out, nil
}

type MarketDestination struct {
	ID   int64  `json:"id,string"`
	Name string `json:"name"`
}

func (s *GameService) MarketTarget(ctx context.Context, t TrainingTarget, x, y int) (MarketDestination, error) {
	var out MarketDestination
	if x < 0 || x >= mistMarchMapSize || y < 0 || y >= mistMarchMapSize {
		return out, ErrInvalid
	}
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	a, err := marketRead(ctx, tx, t)
	if err != nil {
		return out, err
	}
	target, _, err := loadMarchCity(ctx, tx, t.World, 0, x, y)
	if err != nil {
		return out, err
	}
	b, err := loadMarketCity(ctx, tx, t.World, target.ID)
	if err != nil {
		return out, err
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return out, err
	}
	if err := marketTransferAllowed(ctx, tx, a, b, now.Truncate(time.Second)); err != nil {
		return out, err
	}
	return MarketDestination{b.ID, b.Name}, nil
}
