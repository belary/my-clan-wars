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

var (
	ErrTrainingUncertain      = errors.New("check original training request result")
	ErrTrainingPending        = errors.New("city training slot occupied")
	ErrTrainingReceiptMissing = errors.New("training receipt unavailable")
)

type TrainingCommand struct {
	Request  string
	Code     string
	Quantity int64
	Version  string
}

type TrainingReceipt struct {
	City     int64                `json:"city_id,string"`
	Order    models.TrainingOrder `json:"order"`
	Cost     models.Goods         `json:"cost"`
	Revision int64                `json:"read_rev,string"`
}

func (t TrainingTarget) trainingReceipt(ctx context.Context, tx *sql.Tx, member int64, key buildKey) (TrainingReceipt, bool, error) {
	var out TrainingReceipt
	var kind int
	var hash string
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT command_type,payload_hash,result FROM command_request
 WHERE world_id=? AND world_player_id=? AND request_id=?`, t.World, member, key.id).Scan(&kind, &hash, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if kind != 3 || key.hash != "" && key.hash != hash {
		return out, false, ErrConflict
	}
	if err = decode(raw, &out); err != nil {
		return TrainingReceipt{}, false, err
	}
	if out.City != t.City {
		return TrainingReceipt{}, false, ErrConflict
	}
	o := out.Order
	var matches bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM game_order
 WHERE id=? AND world_id=? AND city_id=? AND queue_type=2 AND order_type=3 AND troop_type_id=?
 AND quantity=? AND start_at=? AND finish_at=?)`, o.ID, t.World, t.City, o.Troop, o.Quantity, o.Start, o.Finish).Scan(&matches)
	if err != nil {
		return TrainingReceipt{}, false, err
	}
	if !matches || out.Revision < 2 || o.Reserved <= 0 {
		return TrainingReceipt{}, false, fmt.Errorf("invalid stored training receipt")
	}
	return out, true, nil
}

func (s *GameService) TrainingResult(ctx context.Context, t TrainingTarget, request string) (TrainingReceipt, error) {
	var out TrainingReceipt
	if t.check() != nil || !validRequestID(request) {
		return out, ErrInvalid
	}
	ctx, cancelDatabase := s.databaseContext(ctx)
	defer cancelDatabase()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return out, err
	}
	out, found, err := t.trainingReceipt(ctx, tx, member, buildKey{id: request})
	if err == nil && !found {
		err = ErrTrainingReceiptMissing
	}
	return out, err
}

func (s *GameService) Train(ctx context.Context, t TrainingTarget, c TrainingCommand) (TrainingReceipt, error) {
	var out TrainingReceipt
	if t.check() != nil || !validRequestID(c.Request) || !validTrainingCode(c.Code) ||
		!validRequestID(c.Version) || c.Quantity < 1 || c.Quantity > mistTrainingBatchLimit {
		return out, ErrInvalid
	}
	key, err := commandKey(c.Request, struct {
		Type        string
		World, City int64
		Code        string
		Quantity    int64
		Version     string
	}{"train", t.World, t.City, c.Code, c.Quantity, c.Version})
	if err != nil {
		return out, err
	}
	readReceipt := func(tx *sql.Tx) (bool, error) {
		member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
		if err != nil {
			return false, err
		}
		var found bool
		out, found, err = t.trainingReceipt(ctx, tx, member, key)
		return found, err
	}
	replay := func(tx *sql.Tx) (bool, error) {
		found, err := readReceipt(tx)
		if found || err != nil {
			return found, err
		}
		// mutate holds the world's shared lock. Check intake before it drives
		// catch-up, so disabled requests cannot advance the city.
		w, enabled, err := loadTrainingWorld(ctx, tx, t)
		if err == nil && (!enabled || w.Code != MistRuleset) {
			err = ErrTrainingDisabled
		}
		return false, err
	}
	commitAttempt := false
	err = s.mutate(ctx, t.World, t.City, replay, func(tx *sql.Tx, w world, at time.Time) error {
		// The city's lock protects both the detail and its projection.
		// Check the authority before resource limits, including when a
		// damaged projection no longer shows the occupied training slot.
		var pending bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM game_order WHERE city_id=? AND queue_type=2 AND status=0)", t.City).Scan(&pending); err != nil {
			return err
		}
		if pending || w.State.Training != nil {
			return ErrTrainingPending
		}
		p, err := s.makeTrainingPlan(ctx, tx, t, w.State, at, c.Code, c.Quantity)
		if err != nil {
			return err
		}
		if p.preview.Version == "" {
			return ErrPrerequisite
		}
		if p.preview.Version != c.Version {
			return ErrQuoteChanged
		}
		if !p.limit.allows(c.Quantity) {
			for i, stock := range p.settled.Balance.Array() {
				if stock < p.terms.Cost.Array()[i] {
					return ErrFunds
				}
			}
			return ErrCrop
		}
		out, err = persistMistTraining(ctx, tx, t, key, w.State, p, at)
		commitAttempt = err == nil
		return err
	})
	if errors.Is(err, errCommandRace) {
		err = s.readWinner(ctx, readReceipt)
	}
	if err != nil {
		if commitAttempt && Transient(err) && !errors.Is(err, ErrClock) && !errors.Is(err, ErrCacheGuard) {
			return TrainingReceipt{}, errors.Join(ErrTrainingUncertain, err)
		}
		return TrainingReceipt{}, err
	}
	return out, nil
}

