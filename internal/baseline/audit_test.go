package baseline

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"my-clan-wars/models"
)

// audit checks a completed one-build-per-city fixture. The expected orders
// come from the callers, so deleting all traces of an order cannot hide a loss.
func (d *dataset) audit(ctx context.Context, tx *sql.Tx) error {
	for _, s := range d.cities {
		if err := d.checkCity(ctx, tx, s); err != nil {
			return fmt.Errorf("world=%d city=%d member=%d request=%s order=%d: %w", d.world, s.city, s.member, s.request, s.order.ID, err)
		}
	}
	var requests, orders, events, paid int
	err := tx.QueryRowContext(ctx, `SELECT
        (SELECT COUNT(*) FROM command_request WHERE world_id=?),
        (SELECT COUNT(*) FROM game_order WHERE world_id=?),
        (SELECT COUNT(*) FROM world_event WHERE world_id=?),
        (SELECT COUNT(*) FROM game_order WHERE world_id=? AND gold_ledger_id IS NOT NULL)`, d.world, d.world, d.world, d.world).Scan(&requests, &orders, &events, &paid)
	if err != nil {
		return err
	}
	n := len(d.cities)
	if requests != n+paid || orders != n || events != n {
		return fmt.Errorf("world=%d expected=%d requests=%d orders=%d events=%d", d.world, n, requests, orders, events)
	}
	return nil
}

func (d *dataset) checkCity(ctx context.Context, tx *sql.Tx, s sample) error {
	var cmd, event int64
	var result, raw []byte
	var stock models.Goods
	var processed, effective time.Time
	var charge sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT r.id,r.result,o.cost_snapshot,e.id,e.processed_at,o.completed_at,o.gold_ledger_id,
        m.wood,m.clay,m.iron,m.crop
        FROM city c JOIN city_mist_stock m ON m.city_id=c.id
        JOIN command_request r ON r.world_id=c.world_id AND r.world_player_id=c.world_player_id
        JOIN game_order o ON o.city_id=c.id AND o.world_id=c.world_id
        JOIN city_building b ON b.id=o.building_id AND b.city_id=c.id
        JOIN world_event e ON e.world_id=c.world_id AND e.city_id=c.id AND e.subject_id=o.id
        WHERE c.world_id=? AND c.id=? AND c.world_player_id=? AND r.request_id=? AND r.command_type=1
        AND o.id=? AND o.building_id=? AND o.status=1 AND o.finish_at=? AND m.settled_at=o.completed_at
        AND b.slot_no=2 AND b.level=1 AND o.expected_level=0 AND o.target_level=b.level
        AND e.event_type=1 AND e.subject_type=1 AND e.status=1 AND e.due_at=o.finish_at`,
		d.world, s.city, s.member, s.request, s.order.ID, s.order.BuildingID, s.order.FinishAt).
		Scan(&cmd, &result, &raw, &event, &processed, &effective, &charge, &stock.Wood, &stock.Clay, &stock.Iron, &stock.Crop)
	if err != nil {
		return fmt.Errorf("missing or inconsistent build: %w", err)
	}
	var saved models.Order
	if err = json.Unmarshal(result, &saved); err != nil {
		return err
	}
	if saved != s.order || processed.Before(effective) || (!charge.Valid && !effective.Equal(s.order.FinishAt)) {
		return fmt.Errorf("event=%d unexpected snapshot or processing time", event)
	}
	if charge.Valid {
		var count int
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM gold_ledger l JOIN command_request r
            ON r.world_id=l.world_id AND r.world_player_id=l.world_player_id AND r.request_id=l.request_id
            WHERE l.id=? AND l.world_id=? AND l.world_player_id=? AND l.city_id=? AND l.order_id=? AND l.reason=3 AND l.delta=-2
              AND l.effective_at=? AND r.command_type=2 AND r.effective_at=l.effective_at
              AND r.result->>'$.order_id'=CAST(l.order_id AS CHAR) AND r.result->>'$.gold_ledger_id'=CAST(l.id AS CHAR)
              AND r.result->>'$.balance'=CAST(l.balance_after AS CHAR)
              AND r.result->>'$.completed_at'=DATE_FORMAT(l.effective_at,'%Y-%m-%dT%H:%i:%sZ')`,
			charge.Int64, d.world, s.member, s.city, s.order.ID, effective).Scan(&count)
		if err != nil {
			return err
		}
		if count != 1 || effective.Before(s.order.StartAt) || !effective.Before(s.order.FinishAt) {
			return fmt.Errorf("event=%d invalid gold completion", event)
		}
	}
	var cost models.Goods
	if err = json.Unmarshal(raw, &cost); err != nil {
		return err
	}
	if err = verifyLedger(ctx, tx, d.world, s, cmd, event, cost, stock, effective); err != nil {
		return fmt.Errorf("command=%d event=%d: %w", cmd, event, err)
	}
	return nil
}

