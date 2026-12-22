package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func (f *fixture) finishTarget(t *testing.T) FinishTarget {
	t.Helper()
	o, err := f.order(SiteCommand{2, "crop", 1}, "farm")
	if err != nil {
		t.Fatal(err)
	}
	return FinishTarget{f.world, f.player, f.joined.CityID, o.ID}
}

func TestFinishQuote(t *testing.T) {
	f := paidFixture(t)
	target := f.finishTarget(t)
	ctx := t.Context()
	q, err := f.s.FinishQuote(ctx, target)
	if err != nil || !q.Available || q.Remaining != 150 || q.Code != "crop" || q.Price != 2 || q.Balance != 4 || *q.After != 2 {
		t.Fatal(q, err)
	}
	b, _ := json.Marshal(q)
	for _, v := range []string{`"price":"2"`, `"balance_after":"2"`, `"building_id":"`, `"order_id":"`} {
		if !strings.Contains(string(b), v) {
			t.Fatal(string(b))
		}
	}
	for _, bad := range []FinishTarget{{f.world, f.player + 1, target.City, target.Order}, {f.world + 1, f.player, target.City, target.Order}, {f.world, f.player, target.City, target.Order + 1}} {
		if got, e := f.s.FinishQuote(ctx, bad); !errors.Is(e, ErrForbidden) || got.Balance != 0 || got.Order != 0 {
			t.Fatal(got, e)
		}
		if got, e := f.s.FinishResult(ctx, bad, ""); !errors.Is(e, ErrForbidden) || got.Order != 0 {
			t.Fatal(got, e)
		}
	}
	f.clock.Store(q.Finish.Unix() - 1)
	if q, err = f.s.FinishQuote(ctx, target); err != nil || !q.Available || q.Remaining != 1 {
		t.Fatal(q, err)
	}
	f.clock.Add(1)
	if q, err = f.s.FinishQuote(ctx, target); err != nil || q.Available || q.Reason != "settling" {
		t.Fatal(q, err)
	}
	if r, e := f.s.FinishResult(ctx, target, ""); e != nil || r.Result != "pending" {
		t.Fatal(r, e)
	}
	if scalar(t, f.s.DB, "SELECT COUNT(*) FROM gold_ledger WHERE reason=3") != 0 {
		t.Fatal("read charged")
	}
}

func confirmed(id string) FinishCommand { return FinishCommand{id, trialQuoteVersion, 2, 4} }

func TestFinishLockedChecks(t *testing.T) {
	f := paidFixture(t)
	target := f.finishTarget(t)
	db := f.s.DB
	ctx := t.Context()
	c := confirmed("try")
	reject := func(c FinishCommand, want error) {
		t.Helper()
		if r, e := f.s.FinishNow(ctx, target, c); !errors.Is(e, want) || r.Charged != 0 {
			t.Fatal(r, e, want)
		}
	}
	reject(FinishCommand{"try", "v2", 2, 4}, ErrQuoteChanged)
	reject(FinishCommand{"try", c.Version, 1, 4}, ErrQuoteChanged)
	reject(FinishCommand{"try", c.Version, 2, 2}, ErrBalanceChanged)
	exec(t, db, "UPDATE gold_wallet SET balance=1")
	reject(FinishCommand{"try", c.Version, 2, 1}, ErrGoldFunds)
	exec(t, db, "UPDATE gold_wallet SET balance=4")
	exec(t, db, "UPDATE game_world SET status=2 WHERE id=?", f.world)
	reject(c, ErrUnavailable)
	exec(t, db, "UPDATE game_world SET status=1 WHERE id=?", f.world)
	exec(t, db, "UPDATE world_event SET status=2 WHERE world_id=?", f.world)
	reject(c, ErrBlocked)
	exec(t, db, "UPDATE world_event SET status=0,retry_after=due_at+INTERVAL 1 MINUTE WHERE world_id=?", f.world)
	reject(c, ErrBlocked)
	exec(t, db, "UPDATE world_event SET retry_after=NULL,city_id=0 WHERE world_id=?", f.world)
	reject(c, ErrBlocked)
	exec(t, db, "UPDATE world_event SET city_id=? WHERE world_id=?", target.City, f.world)
	if _, e := f.s.changeGoldPolicy(ctx, f.world, 2, true, false); e != nil {
		t.Fatal(e)
	}
	reject(c, ErrFinishDisabled)
	f.clock.Add(150)
	f.s.MaxCatchup = 0
	reject(c, ErrBacklog)
	f.s.MaxCatchup = 1
	if r, e := f.s.FinishNow(ctx, target, c); e != nil || r.Result != "completed_naturally" || r.Charged != 0 {
		t.Fatal(r, e)
	}
	if scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE command_type=2") != 0 || scalar(t, db, "SELECT balance FROM gold_wallet") != 4 {
		t.Fatal("stored rejection or charge")
	}
}

