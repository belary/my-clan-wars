package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"my-clan-wars/models"
	"my-clan-wars/settings"
	"os"
	"path/filepath"
	"time"
)

func audit() error {
	if e := validateTarget(); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, e := settings.Open(os.Getenv("SLG_D6_ADMIN_DSN"))
	if e != nil {
		return fmt.Errorf("audit connect failed")
	}
	defer db.Close()
	b, e := os.ReadFile(filepath.Join(os.Getenv("SLG_D6_OUTPUT"), "fixture.json"))
	if e != nil {
		return e
	}
	var f struct {
		World   int64
		Players []player
	}
	if e = json.Unmarshal(b, &f); e != nil {
		return e
	}
	if len(f.Players) != 32 {
		return fmt.Errorf("unexpected fixture")
	}
	tx, e := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return e
	}
	defer tx.Rollback()
	city := f.Players[0].City
	var cmd, event, order int64
	var effective, due, processed, settled time.Time
	var cost []byte
	var stock models.Goods
	q := "SELECT r.id,e.id,o.id,o.completed_at,e.due_at,e.processed_at,s.settled_at,o.cost_snapshot,s.wood,s.clay,s.iron,s.crop FROM command_request r JOIN city c ON c.world_id=r.world_id AND c.world_player_id=r.world_player_id JOIN game_order o ON o.world_id=c.world_id AND o.city_id=c.id JOIN world_event e ON e.subject_id=o.id AND e.city_id=o.city_id AND e.world_id=o.world_id JOIN city_building b ON b.id=o.building_id AND b.city_id=o.city_id JOIN city_mist_stock s ON s.city_id=o.city_id WHERE o.world_id=? AND o.city_id=? AND r.request_id='d6-vm-first' AND o.status=1 AND e.status=1 AND b.level=1"
	e = tx.QueryRowContext(ctx, q, f.World, city).Scan(&cmd, &event, &order, &effective, &due, &processed, &settled, &cost, &stock.Wood, &stock.Clay, &stock.Iron, &stock.Crop)
	if e != nil {
		return fmt.Errorf("completed order missing or inconsistent: %w", e)
	}
	if !effective.Equal(due) || !settled.Equal(due) || processed.Before(due) {
		return fmt.Errorf("invalid completion or watermark")
	}
	var fees models.Goods
	if e = json.Unmarshal(cost, &fees); e != nil {
		return e
	}
	balances := [4]int64{750 * models.Unit, 750 * models.Unit, 750 * models.Unit, 750 * models.Unit}
	charged := [4]bool{}
	types := map[int]int{1: 0, 6: 1, 3: 2, 4: 3}
	rows, e := tx.QueryContext(ctx, "SELECT resource_type,source_type,source_id,reason,delta,balance_before,balance_after,effective_at FROM resource_ledger WHERE world_id=? AND city_id=? AND source_type<>3 ORDER BY id", f.World, city)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var resource, kind, reason int
		var source, delta, before, after int64
		var at time.Time
		if e = rows.Scan(&resource, &kind, &source, &reason, &delta, &before, &after, &at); e != nil {
			return e
		}
		i, ok := types[resource]
		if !ok {
			return fmt.Errorf("unknown resource")
		}
		if before != balances[i] || after != before+delta {
			return fmt.Errorf("broken ledger balance")
		}
		balances[i] = after
		if reason == 2 {
			if kind != 1 || source != cmd || charged[i] || delta != -fees.Array()[i] {
				return fmt.Errorf("duplicate or incorrect charge")
			}
			charged[i] = true
		}
		if kind == 2 && (source != event || !at.Equal(due)) {
			return fmt.Errorf("invalid event ledger")
		}
	}
	if e = rows.Err(); e != nil {
		return e
	}
	for i, v := range charged {
		if !v || balances[i] != stock.Array()[i] {
			return fmt.Errorf("stock or charge mismatch")
		}
	}
	for _, table := range []string{"game_order", "command_request", "world_event"} {
		var count int
		if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE world_id=?", f.World).Scan(&count); e != nil {
			return e
		}
		if count != 1 {
			return fmt.Errorf("duplicate or missing record in %s", table)
		}
	}
	fmt.Printf("PASS order=%d command=%d event=%d: completed once, four fees, ledger and stock matched; completion and watermark valid.\n", order, cmd, event)
	return nil
}
