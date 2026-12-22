package services

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

func readyTraining(t *testing.T) (*fixture, TrainingTarget) {
	t.Helper()
	f, target := trainingFixture(t)
	o := trainingBarracks(t, f, target)
	f.clock.Store(o.FinishAt.Unix())
	if err := f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	return f, target
}

func trainingCommand(t *testing.T, f *fixture, target TrainingTarget, request string, quantity int64) TrainingCommand {
	t.Helper()
	q, err := f.s.TrainingPreview(t.Context(), target, "obs_shield", quantity)
	if err != nil || q.Version == "" {
		t.Fatal(q, err)
	}
	return TrainingCommand{Request: request, Code: "obs_shield", Quantity: quantity, Version: q.Version}
}

func compareTrainingProjection(t *testing.T, f *fixture, target TrainingTarget) {
	t.Helper()
	ctx := t.Context()
	tx, err := f.s.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var row citystate.Record
	if err = tx.QueryRowContext(ctx, "SELECT "+citystate.Columns+" FROM city_mist_stock s WHERE s.city_id=?", target.City).Scan(row.Dest()...); err != nil {
		t.Fatal(err)
	}
	if err = row.Decode(); err != nil {
		t.Fatal(err)
	}
	r, err := models.LoadMist(ctx, tx, target.City)
	if err != nil {
		t.Fatal(err)
	}
	derived, err := citystate.Derive(ctx, tx, target.City, r)
	if err != nil {
		t.Fatal(err)
	}
	derived.Revision = row.Revision
	if !reflect.DeepEqual(derived, row.State) {
		t.Fatalf("training projection diverged: %+v %+v", derived, row.State)
	}
}