func TestFinishWalletWait(t *testing.T) {
	f := paidFixture(t)
	target := f.finishTarget(t)
	db := f.s.DB
	tx, e := db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	if _, e = tx.Exec("UPDATE gold_wallet SET balance=balance WHERE world_id=?", target.World); e != nil {
		t.Fatal(e)
	}
	f.clock.Add(149)
	type answer struct {
		r FinishResult
		e error
	}
	done := make(chan answer, 1)
	go func() { r, e := f.s.FinishNow(t.Context(), target, confirmed("lock")); done <- answer{r, e} }()
	deadline := time.Now().Add(5 * time.Second)
	for scalar(t, db, "SELECT COUNT(*) FROM performance_schema.data_locks WHERE OBJECT_SCHEMA=DATABASE() AND OBJECT_NAME='gold_wallet' AND LOCK_STATUS='WAITING'") == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no wallet lock wait")
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.clock.Add(1)
	tx.Rollback()
	a := <-done
	if a.e != nil || a.r.Result != "completed_naturally" || a.r.Charged != 0 || a.r.Completed.Unix() != f.clock.Load() || scalar(t, db, "SELECT balance FROM gold_wallet") != 4 {
		t.Fatal(a.r, a.e)
	}
}

func TestFinishReplay(t *testing.T) {
	f := paidFixture(t)
	ctx := t.Context()
	o, e := f.order(SiteCommand{2, "crop", 1}, "farm")
	if e != nil {
		t.Fatal(e)
	}
	target := FinishTarget{f.world, f.player, f.joined.CityID, o.ID}
	tx, p := f.stagedDebit(t, o)
	c := confirmed(p.Request)
	k, e := target.key(c)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec("UPDATE command_request SET payload_hash=?,result=JSON_SET(result,'$.result','paid','$.charged','2','$.saved_seconds',150) WHERE command_type=2", k.hash); e != nil {
		t.Fatal(e)
	}
	if e = f.s.commitPaidCompletion(ctx, tx, p); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.changeGoldPolicy(ctx, f.world, 2, false, false); e != nil {
		t.Fatal(e)
	}
	exec(t, f.s.DB, "UPDATE game_world SET status=2 WHERE id=?", f.world)
	for _, fn := range []func() (FinishResult, error){
		func() (FinishResult, error) { return f.s.FinishResult(ctx, target, c.Request) },
		func() (FinishResult, error) { return f.s.FinishNow(ctx, target, c) },
	} {
		r, e := fn()
		if e != nil || r.Result != "paid" || r.Ledger != p.Ledger || *r.Balance != 2 {
			t.Fatal(r, e)
		}
	}
	for _, bad := range []FinishCommand{confirmed("farm"), {c.Request, "v2", 2, 4}, {c.Request, c.Version, 1, 4}, {c.Request, c.Version, 2, 3}} {
		if _, e = f.s.FinishNow(ctx, target, bad); !errors.Is(e, ErrConflict) {
			t.Fatal(bad, e)
		}
	}
	for _, other := range []FinishTarget{{target.World, target.Player, target.City, target.Order + 1}, {target.World, target.Player, target.City + 1, target.Order}} {
		k2, e := other.key(c)
		if e != nil || k2.hash == k.hash {
			t.Fatal("same digest", e)
		}
	}
	if _, e = f.order(SiteCommand{2, "crop", 1}, c.Request); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	if r, e := f.s.FinishResult(ctx, target, fmt.Sprintf("other-%d", o.ID)); e != nil || r.Result != "already_paid" || r.Balance != nil || r.Charged != 0 {
		t.Fatal(r, e)
	}
	target.Player++
	if r, e := f.s.FinishNow(ctx, target, c); !errors.Is(e, ErrForbidden) || r.Balance != nil {
		t.Fatal(r, e)
	}
}
