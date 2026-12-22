package services

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"my-clan-wars/models"
)

type buildKey struct{ id, hash string }

func validRequestID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		if id[i] < 33 || id[i] > 126 {
			return false
		}
	}
	return true
}

// The field order, capitalization and numeric encoding are part of the
// persisted hash contract. Keep them independent of HTTP and future site fields.
func newBuildKey(id string, world, city, building int64, site *SiteCommand) (buildKey, error) {
	if !validRequestID(id) {
		return buildKey{}, ErrInvalid
	}
	type target struct {
		Slot        int
		Code        string
		TargetLevel int
	}
	var payload any
	if site == nil {
		payload = struct {
			Type                  string
			World, City, Building int64
		}{"upgrade", world, city, building}
	} else {
		payload = struct {
			Type        string
			World, City int64
			Site        target
		}{"build", world, city, target{site.Slot, site.Code, site.TargetLevel}}
	}
	return commandKey(id, payload)
}

func commandKey(id string, payload any) (buildKey, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return buildKey{}, err
	}
	sum := sha256.Sum256(raw)
	return buildKey{id, hex.EncodeToString(sum[:])}, nil
}

// The member must come from authorize in the same transaction as this read.
func (k buildKey) lookup(ctx context.Context, tx *sql.Tx, world, member int64, out *models.Order) (bool, error) {
	var kind int
	var hash string
	var result []byte
	err := tx.QueryRowContext(ctx, `SELECT command_type,payload_hash,result FROM command_request
        WHERE world_id=? AND world_player_id=? AND request_id=?`, world, member, k.id).Scan(&kind, &hash, &result)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if kind != 1 || hash != k.hash {
		return false, ErrConflict
	}
	var order models.Order
	if err = json.Unmarshal(result, &order); err != nil {
		return false, err
	}
	if order.ID <= 0 || order.BuildingID <= 0 || order.TargetLevel < 1 || !order.FinishAt.After(order.StartAt) {
		return false, fmt.Errorf("invalid stored build result")
	}
	*out = order
	return true, nil
}

var errCommandRace = errors.New("command already inserted")

func (s *GameService) readWinner(ctx context.Context, replay func(*sql.Tx) (bool, error)) error {
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	found, err := replay(tx)
	if err != nil {
		if errors.Is(err, ErrConflict) {
			s.count("request_conflict")
		}
		return err
	}
	if !found {
		return errCommandRace
	}
	s.count("replay")
	return nil
}
