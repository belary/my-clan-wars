package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

const (
	marketShipmentCommand = 11
	caravanArrivalEvent   = 9
	caravanReturnEvent    = 10
	caravanSubject        = 5
)

type MarketDispatch struct {
	MarketShipment
	Request string `json:"request_id"`
	Version string `json:"version"`
}

type MarketCaravan struct {
	ID           int64         `json:"id,string"`
	Source       int64         `json:"source_city_id,string"`
	Target       int64         `json:"target_city_id,string"`
	Cargo        models.Goods  `json:"cargo"`
	Received     *models.Goods `json:"received,omitempty"`
	Overflow     *models.Goods `json:"overflow,omitempty"`
	Merchants    int           `json:"merchants"`
	Departure    time.Time     `json:"departed_at"`
	Arrival      time.Time     `json:"arrival_at"`
	Return       time.Time     `json:"return_at"`
	Status       int           `json:"status"`
	ChangedOwner bool          `json:"changed_owner,omitempty"`
}

type MarketReceipt struct {
	Offer    int64           `json:"offer_id,string,omitempty"`
	Caravans []MarketCaravan `json:"caravans,omitempty"`
}

func (s *GameService) StartMarketShipment(ctx context.Context, t TrainingTarget, cmd MarketDispatch) (MarketReceipt, error) {
	var out MarketReceipt
	if t.check() != nil || cmd.Target <= 0 || cmd.Target == t.City || !validRequestID(cmd.Request) || cmd.Version == "" {
		return out, ErrInvalid
	}
	key, err := commandKey(cmd.Request, struct {
		City    int64
		Command MarketDispatch
	}{t.City, cmd})
	if err != nil {
		return out, err
	}
	err = s.marketPairWrite(ctx, t, cmd.Target, key, marketShipmentCommand, &out,
		func(ctx context.Context, tx *sql.Tx, w world, a, b marketCity, src, dst *citystate.State, at time.Time, id int64) error {
			if err := marketTransferAllowed(ctx, tx, a, b, at); err != nil {
				return err
			}
			q, err := marketQuote(ctx, tx, a, b, cmd.MarketShipment, src.Economy, at, w.End, 0)
			if err != nil {
				return err
			}
			if q.Version != cmd.Version {
				return ErrConflict
			}
			trip, err := sendCaravan(ctx, tx, id, 1, nil, a, b, src, q)
			if err != nil {
				return err
			}
			out.Caravans = []MarketCaravan{trip}
			return nil
		})
	return out, err
}

type marketPairMutation func(context.Context, *sql.Tx, world, marketCity, marketCity, *citystate.State, *citystate.State, time.Time, int64) error