func verifyLedger(ctx context.Context, tx *sql.Tx, world int64, s sample, cmd, event int64, cost, stock models.Goods, effective time.Time) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,resource_type,source_type,source_id,line_no,reason,delta,balance_before,balance_after,effective_at
        FROM resource_ledger WHERE world_id=? AND city_id=? AND source_type<>3 ORDER BY id`, world, s.city)
	if err != nil {
		return err
	}
	defer rows.Close()
	balance, fees := s.opening.Array(), cost.Array()
	var charged [4]bool
	types := map[int]int{1: 0, 6: 1, 3: 2, 4: 3}
	for rows.Next() {
		var id, source, delta, before, after int64
		var resource, kind, line, reason int
		var at time.Time
		if err = rows.Scan(&id, &resource, &kind, &source, &line, &reason, &delta, &before, &after, &at); err != nil {
			return err
		}
		if kind == 2 && !at.Equal(effective) {
			return fmt.Errorf("ledger=%d wrong effective second", id)
		}
		i, ok := types[resource]
		if !ok {
			return fmt.Errorf("ledger=%d unknown resource=%d", id, resource)
		}
		switch {
		case kind == 1 && source == cmd && reason == 2:
			if charged[i] {
				return fmt.Errorf("ledger=%d duplicate debit resource=%d", id, resource)
			}
			if line != 2 || delta != -fees[i] {
				return fmt.Errorf("ledger=%d incorrect debit resource=%d", id, resource)
			}
			charged[i] = true
		case reason == 1 && line == 1 && delta > 0 && (kind == 1 && source == cmd || kind == 2 && source == event):
		default:
			return fmt.Errorf("ledger=%d unexpected source=%d/%d reason=%d", id, kind, source, reason)
		}
		if before != balance[i] || after-before != delta {
			return fmt.Errorf("ledger=%d balance chain broken resource=%d", id, resource)
		}
		balance[i] = after
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for resource, i := range types {
		if (fees[i] > 0) != charged[i] {
			return fmt.Errorf("missing debit resource=%d", resource)
		}
		if actual := stock.Array()[i]; actual != balance[i] {
			return fmt.Errorf("stock mismatch resource=%d expected=%d actual=%d", resource, balance[i], actual)
		}
	}
	return nil
}

func (d *dataset) reconcile(t *testing.T) {
	t.Helper()
	tx, err := d.game.DB.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	must(t, err)
	defer tx.Rollback()
	must(t, d.audit(t.Context(), tx))
}

func TestReconciliation(t *testing.T) {
	start := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	d := newDataset(t, 2, start)
	for i := range d.cities {
		o, err := d.build(t.Context(), i)
		must(t, err)
		d.cities[i].order = o
	}
	d.game.Now = func() time.Time { return start.Add(150 * time.Second) }
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)

	s := d.cities[1]
	for _, tc := range []struct{ name, query, want string }{
		{"duplicate", `INSERT INTO resource_ledger(world_id,city_id,resource_type,source_type,source_id,line_no,reason,delta,balance_before,balance_after,effective_at)
         SELECT world_id,city_id,resource_type,source_type,source_id,3,reason,delta,balance_before,balance_after,effective_at
         FROM resource_ledger WHERE city_id=? AND resource_type=1 AND reason=2`, "duplicate debit"},
		{"missing", "DELETE FROM resource_ledger WHERE city_id=? AND source_type=2 AND resource_type=6", "stock mismatch"},
		{"difference", "UPDATE city_mist_stock SET iron=iron+1 WHERE city_id=?", "stock mismatch"},
		{"order", "DELETE FROM game_order WHERE city_id=?", "missing or inconsistent build"},
		{"event", "DELETE FROM world_event WHERE city_id=?", "missing or inconsistent build"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := d.game.DB.BeginTx(t.Context(), nil)
			must(t, err)
			defer tx.Rollback()
			res, err := tx.ExecContext(t.Context(), tc.query, s.city)
			must(t, err)
			n, err := res.RowsAffected()
			must(t, err)
			if n != 1 {
				t.Fatalf("fault affected %d rows", n)
			}
			err = d.audit(t.Context(), tx)
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), fmt.Sprintf("order=%d:", s.order.ID)) {
				t.Fatalf("undetected or misattributed fault: %v", err)
			}
			t.Log(err)
		})
	}
	d.reconcile(t)
}

// Same-second test data exercises the paid audit without a public payment
// command. No event production is due at the opening second.
func TestPaidReconciliation(t *testing.T) {
	start := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	d := newDataset(t, 1, start)
	ctx := t.Context()
	o, err := d.build(ctx, 0)
	must(t, err)
	d.cities[0].order = o
	s := d.cities[0]
	tx, err := d.game.DB.BeginTx(ctx, nil)
	must(t, err)
	defer tx.Rollback()
	run := func(query string, args ...any) sql.Result {
		t.Helper()
		r, err := tx.ExecContext(ctx, query, args...)
		must(t, err)
		return r
	}
	r := run(`INSERT INTO gold_ledger(world_id,world_player_id,policy_revision,reason,city_id,order_id,request_id,delta,balance_before,balance_after,effective_at)
        VALUES(?,?,2,3,?,?,'finish',-2,4,2,?)`, d.world, s.member, s.city, o.ID, start)
	ledger, err := r.LastInsertId()
	must(t, err)
	run(`INSERT INTO command_request(world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result)
        VALUES(?,?,'finish',2,REPEAT('a',64),?,JSON_OBJECT('order_id',?,'gold_ledger_id',?,'balance','2','completed_at',?))`,
		d.world, s.member, start, fmt.Sprint(o.ID), fmt.Sprint(ledger), start.Format(time.RFC3339))
	run("UPDATE game_order SET status=1,completed_at=start_at,gold_ledger_id=? WHERE id=?", ledger, o.ID)
	run("UPDATE city_building SET level=1 WHERE id=?", o.BuildingID)
	run("UPDATE world_event SET status=1,processed_at=? WHERE world_id=? AND subject_id=?", start, d.world, o.ID)
	must(t, d.audit(ctx, tx))
	for _, bad := range []string{
		"DELETE FROM gold_ledger WHERE reason=3",
		"UPDATE gold_ledger SET order_id=order_id+1 WHERE reason=3",
		"UPDATE command_request SET result='{}' WHERE command_type=2",
	} {
		run("SAVEPOINT valid_payment")
		run(bad)
		if err := d.audit(ctx, tx); err == nil || !strings.Contains(err.Error(), "invalid gold completion") {
			t.Fatal(bad, err)
		}
		run("ROLLBACK TO SAVEPOINT valid_payment")
	}
}
