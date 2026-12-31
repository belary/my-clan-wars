package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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
	rows, err := tx.QueryContext(ctx, `SELECT id,source_city_id,target_city_id,cargo,received,overflow,merchant_count,
 departed_at,arrival_at,return_at,status,COALESCE(receiver_occupation<>target_occupation,0)
 FROM mist_caravan WHERE world_id=? AND
 (source_city_id=? AND (source_member_id=? OR status<2)
 OR target_city_id=? AND (receiver_member_id=? OR status=0))
 ORDER BY (status<2) DESC,id DESC LIMIT 50`, c.World, c.ID, c.Member, c.ID, c.Member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MarketCaravan{}
	for rows.Next() {
		var trip MarketCaravan
		var cargo, received, overflow []byte
		if err := rows.Scan(&trip.ID, &trip.Source, &trip.Target, &cargo, &received, &overflow, &trip.Merchants,
			&trip.Departure, &trip.Arrival, &trip.Return, &trip.Status, &trip.ChangedOwner); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(cargo, &trip.Cargo); err != nil {
			return nil, err
		}
		if len(received) > 0 {
			if err := json.Unmarshal(received, &trip.Received); err != nil {
				return nil, err
			}
			if err := json.Unmarshal(overflow, &trip.Overflow); err != nil {
				return nil, err
			}
		}
		out = append(out, trip)
	}
	return out, rows.Err()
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
	err = json.Unmarshal(raw, &out)
	return out, err
}
