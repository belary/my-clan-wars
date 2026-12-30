package services

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"my-clan-wars/internal/citystate"
	"my-clan-wars/models"
)

func governanceTarget(f *fixture) TrainingTarget {
	return TrainingTarget{World: f.world, Player: f.player, City: f.joined.CityID}
}

func freeGovernance(id, mode string, version int64) GovernanceCommand {
	return GovernanceCommand{Request: id, Mode: mode, Payment: "free", Expected: &version}
}

func chooseGovernance(t *testing.T, f *fixture, c GovernanceCommand) GovernanceReceipt {
	t.Helper()
	r, err := f.s.SwitchGovernance(t.Context(), governanceTarget(f), c)
	if err != nil {
		t.Fatal(r, err)
	}
	return r
}

func TestMySQLGovernanceChoice(t *testing.T) {
	f := mistFixture(t)
	target := governanceTarget(f)
	initial := f.city(t).Governance
	if initial.Mode != models.GovernanceNone || initial.Version != 0 || initial.Effective != nil || len(initial.Options) != 2 {
		t.Fatal(initial)
	}
	c := freeGovernance("first", models.GovernanceCommerce, 0)
	wrong := target
	wrong.Player = scalar(t, f.s.DB, "SELECT id FROM player WHERE id<>? ORDER BY id DESC LIMIT 1", f.player)
	if _, err := f.s.SwitchGovernance(t.Context(), wrong, c); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	later := freeGovernance("later", "pacify", 0)
	if _, err := f.s.SwitchGovernance(t.Context(), target, later); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	start := make(chan struct{})
	type result struct {
		r   GovernanceReceipt
		err error
	}
	results := make(chan result, 2)
	for _, cmd := range []GovernanceCommand{c, freeGovernance("race", models.GovernanceMilitary, 0)} {
		go func() {
			<-start
			r, err := f.s.SwitchGovernance(t.Context(), target, cmd)
			results <- result{r, err}
		}()
	}
	close(start)
	var winner GovernanceReceipt
	var conflicts int
	for range 2 {
		out := <-results
		if out.err == nil {
			winner = out.r
		} else if errors.Is(out.err, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(out.err)
		}
	}
	if winner.Version == 0 || conflicts != 1 || f.city(t).Governance.Mode != winner.Mode {
		t.Fatal(winner, conflicts)
	}
	mode := models.GovernanceMilitary
	if winner.Mode == mode {
		mode = models.GovernanceCommerce
	}
	next := freeGovernance("switch", mode, winner.Version)
	f.clock.Add(3599)
	if _, err := f.s.SwitchGovernance(t.Context(), target, next); !errors.Is(err, ErrGovernanceWaiting) {
		t.Fatal(err)
	}
	f.clock.Add(1)
	switched := chooseGovernance(t, f, next)
	if switched.Charged != 0 || switched.Version == winner.Version {
		t.Fatal(switched)
	}
	if replay := chooseGovernance(t, f, next); replay != switched {
		t.Fatal(replay, switched)
	}
	next.Mode = winner.Mode
	if _, err := f.s.SwitchGovernance(t.Context(), target, next); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}

