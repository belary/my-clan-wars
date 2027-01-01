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
	transferCommand      = 16
	transferSubject      = 6
	transferArrivalEvent = 11
	transferReturnEvent  = 12
)

type TroopTransferCommand struct {
	TroopTransferSelection
	Request string `json:"request_id"`
	Version string `json:"version"`
}

type TroopTransfer struct {
	ID        int64           `json:"id,string"`
	Source    int64           `json:"source_city_id,string"`
	Target    int64           `json:"target_city_id,string"`
	Troops    []transferTroop `json:"troops"`
	Departure time.Time       `json:"departure_at"`
	Arrival   time.Time       `json:"arrival_at"`
	Return    *time.Time      `json:"return_at,omitempty"`
	Settled   *time.Time      `json:"settled_at,omitempty"`
	Status    string          `json:"status"`
	Reason    string          `json:"reason,omitempty"`

	member, occupation, upkeep int64
}

func transferSlot(ctx context.Context, tx *sql.Tx, world, member int64) error {
	var busy bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mist_troop_transfer WHERE world_id=? AND active_member_id=?)`, world, member).Scan(&busy)
	if err == nil && busy {
		return ErrTransferBusy
	}
	return err
}

var ErrTransferBusy = errors.New("troop transfer already active")

func (s *GameService) StartTroopTransfer(ctx context.Context, t TrainingTarget, c TroopTransferCommand) (TroopTransfer, error) {
	var out TroopTransfer
	if t.check() != nil || !c.normalize() || c.Target == t.City || !validRequestID(c.Request) || c.Version == "" {
		return out, ErrInvalid
	}
	key, err := commandKey(c.Request, struct {
		City    int64
		Command TroopTransferCommand
	}{t.City, c})
	if err != nil {
		return out, err
	}
	err = s.marketPairWrite(ctx, t, c.Target, key, transferCommand, &out,
		func(ctx context.Context, tx *sql.Tx, _ world, a, b marketCity, src, dst *citystate.State, at time.Time, command int64) error {
			q, err := troopTransferPlan(ctx, tx, t, *src, *dst, c.TroopTransferSelection, at, false)
			if err != nil {
				return err
			}
			if q.Version != c.Version {
				return ErrQuoteChanged
			}
			if err = transferSlot(ctx, tx, a.World, a.Member); err != nil {
				return err
			}
			out = TroopTransfer{Source: a.ID, Target: b.ID, Troops: q.Troops, Departure: at, Arrival: q.Arrival, Status: "outbound"}
			raw, err := json.Marshal(q.Troops)
			if err != nil {
				return err
			}
			row, err := tx.ExecContext(ctx, `INSERT INTO mist_troop_transfer(world_id,member_id,source_city_id,target_city_id,target_occupation,command_id,roster,upkeep,departed_at,arrival_at,status)
 VALUES(?,?,?,?,?,?,?,?,?,?,'outbound')`, a.World, a.Member, a.ID, b.ID, b.Occupation, command, raw, q.Upkeep, at, q.Arrival)
			if err != nil {
				return err
			}
			out.ID, err = row.LastInsertId()
			if err != nil {
				return err
			}
			for _, group := range q.Troops {
				troop := models.GarrisonTroop{Troop: group.ID, Code: group.Code, Quantity: group.Remaining + group.Quantity, Upkeep: group.Upkeep}
				if err = changeDefenderTroops(ctx, tx, a.ID, troop, group.Remaining); err != nil {
					return err
				}
			}
			if err = queueTransferEvent(ctx, tx, a.World, b.ID, a.ID, out.ID, transferArrivalEvent, 40, q.Arrival); err != nil {
				return err
			}
			next, err := deriveTransferCity(ctx, tx, *src, a.ID, 1, command, at)
			if err != nil {
				return err
			}
			if next.Economy.Rate != src.Economy.Rate {
				return errors.New("troop transfer departure changed upkeep")
			}
			*src = next
			return dst.RefreshBoundary(ctx, tx, b.ID)
		})
	return out, err
}

func queueTransferEvent(ctx context.Context, tx *sql.Tx, world, city, peer, id int64, kind, priority int, at time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO world_event(world_id,city_id,peer_city_id,event_type,subject_type,subject_id,due_at,priority,publish_after)
 VALUES(?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3))`, world, city, peer, kind, transferSubject, id, at, priority)
	return err
}

const troopTransferSelect = `SELECT id,member_id,source_city_id,target_city_id,target_occupation,upkeep,roster,
 departed_at,arrival_at,return_at,settled_at,status,COALESCE(reason,'') FROM mist_troop_transfer`

func scanTroopTransfer(row interface{ Scan(...any) error }) (TroopTransfer, error) {
	var trip TroopTransfer
	var raw []byte
	err := row.Scan(&trip.ID, &trip.member, &trip.Source, &trip.Target, &trip.occupation, &trip.upkeep, &raw,
		&trip.Departure, &trip.Arrival, &trip.Return, &trip.Settled, &trip.Status, &trip.Reason)
	if err == nil {
		err = json.Unmarshal(raw, &trip.Troops)
	}
	return trip, err
}

func (s *GameService) TroopTransfers(ctx context.Context, t TrainingTarget) ([]TroopTransfer, error) {
	ctx, cancel := s.databaseContext(ctx)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	member, _, err := authorize(ctx, tx, t.World, t.Player, t.City)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, troopTransferSelect+` WHERE world_id=? AND member_id=? AND (source_city_id=? OR target_city_id=?)
 ORDER BY (settled_at IS NULL) DESC,id DESC LIMIT 30`, t.World, member, t.City, t.City)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TroopTransfer{}
	for rows.Next() {
		trip, err := scanTroopTransfer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, trip)
	}
	return out, rows.Err()
}

