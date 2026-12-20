package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"my-clan-wars/models"
	"time"
)

func (r *runner) audit() error {
	if (r.m.Mode != "d6-fault" && len(r.m.Commands) != 22) || (r.m.Mode == "d6-fault" && (len(r.m.Commands) < 1 || len(r.m.Commands) > 32)) {
		return errors.New("audit requires all 22 expected commands")
	}
	cities := map[int64]bool{}
	orders := map[int64]bool{}
	for _, c := range r.m.Commands {
		if cities[c.City] || orders[c.Order.ID] || c.Order.ID <= 0 {
			return errors.New("duplicate or missing expected city/order")
		}
		cities[c.City] = true
		orders[c.Order.ID] = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	return r.auditSnapshot(ctx, tx)
}

// D6.5 shares one read-only snapshot across both worlds and the global checks.
func (r *runner) auditSnapshot(ctx context.Context, tx *sql.Tx) error {
	current, e := counts(ctx, tx, r.m.World)
	if e != nil {
		return e
	}
	for i, v := range current {
		if v != r.m.InitialCounts[i]+int64(len(r.m.Commands)) {
			return fmt.Errorf("world count mismatch %v", current)
		}
	}
	sig, e := signature(ctx, tx, r.m.Legacy)
	if e != nil {
		return e
	}
	if sig != r.m.Signature {
		return errors.New("configuration, legacy or gold changed")
	}
	maxDelay := int64(0)
	for _, cmd := range r.m.Commands {
		if cmd.Request == "" || cmd.Order.ID == 0 {
			return errors.New("manifest contains unsubmitted command")
		}
		var command, event int64
		var result, cost, effects []byte
		var completed, processed, start, finish, due time.Time
		var level, orderStatus, eventStatus, from, to int
		var gold sql.NullInt64
		q := "SELECT r.id,r.result,o.cost_snapshot,o.completed_at,e.id,e.processed_at,b.level,o.status,e.status,o.expected_level,o.target_level,o.start_at,o.finish_at,e.due_at,o.gold_ledger_id,l.effects FROM command_request r JOIN city c ON c.world_id=r.world_id AND c.world_player_id=r.world_player_id JOIN game_order o ON o.world_id=c.world_id AND o.city_id=c.id JOIN world_event e ON e.world_id=o.world_id AND e.city_id=o.city_id AND e.subject_id=o.id JOIN city_building b ON b.id=o.building_id AND b.city_id=c.id JOIN cfg_building_level l ON l.building_type_id=b.building_type_id AND l.level=b.level WHERE c.world_id=? AND c.id=? AND c.world_player_id=? AND r.request_id=? AND r.command_type=1 AND o.id=? AND b.id=? AND b.slot_no=2 AND e.event_type=1 AND e.subject_type=1 AND e.priority=10"
		e = tx.QueryRowContext(ctx, q, r.m.World, cmd.City, cmd.Before.Member, cmd.Request, cmd.Order.ID, cmd.Order.BuildingID).Scan(&command, &result, &cost, &completed, &event, &processed, &level, &orderStatus, &eventStatus, &from, &to, &start, &finish, &due, &gold, &effects)
		if e != nil {
			return fmt.Errorf("city %d missing/inconsistent command: %w", cmd.City, e)
		}
		var saved models.Order
		var fees models.Goods
		if json.Unmarshal(result, &saved) != nil || saved != cmd.Order || json.Unmarshal(cost, &fees) != nil {
			return errors.New("immutable response or cost mismatch")
		}
		if orderStatus != 1 || eventStatus != 1 || level != 1 || from != 0 || to != 1 || gold.Valid || !start.Equal(cmd.Order.StartAt) || !finish.Equal(cmd.Order.FinishAt) || !due.Equal(finish) || !completed.Equal(finish) || processed.Before(finish) {
			return errors.New("order event or effective time mismatch")
		}
		after, e := loadEconomy(ctx, tx, cmd.City)
		if e != nil {
			return e
		}
		before := cmd.Before.Economy
		before.Carry = cmd.Before.Carry
		atStart, e := before.At(start)
		if e != nil {
			return e
		}
		paid := atStart.Balance.Array()
		for i, cost := range fees.Array() {
			if paid[i] < cost {
				return errors.New("invalid charge")
			}
			paid[i] -= cost
		}
		atStart.Balance = models.GoodsFrom(paid)
		expected, e := atStart.At(finish)
		if e != nil {
			return e
		}
		if after.Balance != expected.Balance || after.Carry != expected.Carry || !after.SettledAt.Equal(finish) {
			return fmt.Errorf("city %d segmented production, carry or watermark mismatch", cmd.City)
		}
		var effect struct{ Population, Value int64 }
		if e = json.Unmarshal(effects, &effect); e != nil {
			return e
		}
		if after.Population != before.Population+effect.Population || after.Rate.Wood != before.Rate.Wood || after.Rate.Clay != before.Rate.Clay || after.Rate.Iron != before.Rate.Iron || after.BaseCrop != before.BaseCrop+(effect.Value-3)*models.Unit || after.Rate.Crop != before.Rate.Crop+(effect.Value-3-effect.Population)*models.Unit {
			return errors.New("population/production conversion mismatch")
		}
		if e = auditLedger(ctx, tx, r.m.World, cmd, command, event, fees, after.Balance, finish); e != nil {
			return e
		}
		var orders, requests, events int
		if e = tx.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM game_order WHERE world_id=? AND city_id=?),(SELECT COUNT(*) FROM command_request WHERE world_id=? AND world_player_id=?),(SELECT COUNT(*) FROM world_event WHERE world_id=? AND city_id=?)", r.m.World, cmd.City, r.m.World, cmd.Before.Member, r.m.World, cmd.City).Scan(&orders, &requests, &events); e != nil {
			return e
		}
		if orders != 1 || requests != 1 || events != 1 {
			return errors.New("duplicate order, command or event")
		}
		if d := processed.Sub(finish).Milliseconds(); d > maxDelay {
			maxDelay = d
		}
	}
	r.r.Audit = map[string]any{"cities": len(r.m.Commands), "unique_commands": len(r.m.Commands), "unique_orders": len(r.m.Commands), "unique_events": len(r.m.Commands), "max_processed_delay_ms": maxDelay, "differences": 0, "configuration_legacy_gold_unchanged": true}
	fmt.Printf("PASS audit %d cities; counts %v; segmented resources, carry, population, four fees, legacy and gold matched\n", len(r.m.Commands), current)
	return nil
}
func auditLedger(ctx context.Context, tx *sql.Tx, world int64, cmd expected, command, event int64, fees, stock models.Goods, finish time.Time) error {
	rows, e := tx.QueryContext(ctx, "SELECT resource_type,source_type,source_id,line_no,reason,delta,balance_before,balance_after,effective_at FROM resource_ledger WHERE world_id=? AND city_id=? AND id>? ORDER BY id", world, cmd.City, cmd.Before.Ledger)
	if e != nil {
		return e
	}
	defer rows.Close()
	balance := cmd.Before.Economy.Balance.Array()
	charged := [4]bool{}
	types := map[int]int{1: 0, 6: 1, 3: 2, 4: 3}
	for rows.Next() {
		var resource, kind, line, reason int
		var source, delta, before, after int64
		var at time.Time
		if e = rows.Scan(&resource, &kind, &source, &line, &reason, &delta, &before, &after, &at); e != nil {
			return e
		}
		i, ok := types[resource]
		if !ok {
			return errors.New("unknown resource")
		}
		switch {
		case kind == 1 && source == command && reason == 2:
			if charged[i] || line != 2 || delta != -fees.Array()[i] {
				return errors.New("duplicate/incorrect fee")
			}
			charged[i] = true
		case line == 1 && reason == 1 && delta > 0 && (kind == 1 && source == command || kind == 2 && source == event):
		default:
			return errors.New("unexpected ledger source or reason")
		}
		if kind == 2 && !at.Equal(finish) {
			return errors.New("wrong resource income time")
		}
		if before != balance[i] || after != before+delta {
			return errors.New("broken ledger balance")
		}
		balance[i] = after
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for i, cost := range fees.Array() {
		if (cost > 0) != charged[i] || balance[i] != stock.Array()[i] {
			return errors.New("fee count or stock mismatch")
		}
	}
	return nil
}
