package services

import (
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/settings"
)

func TestMySQLWorldGoldPolicy(t *testing.T) {
	ctx := t.Context()
	db, dsn := testdb.OpenWithDSN(t)
	a, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err = settings.MigrateMist(ctx, a.DB, "../migrations"); err != nil {
		t.Fatal(err)
	}
	other, err := settings.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	a.Now = func() time.Time { return now }
	b := &GameService{DB: other, Now: a.Now}
	mist := func(name string) int64 {
		t.Helper()
		id, err := a.CreateMistWorld(ctx, name, 42, os.DirFS("../docs/design"))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	w, second := mist("mist-gold-trial"), mist("ordinary")
	legacy, err := a.CreateDevWorld(ctx, "legacy", 42)
	if err != nil {
		t.Fatal(err)
	}

	check := func(db *sql.DB, id int64, want goldPolicy) {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		got, err := readGoldPolicy(ctx, tx, id)
		if err != nil || got != want {
			t.Fatalf("world=%d got %+v want %+v err=%v", id, got, want, err)
		}
	}
	check(b.DB, w, goldPolicy{})
	if scalar(t, a.DB, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='world_gold_policy' AND column_comment<>''") != 7 {
		t.Fatal("missing policy column documentation")
	}
	if _, err = a.changeGoldPolicy(ctx, legacy, 0, true, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("legacy enable", err)
	}
	for _, grant := range []bool{true, false} {
		if _, err = a.changeGoldPolicy(ctx, w, 0, grant, true); !errors.Is(err, ErrInvalid) {
			t.Fatal("skipped grant stage", err)
		}
	}

	// Two independent connection pools try to publish the same revision.
	results := make(chan error, 2)
	for _, node := range []*GameService{a, b} {
		go func() { _, err := node.changeGoldPolicy(ctx, w, 0, true, false); results <- err }()
	}
	first, last := <-results, <-results
	if first != nil && last == nil {
		first, last = last, first
	}
	if first != nil || !errors.Is(last, ErrConflict) {
		t.Fatal(first, last)
	}
	policy := goldPolicy{Revision: 1, Grant: true, Batch: trialGrantBatch, Quote: trialQuoteVersion}
	check(a.DB, w, policy)
	check(b.DB, w, policy)
	change := func(grant, spend bool) {
		t.Helper()
		got, err := a.changeGoldPolicy(ctx, w, policy.Revision, grant, spend)
		if policy.Grant != grant || policy.Spend != spend {
			policy.Revision++
		}
		policy.Grant, policy.Spend = grant, spend
		if err != nil || got != policy {
			t.Fatal(got, policy, err)
		}
		check(b.DB, w, policy)
	}
	change(true, false)
	change(true, true)
	check(b.DB, second, goldPolicy{})
	check(b.DB, legacy, goldPolicy{})
	change(false, true)
	// A prior non-locking query in the same transaction must not mask
	// a shutdown committed before this instance acquires the world lock.
	stale, err := b.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer stale.Rollback()
	var previous int64
	if err := stale.QueryRowContext(ctx, "SELECT MAX(revision) FROM world_gold_policy WHERE world_id=?", w).Scan(&previous); err != nil || previous != policy.Revision {
		t.Fatal(previous, err)
	}
	change(false, false)
	if got, err := readGoldPolicy(ctx, stale, w); err != nil || got != policy {
		t.Fatal("stale switch state", got, err)
	}
	if err := stale.Rollback(); err != nil {
		t.Fatal(err)
	}
	change(true, false)
	if scalar(t, b.DB, "SELECT COUNT(*) FROM world_gold_policy") != 5 {
		t.Fatal("unexpected revision history")
	}
	if err = settings.MigrateMist(ctx, a.DB, "../migrations"); err != nil {
		t.Fatal(err)
	}
	check(b.DB, w, policy)
	// An old instance cannot interpret an unknown quote as the v1 price.
	_, err = a.DB.ExecContext(ctx, `INSERT INTO world_gold_policy(world_id,revision,grant_enabled,spend_enabled,grant_batch,quote_version)
        VALUES (?,6,1,1,?,'future')`, w, trialGrantBatch)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := b.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if p, err := readGoldPolicy(ctx, tx, w); !errors.Is(err, ErrUnavailable) || p != (goldPolicy{}) {
		t.Fatal(p, err)
	}
}

func TestMySQLGoldOffPreservesConstruction(t *testing.T) {
	f := mistFixture(t)
	ctx := t.Context()
	change := func(rev int64, grant, spend bool) {
		t.Helper()
		if _, err := f.s.changeGoldPolicy(ctx, f.world, rev, grant, spend); err != nil {
			t.Fatal(err)
		}
	}
	change(0, true, false)
	change(1, true, true)
	build := SiteCommand{Slot: 2, Code: "crop", TargetLevel: 1}
	order, err := f.order(build, "natural")
	if err != nil {
		t.Fatal(err)
	}
	change(2, false, false)
	f.clock.Store(order.FinishAt.Unix())
	if err := f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if again, err := f.order(build, "natural"); err != nil || again != order {
		t.Fatal(again, err)
	}
	city := f.city(t)
	if city.ActiveOrder != nil || scalar(t, f.s.DB, "SELECT status FROM game_order WHERE id=?", order.ID) != 1 || city.Economy == nil {
		t.Fatal(city)
	}
}
