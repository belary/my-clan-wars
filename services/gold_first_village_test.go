package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestGoldResidenceBoundary(t *testing.T) {
	f := paidFixture(t)
	for level := 2; level <= 5; level++ {
		f.clock.Add(7 * 86400)
		order, err := f.order(SiteCommand{29, "main", level}, fmt.Sprintf("main-%d", level))
		if err != nil {
			t.Fatal(level, err)
		}
		f.clock.Store(order.FinishAt.Unix())
		if err = f.s.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	f.clock.Add(7 * 86400)
	order, err := f.order(SiteCommand{19, "residence", 1}, "residence")
	if err != nil {
		t.Fatal(err)
	}
	target := FinishTarget{f.world, f.player, f.joined.CityID, order.ID}
	quote, err := f.s.FinishQuote(t.Context(), target)
	if err != nil || quote.Available || quote.Reason != "unsupported_building" {
		t.Fatal(quote, err)
	}
	if _, err = f.s.FinishNow(t.Context(), target, confirmed("residence-payment")); !errors.Is(err, ErrFinishType) {
		t.Fatal(err)
	}
	f.clock.Store(order.FinishAt.Unix())
	if err = f.s.Tick(t.Context()); err != nil {
		t.Fatal(err)
	}
	audit, err := f.s.AuditGold(t.Context(), f.world)
	if err != nil || audit.Debits != 0 || audit.Mismatches+audit.OrderMismatches != 0 {
		t.Fatal(audit, err)
	}
}

// Seven identical construction orders per group. Business time is controlled
// to reproduce the ideal comparison and a fixed operator cadence.
func TestGoldFirstVillage(t *testing.T) {
	steps := []SiteCommand{{2, "crop", 1}, {5, "clay", 1}, {1, "wood", 1}, {3, "iron", 1}, {29, "main", 2}, {29, "main", 3}, {19, "market", 1}}
	plans := []struct {
		name  string
		paid  map[string]bool
		ideal int64
	}{
		{"natural", nil, 8590}, {"short", map[string]bool{"crop": true, "clay": true}, 8220}, {"long", map[string]bool{"main": true}, 2750},
	}
	for _, plan := range plans {
		t.Run(plan.name, func(t *testing.T) {
			for _, op := range []int64{0, 5} {
				t.Run(fmt.Sprintf("operator-%ds", op), func(t *testing.T) {
					f := paidFixture(t)
					ctx := t.Context()
					start := f.clock.Load()
					var waits, saved, actions, resourceWait, spent int64
					operationStart := time.Now()
					var samples []int64
					for i, step := range steps {
						f.clock.Add(op)
						actions += op
						before := time.Now()
						order, err := f.order(step, fmt.Sprintf("build-%d", i))
						samples = append(samples, time.Since(before).Microseconds())
						if err != nil {
							t.Fatalf("step %d could not start immediately: %v", i, err)
						}
						if plan.paid[step.Code] {
							f.clock.Add(op)
							actions += op
							target := FinishTarget{f.world, f.player, f.joined.CityID, order.ID}
							quote, err := f.s.FinishQuote(ctx, target)
							if err != nil || !quote.Available {
								t.Fatal(quote, err)
							}
							result, err := f.s.FinishNow(ctx, target, FinishCommand{fmt.Sprintf("pay-%d", i), quote.Version, quote.Price, quote.Balance})
							if err != nil || result.Result != "paid" || result.Charged != 2 {
								t.Fatal(result, err)
							}
							spent += result.Charged
							saved += result.Saved
						} else {
							wait := order.FinishAt.Unix() - f.clock.Load()
							waits += wait
							f.clock.Add(wait)
							if err = f.s.Tick(ctx); err != nil {
								t.Fatal(err)
							}
						}
						if f.city(t).ActiveOrder != nil {
							t.Fatal("slot not released")
						}
					}
					marketAt := f.clock.Load() - start
					if marketAt != plan.ideal+(7+spent/2)*op || marketAt != waits+actions+resourceWait {
						t.Fatal(marketAt, waits, actions)
					}
					audit, err := f.s.AuditGold(ctx, f.world)
					if err != nil || audit.Mismatches+audit.OrderMismatches != 0 || audit.Debits != spent || spent != 0 && spent != 4 {
						t.Fatal(audit, err)
					}
					city := f.city(t)
					stock := city.Economy.Balance.Array()
					if spent == 4 {
						wallet, err := f.s.Gold(ctx, f.world, f.player)
						if err != nil || wallet.Balance != 0 {
							t.Fatal(wallet, err)
						}
					}
					// After the market, another order still completes naturally in every group.
					follow, err := f.order(SiteCommand{5, "clay", 2}, "after-market")
					if err != nil {
						t.Fatal(err)
					}
					f.clock.Store(follow.FinishAt.Unix())
					if err = f.s.Tick(ctx); err != nil {
						t.Fatal(err)
					}
					if scalar(t, f.s.DB, "SELECT COUNT(*) FROM game_order WHERE id=? AND completed_at=finish_at AND gold_ledger_id IS NULL", follow.ID) != 1 {
						t.Fatal("follow-up not natural")
					}
					stockWhole := [4]int64{}
					for i, v := range stock {
						stockWhole[i] = v / models.Unit
					}
					raw, err := json.Marshal(map[string]any{"group": plan.name, "operator_seconds_per_action": op, "market_seconds": marketAt,
						"natural_wait_seconds": waits, "operation_seconds": actions, "material_wait_seconds": resourceWait, "coins_spent": spent, "saved_seconds": saved,
						"stock_whole_at_market": stockWhole, "build_samples_us": samples, "wall_elapsed_ms": time.Since(operationStart).Milliseconds()})
					if err != nil {
						t.Fatal(err)
					}
					t.Log(string(raw))
				})
			}
		})
	}
}