func persistMistTraining(ctx context.Context, tx *sql.Tx, t TrainingTarget, key buildKey,
	state citystate.State, plan trainingPlan, at time.Time) (TrainingReceipt, error) {
	var out TrainingReceipt
	command, err := tx.ExecContext(ctx, `INSERT INTO command_request
 (world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result) VALUES(?,?,?,3,?,?,'{}')`,
		t.World, state.Member, key.id, key.hash, at)
	if err != nil {
		return out, commandInsertError(err)
	}
	requestID, err := command.LastInsertId()
	if err != nil {
		return out, err
	}
	cost, err := json.Marshal(plan.terms.Cost)
	if err != nil {
		return out, err
	}
	snapshot, err := json.Marshal(plan.snapshot)
	if err != nil {
		return out, err
	}
	finish := *plan.preview.Finish
	order, err := tx.ExecContext(ctx, `INSERT INTO game_order
 (world_id,city_id,queue_type,order_type,troop_type_id,quantity,cost_snapshot,training_snapshot,start_at,finish_at)
 VALUES(?,?,2,3,?,?,?,?,?,?)`, t.World, t.City, plan.config.id, plan.preview.Quantity, cost, snapshot, at, finish)
	if err != nil {
		return out, err
	}
	orderID, err := order.LastInsertId()
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO world_event
 (world_id,city_id,event_type,subject_type,subject_id,due_at,priority,publish_after)
 VALUES(?,?,2,1,?,?,20,UTC_TIMESTAMP(3))`, t.World, t.City, orderID, finish); err != nil {
		return out, err
	}
	if err = models.MistLedger(ctx, tx, t.World, t.City, 1, requestID, 1, 1, state.Economy.Balance, plan.settled.Balance, at); err != nil {
		return out, err
	}
	after := plan.settled
	balance := after.Balance.Array()
	for i, price := range plan.terms.Cost.Array() {
		balance[i] -= price
	}
	after.Balance = models.GoodsFrom(balance)
	if err = models.MistLedger(ctx, tx, t.World, t.City, 1, requestID, 2, 2, plan.settled.Balance, after.Balance, at); err != nil {
		return out, err
	}
	out = TrainingReceipt{City: t.City, Revision: state.Revision + 1, Cost: plan.terms.Cost,
		Order: models.TrainingOrder{ID: orderID, Troop: plan.config.id, Code: plan.config.definition.Code,
			Quantity: plan.preview.Quantity, Start: at, Finish: finish, Reserved: plan.terms.Upkeep}}
	state.Economy, state.Training = after, &out.Order
	if err = state.Save(ctx, tx, t.City, false); err != nil {
		return TrainingReceipt{}, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return TrainingReceipt{}, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE command_request SET result=? WHERE id=?", raw, requestID)
	return out, err
}