func TestMySQLGovernanceProduction(t *testing.T) {
	f := mistFixture(t)
	f.clock.Add(1800)
	commerce := chooseGovernance(t, f, freeGovernance("commerce", models.GovernanceCommerce, 0))
	city := f.city(t)
	if city.Economy.Balance.Wood != 756*models.Unit || city.Economy.Rate.Wood != 13200000 || city.Economy.Rate.Crop != 14*models.Unit {
		t.Fatal(city.Economy)
	}
	f.clock.Add(3600)
	military := chooseGovernance(t, f, freeGovernance("military", models.GovernanceMilitary, commerce.Version))
	if city = f.city(t); city.Economy.Balance.Wood != 769200000 || city.Economy.Balance.Clay != 769200000 || city.Economy.Balance.Iron != 769200000 {
		t.Fatal(city.Economy)
	}
	f.clock.Add(1800)
	if city = f.city(t); city.Economy.Balance.Wood != 775200000 || city.Economy.Rate.Wood != 12*models.Unit {
		t.Fatal(city.Economy)
	}
	f.clock.Add(1800)
	commerce = chooseGovernance(t, f, freeGovernance("commerce-again", models.GovernanceCommerce, military.Version))
	target := governanceTarget(f)
	// Exercise an actual building finish in the same second as a switch.
	f.clock.Add(3600)
	order, err := f.order(SiteCommand{1, "wood", 1}, "governance-wood")
	if err != nil {
		t.Fatal(err)
	}
	f.clock.Store(order.FinishAt.Unix())
	exec(t, f.s.DB, "UPDATE world_event SET retry_after=? WHERE city_id=? AND status=0", order.FinishAt.Add(time.Second), target.City)
	change := freeGovernance("after-wood", models.GovernanceMilitary, commerce.Version)
	if _, err = f.s.SwitchGovernance(t.Context(), target, change); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	exec(t, f.s.DB, "UPDATE world_event SET retry_after=NULL WHERE city_id=? AND status=0", target.City)
	previous := f.city(t).Economy
	chooseGovernance(t, f, change)
	if city = f.city(t); city.ActiveOrder != nil || city.Economy.Balance != previous.Balance || city.Economy.Rate.Wood <= 12*models.Unit {
		t.Fatal(city.Economy, previous)
	}
	compareTrainingProjection(t, f, target)
	built := f.city(t)
	f.clock.Add(3600)
	commercial := chooseGovernance(t, f, freeGovernance("after-upgrade", models.GovernanceCommerce, built.Governance.Version))
	run := f.city(t)
	if run.Economy.Rate.Wood != built.Economy.Rate.Wood+built.Economy.Rate.Wood/10 {
		t.Fatal(run.Economy)
	}
	// An offline read and a write both saturate inventory and discard carry.
	f.clock.Add(3600 * 48)
	restarted := &GameService{DB: f.s.DB, Now: f.s.Now, MaxCatchup: 64}
	projected, err := restarted.City(t.Context(), target.World, target.Player, target.City)
	if err != nil || projected.Economy.Balance.Wood != run.Economy.Warehouse || projected.Projection.Carry[0] != 0 {
		t.Fatal(projected, err)
	}
	before, err := f.s.DB.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer before.Rollback()
	locked, err := lockScope(t.Context(), before, target.World, target.City)
	if err != nil {
		t.Fatal(err)
	}
	battle, err := citystate.DeriveBattle(t.Context(), before, target.City, locked.State, f.s.now(), nil)
	if err != nil || battle.Economy.Rate != run.Economy.Rate {
		t.Fatal(battle, err)
	}
	if err = before.Rollback(); err != nil {
		t.Fatal(err)
	}
	chooseGovernance(t, f, freeGovernance("cap", models.GovernanceMilitary, commercial.Version))
	if got := f.city(t); got.Economy.Balance != projected.Economy.Balance || got.Projection.Carry != projected.Projection.Carry {
		t.Fatal(got.Economy, projected.Economy)
	}
}

func TestMySQLGovernanceTraining(t *testing.T) {
	f, target := readyTraining(t)
	ctx := t.Context()
	stale := trainingCommand(t, f, target, "stale", 3)
	normal, err := f.s.TrainingPreview(ctx, target, "obs_shield", 3)
	if err != nil || normal.UnitSeconds != 300 {
		t.Fatal(normal, err)
	}
	military := chooseGovernance(t, f, freeGovernance("military", models.GovernanceMilitary, 0))
	if _, err = f.s.Train(ctx, target, stale); !errors.Is(err, ErrQuoteChanged) {
		t.Fatal(err)
	}
	f.clock.Add(3540)
	quote, err := f.s.TrainingPreview(ctx, target, "obs_shield", 3)
	if err != nil || quote.UnitSeconds != 270 || quote.Cost != normal.Cost || quote.Option.Upkeep != normal.Option.Upkeep {
		t.Fatal(quote, err)
	}
	batch, err := f.s.Train(ctx, target, TrainingCommand{Request: "accelerated", Code: "obs_shield", Quantity: 3, Version: quote.Version})
	if err != nil || !batch.Order.Finish.Equal(military.Effective.Add(4350*time.Second)) {
		t.Fatal(batch, err)
	}
	f.clock.Add(60)
	chooseGovernance(t, f, freeGovernance("commerce", models.GovernanceCommerce, military.Version))
	f.clock.Store(batch.Order.Finish.Unix())
	restarted := &GameService{DB: f.s.DB, Now: f.s.Now, MaxCatchup: 64}
	if err = restarted.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err = restarted.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	city := f.city(t)
	if city.ActiveTraining != nil || len(city.Garrison) != 1 || city.Garrison[0].Quantity != 3 {
		t.Fatal(city)
	}
	q, err := f.s.TrainingPreview(ctx, target, "obs_shield", 1)
	if err != nil || q.UnitSeconds != 300 {
		t.Fatal(q, err)
	}
	exec(t, f.s.DB, "UPDATE city_mist_stock SET wood=700000000,clay=700000000,iron=700000000,crop=700000000 WHERE city_id=?", target.City)
	for _, slot := range []int{2, 7} {
		farm, err := f.order(SiteCommand{slot, "crop", 1}, fmt.Sprintf("governance-farm-%d", slot))
		if err != nil {
			t.Fatal(err)
		}
		f.clock.Store(farm.FinishAt.Unix())
		if err = f.s.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	stable := trainingBuild(t, f, target, SiteCommand{20, "stable", 1})
	f.clock.Store(stable.FinishAt.Unix())
	if err = f.s.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	ordinary, err := f.s.TrainingPreview(ctx, target, "obs_light_cav", 1)
	if err != nil || ordinary.UnitSeconds != 480 {
		t.Fatal(ordinary, err)
	}
	f.clock.Add(3600)
	chooseGovernance(t, f, freeGovernance("military-cavalry", models.GovernanceMilitary, f.city(t).Governance.Version))
	accelerated, err := f.s.TrainingPreview(ctx, target, "obs_light_cav", 1)
	if err != nil || accelerated.UnitSeconds != 432 || accelerated.Cost != ordinary.Cost || accelerated.Option.Upkeep != ordinary.Option.Upkeep {
		t.Fatal(accelerated, err)
	}
	f.clock.Add(3600)
	oldQuote := trainingCommand(t, f, target, "racing-training", 1)
	change := freeGovernance("racing-governance", models.GovernanceCommerce, f.city(t).Governance.Version)
	start := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		<-start
		_, err := f.s.SwitchGovernance(ctx, target, change)
		done <- err
	}()
	close(start)
	race, trainErr := f.s.Train(ctx, target, oldQuote)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if trainErr == nil {
		if race.Order.Finish.Sub(race.Order.Start) != 270*time.Second {
			t.Fatal(race)
		}
	} else if !errors.Is(trainErr, ErrQuoteChanged) {
		t.Fatal(trainErr)
	}
}

