package main

import (
	"fmt"
	"math/big"
	"time"

	"my-clan-wars/models"
)

// Independent exact arithmetic, without calling the production settlement method.
func closureSettle(r models.MistEconomy, at time.Time) (models.MistEconomy, error) {
	seconds := at.Unix() - r.SettledAt.Unix()
	if seconds < 0 || at.Nanosecond() != 0 {
		return r, fmt.Errorf("invalid closure settlement time")
	}
	b, rates := r.Balance.Array(), r.Rate.Array()
	caps := [4]int64{r.Warehouse, r.Warehouse, r.Warehouse, r.Granary}
	for i := range b {
		if b[i] < 0 || b[i] > caps[i] || rates[i] < 0 || r.Carry[i] < 0 || r.Carry[i] >= 3600 {
			return r, fmt.Errorf("invalid closure resource")
		}
		gain := new(big.Int).Mul(big.NewInt(seconds), big.NewInt(rates[i]))
		gain.Add(gain, big.NewInt(r.Carry[i]))
		units, carry := new(big.Int), new(big.Int)
		units.QuoRem(gain, big.NewInt(3600), carry)
		units.Add(units, big.NewInt(b[i]))
		if units.Cmp(big.NewInt(caps[i])) >= 0 {
			b[i], r.Carry[i] = caps[i], 0
		} else {
			if !units.IsInt64() {
				return r, fmt.Errorf("closure resource overflow")
			}
			b[i], r.Carry[i] = units.Int64(), carry.Int64()
		}
	}
	r.Balance, r.SettledAt = models.GoodsFrom(b), at
	return r, nil
}

type closureLedger struct {
	Resource, Kind, Line, Reason int
	Source, Delta, Before, After int64
	At                           time.Time
}

type closureLedgerKey struct {
	Resource, Kind, Line int
}

func closureLedgerExpected(city, command, event int64, initial models.MistEconomy, order models.Order, fees models.Goods) ([]closureLedger, models.MistEconomy, error) {
	var records []closureLedger
	add := func(resource, kind, line, reason int, source, before, after int64, at time.Time) {
		if before != after {
			records = append(records, closureLedger{resource, kind, line, reason, source, after - before, before, after, at})
		}
	}
	types := [4]int{1, 6, 3, 4}
	for i, b := range initial.Balance.Array() {
		add(types[i], 3, 1, 5, city, 0, b, initial.SettledAt)
	}
	if order.ID == 0 {
		return records, initial, nil
	}
	start, e := closureSettle(initial, order.StartAt)
	if e != nil {
		return nil, initial, e
	}
	paid := start.Balance.Array()
	for i, fee := range fees.Array() {
		if fee < 0 || fee > paid[i] {
			return nil, initial, fmt.Errorf("invalid closure fee")
		}
		paid[i] -= fee
	}
	paidEconomy := start
	paidEconomy.Balance = models.GoodsFrom(paid)
	finish, e := closureSettle(paidEconomy, order.FinishAt)
	if e != nil {
		return nil, initial, e
	}
	for i, resource := range types {
		add(resource, 1, 1, 1, command, initial.Balance.Array()[i], start.Balance.Array()[i], order.StartAt)
		add(resource, 1, 2, 2, command, start.Balance.Array()[i], paid[i], order.StartAt)
		add(resource, 2, 1, 1, event, paid[i], finish.Balance.Array()[i], order.FinishAt)
	}
	return records, finish, nil
}

func verifyClosureLedger(actual, expected []closureLedger) error {
	if len(actual) != len(expected) {
		return fmt.Errorf("closure ledger row count mismatch")
	}
	want := map[closureLedgerKey]closureLedger{}
	for _, row := range expected {
		key := closureLedgerKey{row.Resource, row.Kind, row.Line}
		if _, exists := want[key]; exists {
			return fmt.Errorf("duplicate expected ledger key")
		}
		want[key] = row
	}
	balance := map[int]int64{}
	for _, row := range actual {
		key := closureLedgerKey{row.Resource, row.Kind, row.Line}
		target, exists := want[key]
		if !exists || row.Resource != target.Resource || row.Kind != target.Kind || row.Line != target.Line || row.Reason != target.Reason || row.Source != target.Source || row.Delta != target.Delta || row.Before != target.Before || row.After != target.After || !row.At.Equal(target.At) || row.Before != balance[row.Resource] || row.After-row.Before != row.Delta {
			return fmt.Errorf("closure ledger source, amount, time or continuity mismatch")
		}
		delete(want, key)
		balance[row.Resource] = row.After
	}
	return nil
}