// Inventory is settled at the old rate before rebuilding the changed upkeep.
func deriveTransferCity(ctx context.Context, tx *sql.Tx, old citystate.State, id int64, sourceType int, source int64, at time.Time) (citystate.State, error) {
	stock, err := old.Economy.At(at)
	if err != nil {
		return old, err
	}
	if err = models.MistLedger(ctx, tx, old.World, id, sourceType, source, 1, 1, old.Economy.Balance, stock.Balance, at); err != nil {
		return old, err
	}
	next, err := citystate.Derive(ctx, tx, id, stock)
	if err != nil {
		return old, err
	}
	next.Revision = old.Revision
	return next, nil
}

func (trip TroopTransfer) credit(ctx context.Context, tx *sql.Tx, state citystate.State, city int64) error {
	for _, troop := range trip.Troops {
		var current int64
		for _, group := range state.Garrison {
			if group.Troop == troop.ID {
				current = group.Quantity
				break
			}
		}
		quantity, err := mistMarchSum(current, troop.Quantity)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO city_troop(city_id,troop_type_id,quantity) VALUES(?,?,?) ON DUPLICATE KEY UPDATE quantity=?`,
			city, troop.ID, quantity, quantity); err != nil {
			return err
		}
	}
	return nil
}

func completeTransferArrival(ctx context.Context, tx *sql.Tx, e event, src, dst citystate.State, now time.Time) error {
	trip, err := scanTroopTransfer(tx.QueryRowContext(ctx, troopTransferSelect+" WHERE world_id=? AND id=? FOR UPDATE", src.World, e.Subject))
	if err != nil {
		return err
	}
	if trip.Status != "outbound" || trip.Source != e.Peer || trip.Target != e.City || trip.member != src.Member ||
		!trip.Arrival.Equal(e.Due) || e.SubjectType != transferSubject || e.Priority != 40 || src.TransferUpkeep != trip.upkeep {
		return ErrConflict
	}
	var occupation int64
	if err = tx.QueryRowContext(ctx, "SELECT occupation_report_id FROM city WHERE world_id=? AND id=?", src.World, e.City).Scan(&occupation); err != nil {
		return err
	}
	reason := ""
	if dst.Member != trip.member || occupation != trip.occupation {
		reason = "target_occupied"
	} else {
		budget, err := trainingCrop(ctx, tx, dst, e.City)
		if err != nil {
			return err
		}
		available, err := budget.available()
		if err != nil && !errors.Is(err, ErrCrop) {
			return err
		}
		if available < trip.upkeep {
			reason = "insufficient_crop"
		}
	}
	if reason != "" {
		back := e.Due.Add(trip.Arrival.Sub(trip.Departure))
		if err = siegeWriteOne(ctx, tx, "UPDATE mist_troop_transfer SET status='returning',reason=?,return_at=? WHERE id=? AND status='outbound'", reason, back, trip.ID); err != nil {
			return err
		}
		if err = queueTransferEvent(ctx, tx, src.World, e.Peer, 0, trip.ID, transferReturnEvent, 30, back); err != nil {
			return err
		}
	} else {
		if err = trip.credit(ctx, tx, dst, e.City); err != nil {
			return err
		}
		if err = siegeWriteOne(ctx, tx, "UPDATE mist_troop_transfer SET status='stationed',settled_at=? WHERE id=? AND status='outbound'", e.Due, trip.ID); err != nil {
			return err
		}
	}
	if err = finishCaravanEvent(ctx, tx, e, now); err != nil {
		return err
	}
	nextSource, err := deriveTransferCity(ctx, tx, src, e.Peer, 2, e.ID, e.Due)
	if err != nil {
		return err
	}
	nextTarget, err := deriveTransferCity(ctx, tx, dst, e.City, 2, e.ID, e.Due)
	if err != nil {
		return err
	}
	if reason == "" && (nextSource.Economy.Rate.Crop-src.Economy.Rate.Crop != trip.upkeep || dst.Economy.Rate.Crop-nextTarget.Economy.Rate.Crop != trip.upkeep) {
		return errors.New("troop transfer upkeep did not move between cities")
	}
	if err = nextSource.Save(ctx, tx, e.Peer, false); err != nil {
		return err
	}
	return nextTarget.Save(ctx, tx, e.City, false)
}

func completeTransferReturn(ctx context.Context, tx *sql.Tx, e event, src citystate.State, now time.Time) error {
	trip, err := scanTroopTransfer(tx.QueryRowContext(ctx, troopTransferSelect+" WHERE world_id=? AND id=? FOR UPDATE", src.World, e.Subject))
	if err != nil {
		return err
	}
	if trip.Status != "returning" || trip.Source != e.City || trip.member != src.Member || trip.Return == nil ||
		!trip.Return.Equal(e.Due) || e.Peer != 0 || e.SubjectType != transferSubject || e.Priority != 30 || src.TransferUpkeep != trip.upkeep {
		return ErrConflict
	}
	if err = trip.credit(ctx, tx, src, e.City); err != nil {
		return err
	}
	if err = siegeWriteOne(ctx, tx, "UPDATE mist_troop_transfer SET status='returned',settled_at=? WHERE id=? AND status='returning'", e.Due, trip.ID); err != nil {
		return err
	}
	if err = finishCaravanEvent(ctx, tx, e, now); err != nil {
		return err
	}
	next, err := deriveTransferCity(ctx, tx, src, e.City, 2, e.ID, e.Due)
	if err != nil {
		return err
	}
	if next.Economy.Rate != src.Economy.Rate {
		return errors.New("troop transfer return changed upkeep")
	}
	return next.Save(ctx, tx, e.City, false)
}