func TestMySQLGovernanceGold(t *testing.T) {
	f := paidFixture(t)
	ctx, db, target := t.Context(), f.s.DB, governanceTarget(f)
	first := chooseGovernance(t, f, freeGovernance("first", models.GovernanceCommerce, 0))
	paid := func(id, mode string, version int64) GovernanceCommand {
		t.Helper()
		q, err := f.s.GovernanceQuote(ctx, target)
		if err != nil || q.Version != version || !q.GoldEnabled {
			t.Fatal(q, err)
		}
		return GovernanceCommand{Request: id, Mode: mode, Expected: &version, Payment: "gold", Price: &q.Price, Balance: &q.Balance, Quote: q.Quote}
	}
	c := paid("pay", models.GovernanceMilitary, first.Version)
	changed := c
	changed.Quote = "old-price"
	if _, err := f.s.SwitchGovernance(ctx, target, changed); !errors.Is(err, ErrQuoteChanged) {
		t.Fatal(err)
	}
	changed = c
	different := int64(3)
	changed.Balance = &different
	if _, err := f.s.SwitchGovernance(ctx, target, changed); !errors.Is(err, ErrBalanceChanged) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE gold_wallet SET balance=0 WHERE world_id=? AND world_player_id=?", target.World, f.joined.WorldPlayerID)
	changed = paid("no-funds", models.GovernanceMilitary, first.Version)
	if _, err := f.s.SwitchGovernance(ctx, target, changed); !errors.Is(err, ErrGoldFunds) {
		t.Fatal(err)
	}
	exec(t, db, "UPDATE gold_wallet SET balance=4 WHERE world_id=? AND world_player_id=?", target.World, f.joined.WorldPlayerID)
	exec(t, db, `CREATE TRIGGER governance_rollback BEFORE UPDATE ON city_mist_stock
        FOR EACH ROW SIGNAL SQLSTATE 'HY000' SET MYSQL_ERRNO=1205,MESSAGE_TEXT='governance rollback'`)
	if _, err := f.s.SwitchGovernance(ctx, target, c); !Transient(err) {
		t.Fatal(err)
	}
	exec(t, db, "DROP TRIGGER governance_rollback")
	if got := scalar(t, db, "SELECT COUNT(*) FROM gold_ledger WHERE reason=4"); got != 0 {
		t.Fatal(got)
	}
	if _, err := f.s.GovernanceResult(ctx, target, c.Request); !errors.Is(err, ErrGovernanceReceiptMissing) {
		t.Fatal(err)
	}
	a := chooseGovernance(t, f, c)
	if a.Charged != 1 || a.Ledger == 0 || *a.Balance != 3 {
		t.Fatal(a)
	}
	concurrent := paid("other", models.GovernanceCommerce, a.Version)
	results := make(chan error, 2)
	for _, id := range []string{"other", "concurrent"} {
		cmd := concurrent
		cmd.Request = id
		go func() { _, err := f.s.SwitchGovernance(ctx, target, cmd); results <- err }()
	}
	var successes int
	for range 2 {
		if err := <-results; err == nil {
			successes++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatal(successes)
	}
	current := f.city(t).Governance
	boundary := paid("already-free", models.GovernanceMilitary, current.Version)
	f.clock.Add(3599)
	wallet, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer wallet.Rollback()
	if _, err = governanceBalance(ctx, wallet, target.World, f.joined.WorldPlayerID, true); err != nil {
		t.Fatal(err)
	}
	type attempt struct {
		receipt GovernanceReceipt
		err     error
	}
	result := make(chan attempt, 1)
	go func() {
		receipt, err := f.s.SwitchGovernance(ctx, target, boundary)
		result <- attempt{receipt, err}
	}()
	deadline := time.Now().Add(4 * time.Second)
	for scalar(t, db, `SELECT COUNT(*) FROM performance_schema.data_lock_waits w
        JOIN performance_schema.data_locks l ON l.ENGINE_LOCK_ID=w.REQUESTING_ENGINE_LOCK_ID
        WHERE l.OBJECT_SCHEMA=DATABASE() AND l.OBJECT_NAME='gold_wallet'`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("switch never reached the wallet lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.clock.Add(1)
	if err = wallet.Rollback(); err != nil {
		t.Fatal(err)
	}
	crossed := <-result
	if crossed.err != nil {
		t.Fatal(crossed.err)
	}
	out := crossed.receipt
	if out.Charged != 0 || out.Ledger != 0 {
		t.Fatal(out)
	}
	disabled := paid("disabled", models.GovernanceCommerce, out.Version)
	if _, err := f.s.SetGoldSpending(ctx, f.world, 2, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SwitchGovernance(ctx, target, disabled); !errors.Is(err, ErrGovernanceGoldDisabled) {
		t.Fatal(err)
	}
	if out, err := f.s.GovernanceResult(ctx, target, c.Request); err != nil || out.Ledger != a.Ledger {
		t.Fatal(out, err)
	}
	if out := chooseGovernance(t, f, c); out.Ledger != a.Ledger || *out.Balance != 3 {
		t.Fatal(out)
	}
	if got, err := f.s.Gold(ctx, target.World, target.Player); err != nil || got.Balance != 2 {
		t.Fatal(got, err)
	}
	audit, err := f.s.AuditGold(ctx, target.World)
	if err != nil || audit.Debits != 2 || audit.Mismatches != 0 || audit.OrderMismatches != 0 || audit.GovernanceMismatches != 0 {
		t.Fatal(audit, err)
	}
	exec(t, db, "DELETE FROM gold_ledger WHERE id=?", a.Ledger)
	audit, err = f.s.AuditGold(ctx, target.World)
	if err != nil || audit.GovernanceMismatches != 1 {
		t.Fatal(audit, err)
	}
}

func TestMySQLGovernanceCompetesWithFinish(t *testing.T) {
	f := paidFixture(t)
	ctx, target := t.Context(), governanceTarget(f)
	first := chooseGovernance(t, f, freeGovernance("first", models.GovernanceCommerce, 0))
	order, err := f.order(SiteCommand{1, "wood", 1}, "build")
	if err != nil {
		t.Fatal(err)
	}
	finish := FinishTarget{World: target.World, Player: target.Player, City: target.City, Order: order.ID}
	fq, err := f.s.FinishQuote(ctx, finish)
	if err != nil || !fq.Available {
		t.Fatal(fq, err)
	}
	gq, err := f.s.GovernanceQuote(ctx, target)
	if err != nil || !gq.GoldEnabled || gq.Balance != fq.Balance {
		t.Fatal(gq, err)
	}
	start := make(chan struct{})
	done := make(chan error, 2)
	go func() {
		<-start
		_, err := f.s.FinishNow(ctx, finish, FinishCommand{Request: "finish", Version: fq.Version, Price: fq.Price, Balance: fq.Balance})
		done <- err
	}()
	go func() {
		<-start
		_, err := f.s.SwitchGovernance(ctx, target, GovernanceCommand{Request: "switch", Mode: models.GovernanceMilitary,
			Payment: "gold", Expected: &first.Version, Price: &gq.Price, Balance: &gq.Balance, Quote: gq.Quote})
		done <- err
	}()
	close(start)
	success := 0
	for range 2 {
		if err := <-done; err == nil {
			success++
		} else if !errors.Is(err, ErrBalanceChanged) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal(success)
	}
	audit, err := f.s.AuditGold(ctx, target.World)
	if err != nil || audit.Mismatches != 0 || audit.GovernanceMismatches != 0 || audit.OrderMismatches != 0 ||
		scalar(t, f.s.DB, "SELECT COUNT(*) FROM gold_ledger WHERE world_id=? AND reason IN (3,4)", target.World) != 1 {
		t.Fatal(audit, err)
	}
}
