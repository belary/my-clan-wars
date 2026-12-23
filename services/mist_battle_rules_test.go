package services

import (
	"math"
	"os"
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestMistBattleEffects(t *testing.T) {
	e, err := prepareMistBattleEffects(os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	if e.Walls[0] != (mistWallEffect{}) || e.Walls[1] != (mistWallEffect{30, 10}) ||
		e.Walls[2] != (mistWallEffect{61, 20}) || e.Walls[20] != (mistWallEffect{806, 200}) {
		t.Fatal(e.Walls)
	}
	h, err := e.protection([]int{0, 1, 10})
	if err != nil || h != 2200*models.Unit {
		t.Fatal(h, err)
	}
	if _, err = e.protection([]int{11}); err == nil {
		t.Fatal("unknown hide level accepted")
	}
}

func TestMistBattleResult(t *testing.T) {
	troops := mistMarchStarterTroops(t)
	a, d := int64(troops[0].Attack), int64(troops[1].Defense)
	wall := mistWallEffect{Permille: 30, Flat: 10}
	for _, tc := range []struct {
		name           string
		countA, skillA int64
		countD, skillD int64
		wall           mistWallEffect
		want           mistBattleResult
	}{
		{"one-on-one", 1, a, 1, d, mistWallEffect{}, mistBattleResult{2, 26, 34, 1, 0}},
		{"bare-defense", 3, a, 2, d, mistWallEffect{}, mistBattleResult{1, 78, 68, 2, 2}},
		{"walled-defense", 3, a, 2, d, wall, mistBattleResult{2, 78, 80, 3, 1}},
		{"wall-only", 1, a, 0, 0, wall, mistBattleResult{1, 26, 10, 0, 0}},
		{"empty", 1, a, 0, 0, mistWallEffect{}, mistBattleResult{1, 26, 0, 0, 0}},
		{"equal", 17, a, 13, d, mistWallEffect{}, mistBattleResult{3, 442, 442, 17, 13}},
		{"wide-exact-product", math.MaxInt64, 1, math.MaxInt64 - 1, 1, mistWallEffect{},
			mistBattleResult{1, math.MaxInt64, math.MaxInt64 - 1, math.MaxInt64 - 1, math.MaxInt64 - 1}},
		{"wide-wall-intermediate", 1, 1, math.MaxInt64, 1, mistWallEffect{}, mistBattleResult{2, 1, math.MaxInt64, 1, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 {
				got, err := resolveMistBattle(tc.countA, tc.skillA, tc.countD, tc.skillD, tc.wall)
				if err != nil || got != tc.want || got.AttackerLoss > tc.countA || got.DefenderLoss > tc.countD {
					t.Fatalf("result=%+v want %+v err=%v", got, tc.want, err)
				}
			}
		})
	}
	if _, err := resolveMistBattle(math.MaxInt64, 2, 0, 0, mistWallEffect{}); err == nil {
		t.Fatal("overflowing attack accepted")
	}
	if _, err := resolveMistBattle(1, 1, math.MaxInt64, 1, wall); err == nil {
		t.Fatal("overflowing defense accepted")
	}
}

func TestMistBattleLoot(t *testing.T) {
	const u = models.Unit
	for _, tc := range []struct {
		name                   string
		stock                  [4]int64
		hide, survivors, carry int64
		want                   [4]int64
	}{
		{"first-battle", [4]int64{280 * u, 240 * u, 220 * u, 204 * u}, 200 * u, 3, 24 * u, [4]int64{40 * u, 20 * u, 10 * u, 2 * u}},
		{"protected", [4]int64{200 * u, 1, 0, 200 * u}, 200 * u, 1, 24 * u, [4]int64{}},
		{"no-survivors", [4]int64{100, 100, 100, 100}, 0, 0, 24 * u, [4]int64{}},
		{"equal-remainders", [4]int64{1, 1, 1, 1}, 0, 1, 2, [4]int64{1, 1, 0, 0}},
		{"largest-remainder-first", [4]int64{1, 3, 7, 0}, 0, 1, 5, [4]int64{1, 1, 3, 0}},
		{"take-all", [4]int64{2, 3, 5, 7}, 2, 4, 10, [4]int64{0, 1, 3, 5}},
		{"wide-exact-product", [4]int64{math.MaxInt64 - 1, 1}, 0, 1, math.MaxInt64 - 1, [4]int64{math.MaxInt64 - 2, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := allocateMistLoot(models.GoodsFrom(tc.stock), tc.hide, tc.survivors, tc.carry)
			if err != nil || got.Array() != tc.want {
				t.Fatalf("loot=%v want %v error=%v", got.Array(), tc.want, err)
			}
		})
	}
	if _, err := allocateMistLoot(models.Goods{}, 0, 2, math.MaxInt64); err == nil {
		t.Fatal("overflowing payload capacity accepted")
	}
	if _, err := allocateMistLoot(models.Goods{Wood: math.MaxInt64, Clay: 1}, 0, 1, 3); err == nil {
		t.Fatal("overflowing exposed total accepted")
	}
}

func TestMistBattleLootCapacity(t *testing.T) {
	const u = models.Unit
	at := time.Date(2026, 12, 23, 11, 40, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		stock    [4]int64
		received [4]int64
		overflow [4]int64
	}{
		{"partial", [4]int64{970 * u, 0, 0, 999 * u}, [4]int64{30 * u, 20 * u, 10 * u, u}, [4]int64{10 * u, 0, 0, u}},
		{"full", [4]int64{1000 * u, 1000 * u, 1000 * u, 1000 * u}, [4]int64{}, [4]int64{40 * u, 20 * u, 10 * u, 2 * u}},
		{"room", [4]int64{}, [4]int64{40 * u, 20 * u, 10 * u, 2 * u}, [4]int64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stock := models.MistEconomy{Balance: models.GoodsFrom(tc.stock), Warehouse: 1000 * u, Granary: 1000 * u,
				SettledAt: at.Add(-time.Second), Rate: models.Goods{Wood: 1}, Carry: [4]int64{2, 0, 0, 3}}
			loot := models.GoodsFrom([4]int64{40 * u, 20 * u, 10 * u, 2 * u})
			got, err := returnMistLoot(stock, at, loot)
			if err != nil || got.Received.Array() != tc.received || got.Overflow.Array() != tc.overflow || !got.Stock.SettledAt.Equal(at) {
				t.Fatal(got, err)
			}
			wantCarry := [4]int64{3, 0, 0, 3}
			if tc.name != "room" {
				wantCarry = [4]int64{}
			}
			if got.Stock.Carry != wantCarry || got.Stock.Balance.Wood != tc.stock[0]+tc.received[0] ||
				got.Stock.Balance.Crop != tc.stock[3]+tc.received[3] {
				t.Fatal(got.Stock)
			}
		})
	}
}
