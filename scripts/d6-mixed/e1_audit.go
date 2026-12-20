package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"my-clan-wars/models"
)

func e1Audit(r *runner, d e1Dataset, attempts []e1Attempt) (map[string]any, error) {
	out := map[string]any{"state": "waiting_for_natural_completion"}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	var placeholders string
	args := []any{}
	for _, w := range d.Worlds {
		if placeholders != "" {
			placeholders += ","
		}
		placeholders += "?"
		args = append(args, w)
	}
	deadline := time.Now().Add(120 * time.Second)
	for {
		var pending int
		var last sql.NullTime
		err := r.db.QueryRowContext(ctx, "SELECT COUNT(*),MAX(due_at) FROM world_event WHERE world_id IN ("+placeholders+") AND status<>1", args...).Scan(&pending, &last)
		if err != nil {
			return out, err
		}
		if pending == 0 {
			break
		}
		if last.Valid && last.Time.Add(90*time.Second).After(deadline) {
			deadline = last.Time.Add(90 * time.Second)
		}
		if time.Now().After(deadline) {
			out["pending"] = pending
			return out, fmt.Errorf("natural completion timeout")
		}
		time.Sleep(time.Second)
	}
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return out, e
	}
	defer tx.Rollback()
	submitted := map[int64]e1Attempt{}
	for _, a := range attempts {
		if a.Kind == "build" {
			if _, ok := submitted[a.City]; ok {
				return out, fmt.Errorf("duplicate planned build city")
			}
			submitted[a.City] = a
		}
	}
	committed, unknown, ledgerCount := 0, 0, 0
	var maxProcessedMS int64
	for _, trial := range d.Actors {
		for _, a := range trial {
			attempt, ok := submitted[a.Actor.City]
			if !ok {
				return out, fmt.Errorf("missing planned city")
			}
			var command, event int64
			var raw, cost, catalog []byte
			var o models.Order
			var actualID, actualBuilding int64
			var actualStart time.Time
			var status, eventStatus, from, to int
			var finish, completed, processed, due time.Time
			query := `SELECT r.id,r.result,o.cost_snapshot,l.cost,o.status,o.expected_level,o.target_level,o.finish_at,o.completed_at,e.id,e.status,e.due_at,e.processed_at,o.id,o.building_id,o.start_at
 FROM command_request r JOIN city c ON c.world_id=r.world_id AND c.id=? AND c.world_player_id=r.world_player_id
 JOIN game_order o ON o.world_id=c.world_id AND o.city_id=c.id
 JOIN world_event e ON e.world_id=o.world_id AND e.city_id=o.city_id AND e.subject_id=o.id AND e.event_type=1 AND e.subject_type=1
 JOIN city_building b ON b.id=o.building_id AND b.city_id=o.city_id AND b.slot_no=2
 JOIN cfg_building_level l ON l.building_type_id=b.building_type_id AND l.level=o.target_level
 WHERE r.world_id=? AND r.world_player_id=? AND r.request_id=? AND r.command_type=1`
			e = tx.QueryRowContext(ctx, query, a.Actor.City, a.World, a.Before.Member, attempt.Request).Scan(&command, &raw, &cost, &catalog, &status, &from, &to, &finish, &completed, &event, &eventStatus, &due, &processed, &actualID, &actualBuilding, &actualStart)
			built := e == nil
			if e != nil && e != sql.ErrNoRows {
				return out, e
			}
			if !built && attempt.Status == 200 {
				return out, fmt.Errorf("successful HTTP order missing")
			}
			var fees models.Goods
			if built {
				if json.Unmarshal(raw, &o) != nil || json.Unmarshal(cost, &fees) != nil {
					return out, fmt.Errorf("invalid saved order or fee")
				}
				var expectedFees models.Goods
				if json.Unmarshal(catalog, &expectedFees) != nil || fees != expectedFees {
					return out, fmt.Errorf("fee snapshot differs from catalog")
				}
				if status != 1 || eventStatus != 1 || from != 0 || to != 1 || o.ID != actualID || o.BuildingID != actualBuilding || o.Status != 0 || o.TargetLevel != to || !actualStart.Equal(o.StartAt) || !finish.Equal(o.FinishAt) || !completed.Equal(finish) || !due.Equal(finish) || processed.Before(due) {
					return out, fmt.Errorf("order/event timing or completion mismatch")
				}
				if attempt.Order != nil && *attempt.Order != o {
					return out, fmt.Errorf("HTTP and saved order differ")
				}
				if attempt.Status != 200 {
					unknown++
				}
				committed++
				if delay := processed.Sub(due).Milliseconds(); delay > maxProcessedMS {
					maxProcessedMS = delay
				}
			}
			want, finishStock, e := closureLedgerExpected(a.Actor.City, command, event, a.Before.Economy, o, fees)
			if e != nil {
				return out, e
			}
			rows, e := tx.QueryContext(ctx, "SELECT resource_type,source_type,line_no,reason,source_id,delta,balance_before,balance_after,effective_at FROM resource_ledger WHERE world_id=? AND city_id=? ORDER BY id", a.World, a.Actor.City)
			if e != nil {
				return out, e
			}
			var actual []closureLedger
			for rows.Next() {
				var row closureLedger
				if e = rows.Scan(&row.Resource, &row.Kind, &row.Line, &row.Reason, &row.Source, &row.Delta, &row.Before, &row.After, &row.At); e != nil {
					rows.Close()
					return out, e
				}
				actual = append(actual, row)
			}
			e = rows.Err()
			rows.Close()
			if e != nil {
				return out, e
			}
			if e = verifyClosureLedger(actual, want); e != nil {
				return out, fmt.Errorf("E1 city %d ledger: %w", a.Actor.City, e)
			}
			ledgerCount += len(actual)
			stock, e := loadEconomy(ctx, tx, a.Actor.City)
			if e != nil {
				return out, e
			}
			if stock.Balance != finishStock.Balance || stock.Carry != finishStock.Carry || !stock.SettledAt.Equal(finishStock.SettledAt) {
				return out, fmt.Errorf("E1 city %d stock differs from independent settlement", a.Actor.City)
			}
			if e = closureBuildings(ctx, tx, a.Actor.City, built); e != nil {
				return out, e
			}
		}
	}
	for _, table := range []string{"command_request", "game_order", "world_event"} {
		var n int
		if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table+" WHERE world_id IN ("+placeholders+")", args...).Scan(&n); e != nil {
			return out, e
		}
		if n != committed {
			return out, fmt.Errorf("E1 unexpected or duplicated %s", table)
		}
	}
	var cityRows, ledgerRows int
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM city WHERE world_id IN ("+placeholders+")", args...).Scan(&cityRows); e != nil {
		return out, e
	}
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM resource_ledger WHERE world_id IN ("+placeholders+")", args...).Scan(&ledgerRows); e != nil {
		return out, e
	}
	if cityRows != len(submitted) || ledgerRows != ledgerCount {
		return out, fmt.Errorf("uncovered E1 city or ledger rows")
	}
	out["state"] = "passed"
	out["planned_builds"] = len(submitted)
	out["unique_committed_orders"] = committed
	out["HTTP_unknown_but_committed"] = unknown
	out["full_ledger_rows"] = ledgerCount
	out["differences"] = 0
	out["max_processed_at_minus_due_ms"] = maxProcessedMS
	out["processed_at_is_commit_visibility"] = false
	out["completion_wait_observed_UTC"] = time.Now().UTC()
	return out, tx.Commit()
}