func findMarketReceipt(ctx context.Context, tx *sql.Tx, t TrainingTarget, request string) (int, string, []byte, error) {
	var kind int
	var hash string
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT r.command_type,r.payload_hash,r.result
 FROM command_request r JOIN world_player m ON m.id=r.world_player_id AND m.world_id=r.world_id
 WHERE m.world_id=? AND m.player_id=? AND r.request_id=?`, t.World, t.Player, request).Scan(&kind, &hash, &raw)
	return kind, hash, raw, err
}

func (s *GameService) marketPairWrite(ctx context.Context, t TrainingTarget, peer int64, key buildKey, kind int, out *MarketReceipt, apply marketPairMutation) error {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	replay := func(tx *sql.Tx) (bool, error) {
		stored, hash, raw, err := findMarketReceipt(ctx, tx, t, key.id)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if stored != kind || hash != key.hash {
			return false, ErrConflict
		}
		return true, json.Unmarshal(raw, out)
	}
	for i := 0; i <= s.MaxCatchup; i++ {
		due, err := s.marketPairAttempt(ctx, t, peer, key, kind, out, replay, apply)
		if errors.Is(err, errCommandRace) {
			return s.readWinner(ctx, replay)
		}
		if err != nil || due.ID == 0 {
			return err
		}
		if due.Global {
			return ErrBlocked
		}
		if i == s.MaxCatchup {
			break
		}
		if _, err = s.processHead(ctx, t.World, due.City, 0, "market"); err != nil {
			return err
		}
	}
	return ErrBacklog
}

func (s *GameService) marketPairAttempt(ctx context.Context, t TrainingTarget, peer int64, key buildKey, kind int, out *MarketReceipt, replay func(*sql.Tx) (bool, error), apply marketPairMutation) (event, error) {
	turn, err := s.enterCities(ctx, t.World, t.City, peer)
	if err != nil {
		return event{}, err
	}
	committed := false
	defer func() { turn.finish(committed) }()
	defer s.releaseActorTickets(ctx, turn)
	ctx = s.fencedContext(ctx, turn)
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return event{}, err
	}
	defer tx.Rollback()
	if found, err := replay(tx); found || err != nil {
		return event{}, err
	}
	w, src, dst, err := lockMistPair(ctx, tx, t.World, t.City, peer)
	if err != nil {
		return event{}, err
	}
	if found, err := replay(tx); found || err != nil {
		return event{}, err
	}
	if src.Player != t.Player || w.Code != MistRuleset {
		return event{}, ErrForbidden
	}
	a, err := loadMarketCity(ctx, tx, t.World, t.City)
	if err != nil {
		return event{}, err
	}
	b, err := loadMarketCity(ctx, tx, t.World, peer)
	if err != nil {
		return event{}, err
	}
	if a.Player != t.Player || a.Rule != b.Rule {
		return event{}, ErrForbidden
	}
	now, err := s.businessTime(ctx, tx)
	if err != nil {
		return event{}, err
	}
	at := now.Truncate(time.Second)
	w.Through = sql.NullTime{Time: src.Economy.SettledAt, Valid: true}
	if err := w.commandAt(at); err != nil {
		return event{}, err
	}
	if at.Before(dst.Economy.SettledAt) {
		return event{}, ErrTime
	}
	var due event
	for _, city := range []int64{a.ID, b.ID} {
		h, err := head(ctx, tx, t.World, city, w.Code)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return event{}, err
		}
		if err == nil && !h.Due.After(at) && (due.ID == 0 || earlierEvent(h, due)) {
			due = h
		}
	}
	if due.ID != 0 {
		return due, nil
	}
	id, err := insertMarketCommand(ctx, tx, t.World, a.Member, key, kind, at)
	if err != nil {
		return event{}, err
	}
	if err := apply(ctx, tx, w, a, b, &src, &dst, at, id); err != nil {
		return event{}, err
	}
	if err := src.Save(ctx, tx, a.ID, false); err != nil {
		return event{}, err
	}
	if err := dst.Save(ctx, tx, b.ID, false); err != nil {
		return event{}, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return event{}, err
	}
	if err := siegeWriteOne(ctx, tx, "UPDATE command_request SET result=? WHERE id=?", raw, id); err != nil {
		return event{}, err
	}
	err = s.commitCities(ctx, tx, now, w, t.World, a.ID, b.ID)
	committed = err == nil
	return event{}, err
}

func insertMarketCommand(ctx context.Context, tx *sql.Tx, world, member int64, key buildKey, kind int, at time.Time) (int64, error) {
	row, err := tx.ExecContext(ctx, `INSERT INTO command_request(world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result)
 VALUES(?,?,?,?,?,?,'{}')`, world, member, key.id, kind, key.hash, at)
	if err != nil {
		return 0, commandInsertError(err)
	}
	return row.LastInsertId()
}

func sendCaravan(ctx context.Context, tx *sql.Tx, id int64, leg int, offer any, a, b marketCity, src *citystate.State, q MarketQuote) (MarketCaravan, error) {
	var trip MarketCaravan
	goods, _, err := q.MarketShipment.goods()
	if err != nil {
		return trip, err
	}
	settled, err := src.Economy.At(q.Departure)
	if err != nil {
		return trip, err
	}
	balance := settled.Balance.Array()
	for i, n := range goods.Array() {
		if n > balance[i] {
			return trip, ErrFunds
		}
		balance[i] -= n
	}
	if err := models.MistLedger(ctx, tx, a.World, a.ID, 1, id, 1, 1, src.Economy.Balance, settled.Balance, q.Departure); err != nil {
		return trip, err
	}
	after := models.GoodsFrom(balance)
	if err := models.MistLedger(ctx, tx, a.World, a.ID, 1, id, 2, 7, settled.Balance, after, q.Departure); err != nil {
		return trip, err
	}
	settled.Balance = after
	src.Economy = settled
	raw, err := json.Marshal(goods)
	if err != nil {
		return trip, err
	}
	row, err := tx.ExecContext(ctx, `INSERT INTO mist_caravan(world_id,command_id,leg,offer_id,source_city_id,target_city_id,source_member_id,
 target_member_id,source_occupation,target_occupation,cargo,merchant_count,capacity,speed_milli,departed_at,arrival_at,return_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, a.World, id, leg, offer, a.ID, b.ID, a.Member, b.Member, a.Occupation, b.Occupation, raw, q.Merchants, q.Capacity, q.Speed*1000, q.Departure, q.Arrival, q.Return)
	if err != nil {
		return trip, err
	}
	caravan, err := row.LastInsertId()
	if err != nil {
		return trip, err
	}
	if err := queueCaravanEvent(ctx, tx, a.World, b.ID, a.ID, caravan, caravanArrivalEvent, 40, q.Arrival); err != nil {
		return trip, err
	}
	return MarketCaravan{ID: caravan, Source: a.ID, Target: b.ID, Cargo: goods, Merchants: q.Merchants, Departure: q.Departure, Arrival: q.Arrival, Return: q.Return}, nil
}

func queueCaravanEvent(ctx context.Context, tx *sql.Tx, world, city, peer, caravan int64, kind, priority int, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO world_event(world_id,city_id,peer_city_id,event_type,subject_type,subject_id,due_at,priority,publish_after)
 VALUES(?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3))`, world, city, peer, kind, caravanSubject, caravan, at, priority)
	return err
}