func TestMySQLTrainingOrder(t *testing.T) {
	f, target := readyTraining(t)
	s, db, ctx := f.s, f.s.DB, t.Context()
	// One lot of iron and just enough crop capacity: the existing training
	// and additive build paths are exercised without any wall-clock waiting.
	exec(t, db, "UPDATE city_mist_stock SET iron=59999999,iron_carry=0 WHERE city_id=?", target.City)
	command := trainingCommand(t, f, target, "order-a", 1)
	if _, err := s.Train(ctx, target, command); !errors.Is(err, ErrFunds) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE city_mist_stock SET iron=60000000 WHERE city_id=?", target.City)
	before := f.city(t)
	stale := command
	stale.Version = "stale"
	if _, err := s.Train(ctx, target, stale); !errors.Is(err, ErrQuoteChanged) {
		t.Fatal(err)
	}
	for _, n := range []int64{-1, 0, 21, 9223372036854775807} {
		invalid := command
		invalid.Quantity = n
		if _, err := s.Train(ctx, target, invalid); !errors.Is(err, ErrInvalid) {
			t.Fatal(n, err)
		}
	}
	if !reflect.DeepEqual(before, f.city(t)) || scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE command_type=3") != 0 {
		t.Fatal("rejected command changed state")
	}
	type attempt struct {
		receipt TrainingReceipt
		err     error
	}
	wait := make(chan struct{})
	results := make(chan attempt, 2)
	for _, request := range []string{"order-a", "order-b"} {
		c := command
		c.Request = request
		go func() {
			<-wait
			r, err := s.Train(ctx, target, c)
			results <- attempt{r, err}
		}()
	}
	close(wait)
	var out TrainingReceipt
	var successful, pending int
	for range 2 {
		r := <-results
		switch {
		case r.err == nil:
			out = r.receipt
			successful++
		case errors.Is(r.err, ErrTrainingPending):
			pending++
		default:
			t.Fatal(r.err)
		}
	}
	after := f.city(t)
	if successful != 1 || pending != 1 || out.Order.ID <= 0 || out.Order.Quantity != 1 ||
		out.Order.Finish.Unix()-out.Order.Start.Unix() != 300 || out.Revision != before.ReadRevision+1 ||
		after.ActiveTraining == nil || *after.ActiveTraining != out.Order ||
		after.Economy.Balance.Iron != 0 || after.Economy.Rate.Crop != before.Economy.Rate.Crop ||
		len(after.Garrison) != 0 || after.TroopReserved != models.Unit || !after.Projection.NextEvent.Equal(out.Order.Finish) {
		t.Fatalf("invalid atomic order: %+v, %+v", out, after)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE queue_type=2") != 1 ||
		scalar(t, db, `SELECT COUNT(*) FROM world_event WHERE event_type=2 AND priority=20 AND subject_type=1 AND subject_id=? AND city_id=?`, out.Order.ID, target.City) != 1 ||
		scalar(t, db, `SELECT COUNT(*) FROM resource_ledger l JOIN command_request c ON c.id=l.source_id
 WHERE c.command_type=3 AND l.source_type=1 AND l.line_no=2 AND l.reason=2 AND l.delta<0 AND l.balance_before+l.delta=l.balance_after`) != 4 {
		t.Fatal("invalid order, event or debit ledger cardinality")
	}
	compareTrainingProjection(t, f, target)
	q, err := s.TrainingPreview(ctx, target, command.Code, 1)
	if err != nil || q.Max != 0 || !reflect.DeepEqual(q.Reasons, []string{"queue_busy"}) {
		t.Fatal(q, err)
	}
	// Market construction runs in parallel, while upkeep capacity is reserved.
	exec(t, db, "UPDATE city_mist_stock SET iron=120000000 WHERE city_id=?", target.City)
	build := trainingBuild(t, f, target, SiteCommand{20, "market", 1})
	city := f.city(t)
	if city.ActiveTraining.ID != out.Order.ID || city.ActiveOrder.ID != build.ID {
		t.Fatal(city)
	}
	compareTrainingProjection(t, f, target)
	// Confirm the authority check prevents a second batch even if a
	// projection is unexpectedly cleared. Restore it before reconciling.
	exec(t, db, "UPDATE city_mist_stock SET active_training=NULL WHERE city_id=?", target.City)
	rejected := command
	rejected.Request = "missing-projected-slot"
	if _, err := s.Train(ctx, target, rejected); !errors.Is(err, ErrTrainingPending) {
		t.Fatal("lost projection must not allow a second order", err)
	}
	exec(t, db, `UPDATE city_mist_stock SET active_training=(
 SELECT result->'$.order' FROM command_request WHERE command_type=3 AND world_id=?) WHERE city_id=?`, target.World, target.City)
	compareTrainingProjection(t, f, target)

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	duplicate, err := tx.ExecContext(ctx, `INSERT INTO game_order
 (world_id,city_id,queue_type,order_type,troop_type_id,quantity,cost_snapshot,training_snapshot,start_at,finish_at)
 SELECT world_id,city_id,queue_type,order_type,troop_type_id,quantity,cost_snapshot,training_snapshot,start_at,finish_at FROM game_order WHERE id=?`, out.Order.ID)
	if err != nil {
		t.Fatal(err)
	}
	id, err := duplicate.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO world_event(world_id,city_id,event_type,subject_type,subject_id,due_at,priority)
 VALUES(?,?,2,1,?,?,20)`, target.World, target.City, id, out.Order.Finish); err != nil {
		t.Fatal(err)
	}
	stock, err := models.LoadMist(ctx, tx, target.City)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := citystate.Derive(ctx, tx, target.City, stock); err == nil || err.Error() != "multiple active training orders" {
		t.Fatal("duplicate training missing from reconciliation", err)
	}
}

func TestMySQLTrainingMaxBatchAndBuildingReserve(t *testing.T) {
	f, target := readyTraining(t)
	db, ctx := f.s.DB, t.Context()
	// Verify the upper batch bound with a synthetic well-supplied city. Rebuild
	// the projection from valid crop fields and the authoritative stock.
	for _, slot := range []int{2, 7, 9, 14} {
		exec(t, db, "UPDATE city_building SET level=1 WHERE city_id=? AND slot_no=?", target.City, slot)
	}
	exec(t, db, "UPDATE city_mist_stock SET wood=1200000000,clay=1200000000,iron=1200000000,crop=1200000000,wood_carry=0,clay_carry=0,iron_carry=0,crop_carry=0 WHERE city_id=?", target.City)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	r, err := models.LoadMist(ctx, tx, target.City)
	if err != nil {
		t.Fatal(err)
	}
	state, err := citystate.Derive(ctx, tx, target.City, r)
	if err != nil {
		t.Fatal(err)
	}
	state.Revision = scalar(t, db, "SELECT read_rev FROM city_mist_stock WHERE city_id=?", target.City)
	if err = state.Save(ctx, tx, target.City, true); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	command := trainingCommand(t, f, target, "max", 20)
	out, err := f.s.Train(ctx, target, command)
	if err != nil || out.Order.Quantity != 20 || out.Order.Reserved != 20*models.Unit {
		t.Fatal(out, err)
	}
	exec(t, db, "UPDATE city_mist_stock SET iron=120000000 WHERE city_id=?", target.City)
	if _, err = f.order(SiteCommand{20, "market", 1}, "market-with-training"); !errors.Is(err, ErrCrop) {
		t.Fatal(fmt.Errorf("expected construction reservation conflict: %v", err))
	}
}
