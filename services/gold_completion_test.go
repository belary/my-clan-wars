package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"my-clan-wars/models"
	"my-clan-wars/settings"
)

func TestMySQLCompletionShape(t *testing.T) {
	f := mistFixture(t)
	db := f.s.DB
	if scalar(t, db, "SELECT MAX(version) FROM schema_migration") != settings.SchemaVersion {
		t.Fatal("unexpected schema version")
	}
	build := SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}
	order, err := f.order(build, "shape")
	if err != nil {
		t.Fatal(err)
	}
	for _, set := range []string{
		"gold_ledger_id=1",
		"completed_at=start_at",
		"status=1",
		"status=1,completed_at=start_at",
		"status=1,completed_at=start_at-INTERVAL 1 SECOND,gold_ledger_id=1",
		"status=1,completed_at=start_at,gold_ledger_id=0",
		"status=1,completed_at=finish_at,gold_ledger_id=1",
		"status=1,completed_at=finish_at+INTERVAL 1 SECOND",
	} {
		if _, err = db.Exec("UPDATE game_order SET "+set+" WHERE id=?", order.ID); err == nil {
			t.Fatal("invalid shape accepted", set)
		}
	}
	f.clock.Store(order.FinishAt.Unix())
	if err = f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE id=? AND status=1 AND gold_ledger_id IS NULL AND completed_at=finish_at", order.ID) != 1 {
		t.Fatal("natural order")
	}
	other, err := f.order(SiteCommand{Slot: 1, Code: "wood", TargetLevel: 1}, "other")
	if err != nil {
		t.Fatal(err)
	}
	// Only the shape is checked in DDL. Cross-table evidence is checked by the service.
	exec(t, db, "UPDATE game_order SET completed_at=start_at,gold_ledger_id=1 WHERE id=?", order.ID)
	if _, err = db.Exec("UPDATE game_order SET status=1,completed_at=start_at,gold_ledger_id=1 WHERE id=?", other.ID); err == nil {
		t.Fatal("duplicate receipt")
	}
}

func paidFixture(t *testing.T) *fixture {
	t.Helper()
	f := mistFixture(t)
	ctx := t.Context()
	if _, err := f.s.SetGoldGrants(ctx, f.world, 0, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.BackfillGoldPage(ctx, f.world, 1, 50); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.changeGoldPolicy(ctx, f.world, 1, true, true); err != nil {
		t.Fatal(err)
	}
	return f
}

// Only test databases simulate the payment writes before phase D.
func (f *fixture) stagedDebit(t *testing.T, order models.Order) (*sql.Tx, paidCompletion) {
	t.Helper()
	ctx := t.Context()
	tx, err := f.s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback() })
	city, member := f.joined.CityID, f.joined.WorldPlayerID
	if _, err = lockScope(ctx, tx, f.world, city); err != nil {
		t.Fatal(err)
	}
	var before int64
	if err = tx.QueryRowContext(ctx, "SELECT balance FROM gold_wallet WHERE world_id=? AND world_player_id=? FOR UPDATE", f.world, member).Scan(&before); err != nil {
		t.Fatal(err)
	}
	p := paidCompletion{World: f.world, Player: f.player, City: city, Order: order.ID, Request: fmt.Sprintf("finish-%d", order.ID), At: f.s.now()}
	after, err := goldAfter(before, -trialFinishCoins)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE gold_wallet SET balance=? WHERE world_id=? AND world_player_id=?", after, f.world, member); err != nil {
		t.Fatal(err)
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO gold_ledger(world_id,world_player_id,policy_revision,reason,city_id,order_id,request_id,delta,balance_before,balance_after,effective_at)
        VALUES(?,?,2,3,?,?,?,-2,?,?,?)`, f.world, member, city, order.ID, p.Request, before, after, p.At)
	if err != nil {
		t.Fatal(err)
	}
	p.Ledger, err = res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO command_request(world_id,world_player_id,request_id,command_type,payload_hash,effective_at,result)
        VALUES(?,?,?,2,REPEAT('a',64),?,JSON_OBJECT('order_id',?,'gold_ledger_id',?,'balance',?,'completed_at',?))`,
		f.world, member, p.Request, p.At, fmt.Sprint(order.ID), fmt.Sprint(p.Ledger), fmt.Sprint(after), p.At.Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	return tx, p
}

type completionMetrics struct{ times map[string][]time.Duration }

func (m *completionMetrics) Count(string)                                  {}
func (m *completionMetrics) Scanned(context.Context, *sql.Conn, []QueueID) {}
func (m *completionMetrics) Duration(k string, d time.Duration)            { m.times[k] = append(m.times[k], d) }

