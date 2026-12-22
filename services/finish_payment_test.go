package services

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestFinishPayment(t *testing.T) {
	for _, tc := range []struct {
		site    SiteCommand
		elapsed int64
	}{{SiteCommand{2, "crop", 1}, 60}, {SiteCommand{30, "rally", 1}, 0}, {SiteCommand{24, "warehouse", 2}, -1}} {
		t.Run(tc.site.Code, func(t *testing.T) {
			f := paidFixture(t)
			ctx := t.Context()
			db := f.s.DB
			o, err := f.order(tc.site, "original")
			if err != nil {
				t.Fatal(err)
			}
			target := FinishTarget{f.world, f.player, f.joined.CityID, o.ID}
			if tc.elapsed < 0 {
				f.clock.Store(o.FinishAt.Unix() - 1)
			} else {
				f.clock.Add(tc.elapsed)
			}
			c := confirmed("pay")
			r, err := f.s.FinishNow(ctx, target, c)
			if err != nil || r.Result != "paid" || r.Order != o.ID || r.Charged != 2 || *r.Balance != 2 || r.Saved != o.FinishAt.Unix()-f.clock.Load() || r.Completed.Unix() != f.clock.Load() {
				t.Fatal(r, err)
			}
			checkStoredCity(t, f, 3)
			if scalar(t, db, "SELECT level FROM city_building WHERE id=?", o.BuildingID) != int64(tc.site.TargetLevel) || scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND reason=2", target.City) != 4 {
				t.Fatal("level or material cost")
			}
			if got, e := f.s.FinishNow(ctx, target, c); e != nil || !reflect.DeepEqual(got, r) {
				t.Fatal(got, e)
			}
			if got, e := f.s.FinishResult(ctx, target, c.Request); e != nil || !reflect.DeepEqual(got, r) {
				t.Fatal(got, e)
			}
			if tc.site.Code == "crop" {
				if econ := f.city(t).Economy; econ.Balance.Crop != 730233333 || econ.Rate.Crop != 18000000 {
					t.Fatal(econ)
				}
				f.clock.Store(o.FinishAt.Unix())
				if econ := f.city(t).Economy; econ.Balance.Crop != 730683333 {
					t.Fatal(econ)
				}
			}
			next, e := f.order(SiteCommand{1, "wood", 1}, "next")
			if e != nil {
				t.Fatal(e)
			}
			target.Order = next.ID
			if _, e = f.s.FinishNow(ctx, target, c); !errors.Is(e, ErrConflict) {
				t.Fatal(e)
			}
			if _, e = f.s.FinishNow(ctx, target, confirmed("new")); !errors.Is(e, ErrBalanceChanged) {
				t.Fatal(e)
			}
			c.Request = "new"
			c.Balance = 2
			if got, e := f.s.FinishNow(ctx, target, c); e != nil || *got.Balance != 0 {
				t.Fatal(got, e)
			}
			target.Order = o.ID
			if got, e := f.s.FinishResult(ctx, target, "pay"); e != nil || *got.Balance != 2 {
				t.Fatal(got, e)
			}
			if a, e := f.s.AuditGold(ctx, f.world); e != nil || a.Mismatches+a.OrderMismatches != 0 {
				t.Fatal(a, e)
			}
		})
	}
}

func TestFinishRollback(t *testing.T) {
	f := paidFixture(t)
	target := f.finishTarget(t)
	ctx := t.Context()
	db := f.s.DB
	f.clock.Add(60)
	for _, step := range []string{"UPDATE ON gold_wallet", "INSERT ON gold_ledger", "INSERT ON command_request", "INSERT ON resource_ledger", "UPDATE ON city_building", "UPDATE ON game_order", "UPDATE ON world_event", "UPDATE ON city_mist_stock"} {
		t.Run(step, func(t *testing.T) {
			exec(t, db, "CREATE TRIGGER stop_finish BEFORE "+step+" FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='stop_finish'")
			defer exec(t, db, "DROP TRIGGER stop_finish")
			r, e := f.s.FinishNow(ctx, target, confirmed("rollback"))
			if e == nil || !strings.Contains(e.Error(), "stop_finish") || r.Charged != 0 {
				t.Fatal(r, e)
			}
			checkStoredCity(t, f, 2)
			if scalar(t, db, "SELECT balance FROM gold_wallet WHERE world_player_id=?", f.joined.WorldPlayerID) != 4 ||
				scalar(t, db, "SELECT COUNT(*) FROM gold_ledger WHERE reason=3") != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM command_request WHERE command_type=2") != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM resource_ledger WHERE city_id=? AND source_type=2", target.City) != 0 ||
				scalar(t, db, "SELECT COUNT(*) FROM world_event WHERE world_id=? AND status=0", f.world) != 1 {
				t.Fatal("partial transaction")
			}
		})
	}
	f.clock.Add(91)
	if r, e := f.s.FinishNow(ctx, target, confirmed("rollback")); e != nil || r.Result != "completed_naturally" || r.Charged != 0 || r.Completed.Unix() != f.clock.Load()-1 {
		t.Fatal(r, e)
	}
	checkStoredCity(t, f, 3)
	// A later failed payment must not roll back the independently settled event.
	next, e := f.order(SiteCommand{1, "wood", 1}, "new")
	if e != nil {
		t.Fatal(e)
	}
	target.Order = next.ID
	exec(t, db, "CREATE TRIGGER fail_next BEFORE UPDATE ON world_event FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='fail_next'")
	if _, e = f.s.FinishNow(ctx, target, confirmed("rollback")); e == nil || !strings.Contains(e.Error(), "fail_next") {
		t.Fatal(e)
	}
	checkStoredCity(t, f, 4)
	if scalar(t, db, "SELECT COUNT(*) FROM game_order WHERE city_id=? AND status=1 AND completed_at=finish_at", target.City) != 1 {
		t.Fatal("lost catch-up")
	}
}