func TestMySQLPaidCompletionGuards(t *testing.T) {
	f := paidFixture(t)
	ctx, db := t.Context(), f.s.DB
	order, err := f.order(SiteCommand{2, "crop", 1}, "original")
	if err != nil {
		t.Fatal(err)
	}
	metrics := &completionMetrics{times: make(map[string][]time.Duration)}
	f.s.Observer = metrics
	for _, fault := range []string{"ledger", "order", "request", "owner", "blocked", "receipt", "due", "late", "write"} {
		t.Run(fault, func(t *testing.T) {
			f.clock.Store(order.StartAt.Unix() + 10)
			if fault == "due" {
				f.clock.Store(order.FinishAt.Unix())
			}
			if fault == "late" {
				f.clock.Store(order.FinishAt.Unix() + 1)
			}
			if fault == "write" {
				exec(t, db, `CREATE TRIGGER fail_event BEFORE UPDATE ON world_event FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='rollback'`)
				defer exec(t, db, "DROP TRIGGER fail_event")
			}
			tx, p := f.stagedDebit(t, order)
			var change string
			switch fault {
			case "ledger":
				p.Ledger++
			case "order":
				p.Order++
			case "request":
				p.Request = "other"
			case "owner":
				p.Player++
			case "blocked":
				change = "UPDATE world_event SET status=2 WHERE status=0"
			case "receipt":
				change = "UPDATE command_request SET result='{}' WHERE command_type=2"
			}
			if change != "" {
				if _, err := tx.Exec(change); err != nil {
					t.Fatal(err)
				}
			}
			err := f.s.commitPaidCompletion(ctx, tx, p)
			if err == nil {
				t.Fatal("invalid payment accepted")
			}
			if (fault == "ledger" || fault == "request" || fault == "receipt") && !errors.Is(err, errGoldIntegrity) {
				t.Fatal(err)
			}
			if scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE status=0 AND gold_ledger_id IS NULL") != 1 ||
				scalar(t, db, "SELECT COUNT(*) FROM gold_ledger WHERE reason=3") != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE command_type=2") != 0 ||
				scalar(t, db, "SELECT level FROM city_building WHERE id=?", order.BuildingID) != 0 ||
				scalar(t, db, "SELECT balance FROM gold_wallet WHERE world_player_id=?", f.joined.WorldPlayerID) != 4 ||
				len(metrics.times["gold_time_saved"]) != 0 {
				t.Fatal("partial completion")
			}
		})
	}
	f.clock.Store(order.FinishAt.Unix() - 1)
	tx, p := f.stagedDebit(t, order)
	if err = f.s.commitPaidCompletion(ctx, tx, p); err != nil {
		t.Fatal(err)
	}
	if got := metrics.times["gold_time_saved"]; len(got) != 1 || got[0] != time.Second {
		t.Fatal(metrics.times)
	}
	if again, err := f.order(SiteCommand{2, "crop", 1}, "original"); err != nil || again != order {
		t.Fatal(again, err)
	}
	if _, err = f.order(SiteCommand{1, "wood", 1}, "next"); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLGoldSplitProduction(t *testing.T) {
	f := paidFixture(t)
	db, ctx := f.s.DB, t.Context()
	o, err := f.order(SiteCommand{2, "crop", 1}, "farm")
	if err != nil {
		t.Fatal(err)
	}
	eventID := scalar(t, db, "SELECT id FROM world_event WHERE world_id=? AND subject_id=?", f.world, o.ID)
	f.clock.Add(60)
	tx, p := f.stagedDebit(t, o)
	if err = f.s.commitPaidCompletion(ctx, tx, p); err != nil {
		t.Fatal(err)
	}
	checkStoredCity(t, f, 3)
	history, herr := f.s.History(ctx, f.world, f.player, f.joined.CityID, 0, 1)
	if herr != nil || len(history.Items) != 1 || !history.Items[0].CompletedAt.Equal(p.At) || f.city(t).ActiveOrder != nil {
		t.Fatal(history, herr)
	}
	if got := f.city(t).Economy; got.Balance.Array() != [4]int64{680200000, 660200000, 680200000, 730233333} || got.Rate.Crop != 18*models.Unit || got.Carry[3] != 1200 || !got.SettledAt.Equal(p.At) {
		t.Fatal(got)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE source_type=2 AND source_id=? AND effective_at=?", eventID, p.At) != 4 ||
		scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND reason=2", f.joined.CityID) != 4 ||
		scalar(t, db, `SELECT COUNT(*) FROM game_order o JOIN world_event e ON e.subject_id=o.id AND e.world_id=o.world_id
         WHERE o.id=? AND o.gold_ledger_id=? AND o.finish_at=? AND e.due_at=o.finish_at AND e.status=1 AND e.processed_at=? AND o.completed_at=?`, o.ID, p.Ledger, o.FinishAt, p.At, p.At) != 1 {
		t.Fatal("completion evidence")
	}
	f.clock.Store(o.FinishAt.Unix())
	if err = f.s.HandleWake(ctx, Wake{World: f.world, City: f.joined.CityID, Event: eventID}); err != nil {
		t.Fatal(err)
	}
	if got := f.city(t).Economy; got.Balance.Crop != 730683333 || got.Carry[3] != 1200 {
		t.Fatal(got)
	}
	// The old wake and a projected read must not advance stored stock.
	if scalar(t, db, "SELECT crop FROM city_mist_stock WHERE city_id=?", f.joined.CityID) != 730233333 {
		t.Fatal("unearned crop")
	}
	if _, err = f.order(SiteCommand{1, "wood", 1}, "next"); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT balance_after FROM resource_ledger WHERE city_id=? AND source_type=1 AND reason=1 AND resource_type=4 AND effective_at=?", f.joined.CityID, o.FinishAt) != 730683333 {
		t.Fatal("new rate not persisted")
	}
}

func TestMySQLGoldCapacityAndMain(t *testing.T) {
	f := paidFixture(t)
	db, ctx := f.s.DB, t.Context()
	o, err := f.order(SiteCommand{24, "warehouse", 2}, "warehouse")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE city_mist_stock SET wood=1200000000,wood_carry=3100 WHERE city_id=?", f.joined.CityID)
	f.clock.Add(60)
	tx, p := f.stagedDebit(t, o)
	if err = f.s.commitPaidCompletion(ctx, tx, p); err != nil {
		t.Fatal(err)
	}
	if got := f.city(t).Economy; got.Balance.Wood != 1200*models.Unit || got.Carry[0] != 0 || got.Warehouse != 1700*models.Unit || got.Population != 5 || got.Rate.Crop != 13*models.Unit {
		t.Fatal(got)
	}
	f.clock.Add(60)
	if got := f.city(t).Economy; got.Balance.Wood != 1200200000 {
		t.Fatal(got)
	}
	main, err := f.order(SiteCommand{mainSlot, "main", 2}, "main")
	if err != nil {
		t.Fatal(err)
	}
	tx, p = f.stagedDebit(t, main)
	if err = f.s.commitPaidCompletion(ctx, tx, p); err != nil {
		t.Fatal(err)
	}
	next, err := f.order(SiteCommand{2, "crop", 1}, "new-duration")
	if err != nil {
		t.Fatal(err)
	}
	if !next.StartAt.Equal(main.StartAt) || next.FinishAt.Sub(next.StartAt) != 140*time.Second || main.FinishAt.Sub(main.StartAt) != 2620*time.Second ||
		scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE id=? AND finish_at=? AND completed_at=start_at", main.ID, main.FinishAt) != 1 {
		t.Fatal(main, next)
	}
	if g, err := f.s.Gold(ctx, f.world, f.player); err != nil || g.Balance != 0 {
		t.Fatal(g, err)
	}
	f.clock.Store(next.FinishAt.Unix() + 4)
	if err = f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE id=? AND completed_at=finish_at AND gold_ledger_id IS NULL", next.ID) != 1 {
		t.Fatal("natural path")
	}
}

func TestMySQLPaidEvidenceAudit(t *testing.T) {
	f := paidFixture(t)
	s, ctx := f.s, t.Context()
	first, err := f.order(SiteCommand{2, "crop", 1}, "audit")
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Add(60)
	tx, p := f.stagedDebit(t, first)
	if err = s.commitPaidCompletion(ctx, tx, p); err != nil {
		t.Fatal(err)
	}
	audit := func(badMembers, badOrders int64) {
		t.Helper()
		a, err := s.AuditGold(ctx, f.world)
		if err != nil || a.Mismatches != badMembers || a.OrderMismatches != badOrders {
			t.Fatal(a, err)
		}
	}
	audit(0, 0)
	exec(t, s.DB, "UPDATE command_request SET result='{}' WHERE command_type=2")
	audit(1, 0)
	exec(t, s.DB, "UPDATE gold_ledger SET order_id=order_id+10 WHERE id=?", p.Ledger)
	audit(1, 1)
	exec(t, s.DB, "DELETE FROM gold_ledger WHERE id=?", p.Ledger)
	exec(t, s.DB, "UPDATE gold_wallet SET balance=4 WHERE world_id=?", f.world)
	audit(0, 1)
}
