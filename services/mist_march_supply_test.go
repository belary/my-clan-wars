package services

import (
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestMistMarchFoodBudget(t *testing.T) {
	const u = models.Unit
	for _, tc := range []struct {
		name    string
		forces  mistMarchForces
		future  int64
		reserve int64
		net     int64
		blocked bool
	}{
		{"before-departure", mistMarchForces{Garrison: 6}, 7 * u, 0, u, false},
		{"away", mistMarchForces{Garrison: 2, Outbound: 4}, 7 * u, 0, u, false},
		{"all-away", mistMarchForces{Outbound: 6}, 7 * u, 0, u, false},
		{"all-away-cannot-spend-one-micro", mistMarchForces{Outbound: 6}, 7*u - 1, 0, u, true},
		{"one-killed", mistMarchForces{Garrison: 2, Returning: 3}, 7 * u, 0, 2 * u, false},
		{"one-in-training", mistMarchForces{Garrison: 2, Returning: 3}, 7 * u, u, 2 * u, false},
		{"future-building-and-training", mistMarchForces{Garrison: 2, Returning: 3}, 7*u - 1, u, 2 * u, true},
		{"back-home", mistMarchForces{Garrison: 5}, 7 * u, 0, 2 * u, false},
		{"empty-city-building-exemption", mistMarchForces{}, 0, 0, 7 * u, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := tc.forces.crop(7*u, tc.future, u, tc.reserve)
			if err != nil {
				t.Fatal(err)
			}
			net, err := c.net()
			if err != nil || net != tc.net || (c.checkConstruction() == ErrCrop) != tc.blocked {
				t.Fatalf("net=%d budget=%+v error=%v", net, c, err)
			}
			if tc.name == "all-away" {
				def := mistMarchStarterTroops(t)[0]
				materials := models.GoodsFrom([4]int64{500 * u, 400 * u, 600 * u, 250 * u})
				canTrain, err := mistTrainingAvailability(materials, c, def, false)
				if err != nil || canTrain.Max != 0 || len(canTrain.Reasons) != 1 || canTrain.Reasons[0] != "crop_capacity" {
					t.Fatal(canTrain, err)
				}
			}
		})
	}
	if _, err := (mistMarchForces{Garrison: math.MaxInt64, Outbound: 1}).crop(7*u, 7*u, u, 0); err == nil {
		t.Fatal("live troop sum overflow accepted")
	}
	if _, err := (mistMarchForces{Outbound: math.MaxInt64}).crop(7*u, 7*u, u, 0); err == nil {
		t.Fatal("upkeep product overflow accepted")
	}
}

func TestMistMarchFirstBattle(t *testing.T) {
	const u = models.Unit
	troops := mistMarchStarterTroops(t)
	effects, err := prepareMistBattleEffects(os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	source := mistMarchSource{mistMarchCity{1, 2, 3, 4, 10, 10, true}, troops[0].Faction, 1, 6, false}
	target := mistMarchCity{2, 2, 3, 5, 13, 14, true}
	terms, err := prepareMistMarch(2, 4, source, target, troops[0], 4, start, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	at := func(t *testing.T, stock models.MistEconomy, t0 time.Time) models.MistEconomy {
		t.Helper()
		next, err := stock.At(t0)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	setRate := func(t *testing.T, stock *models.MistEconomy, forces mistMarchForces, perTroop, want int64) {
		t.Helper()
		crop, err := forces.crop(7*u, 7*u, perTroop, 0)
		if err != nil {
			t.Fatal(err)
		}
		net, err := crop.net()
		if err != nil || net != want {
			t.Fatal(net, err)
		}
		stock.Rate.Crop = net
	}
	check := func(t *testing.T, results ...error) {
		t.Helper()
		for _, err := range results {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	initialA := models.Goods{Wood: 970 * u}
	initialD := models.GoodsFrom([4]int64{280 * u, 240 * u, 220 * u, 199 * u})
	var online [2]models.MistEconomy
	for _, offline := range []bool{false, true} {
		name := "online"
		if offline {
			name = "late-worker"
		}
		t.Run(name, func(t *testing.T) {
			attacker := models.MistEconomy{Balance: initialA, Warehouse: 1000 * u, Granary: 1000 * u, SettledAt: start}
			defender := models.MistEconomy{Balance: initialD, Warehouse: 1000 * u, Granary: 1000 * u, SettledAt: start}
			auditA := mistMarchTroopAudit{Trained: 6, Forces: mistMarchForces{Garrison: terms.Remaining, Outbound: 4}}
			auditD := mistMarchTroopAudit{Trained: 1, Forces: mistMarchForces{Garrison: 1}}
			march := mistMarchAudit{Sent: 4, InTransit: 4}
			check(t, auditA.check(), auditD.check(), march.check(), checkMistMarchTraining(8, 6, 2))
			setRate(t, &attacker, auditA.Forces, troops[0].Upkeep, u)
			setRate(t, &defender, auditD.Forces, troops[1].Upkeep, 6*u)
			if !offline {
				attacker = at(t, attacker, start.Add(23*time.Minute+time.Second))
				defender = at(t, defender, start.Add(23*time.Minute+time.Second))
			}
			attacker, defender = at(t, attacker, terms.Arrival), at(t, defender, terms.Arrival)
			if attacker.Balance.Crop != 833333 || attacker.Carry[3] != 1200 || defender.Balance.Crop != 204*u {
				t.Fatal(attacker, defender)
			}
			result, err := resolveMistBattle(march.InTransit, int64(troops[0].Attack), auditD.Forces.Garrison, int64(troops[1].Defense), effects.Walls[0])
			if err != nil || result.Winner != 1 || result.AttackerLoss != 1 || result.DefenderLoss != 1 {
				t.Fatal(result, err)
			}
			march.Lost = result.AttackerLoss
			march.InTransit -= march.Lost
			auditA.Forces.Outbound, auditA.Forces.Returning, auditA.AttackLoss = 0, march.InTransit, march.Lost
			auditD.Forces.Garrison -= result.DefenderLoss
			auditD.DefenseLoss = result.DefenderLoss
			setRate(t, &attacker, auditA.Forces, troops[0].Upkeep, 2*u)
			setRate(t, &defender, auditD.Forces, troops[1].Upkeep, 7*u)
			loot, err := allocateMistLoot(defender.Balance, effects.Hides[1], march.InTransit, troops[0].Carry)
			if err != nil || loot.Array() != [4]int64{40 * u, 20 * u, 10 * u, 2 * u} {
				t.Fatal(loot, err)
			}
			defender.Balance = models.GoodsFrom([4]int64{defender.Balance.Wood - loot.Wood, defender.Balance.Clay - loot.Clay,
				defender.Balance.Iron - loot.Iron, defender.Balance.Crop - loot.Crop})
			check(t, auditA.check(), auditD.check(), march.check(), (mistMarchLootAudit{Taken: loot, Traveling: loot}).check(),
				(mistMarchStockAudit{Initial: initialD, Produced: models.Goods{Crop: 5 * u}, Final: defender.Balance, Taken: loot}).check())
			credited, err := returnMistLoot(attacker, terms.ExpectedReturn, loot)
			if err != nil || credited.Received.Array() != [4]int64{30 * u, 20 * u, 10 * u, 2 * u} ||
				credited.Overflow != (models.Goods{Wood: 10 * u}) || credited.Stock.Balance.Crop != 4_500_000 {
				t.Fatal(credited, err)
			}
			auditA.Forces.Garrison += march.InTransit
			march.Returned, march.InTransit, auditA.Forces.Returning = march.InTransit, 0, 0
			attacker = credited.Stock
			setRate(t, &attacker, auditA.Forces, troops[0].Upkeep, 2*u)
			check(t, auditA.check(), march.check(), (mistMarchLootAudit{Taken: loot, Received: credited.Received, Overflow: credited.Overflow}).check(),
				(mistMarchStockAudit{Initial: initialA, Produced: models.Goods{Crop: 2_500_000}, Final: attacker.Balance, Received: credited.Received}).check())
			cities := [2]models.MistEconomy{at(t, attacker, start.Add(2*time.Hour)), at(t, defender, start.Add(2*time.Hour))}
			if auditA.Forces.Garrison != 5 || cities[0].Balance.Crop != 5_166_666 || cities[1].Balance.Crop != 210_166_666 ||
				cities[0].Carry[3] != 2400 || cities[1].Carry[3] != 2400 {
				t.Fatal(auditA, cities)
			}
			if !offline {
				online = cities
			} else if online != cities {
				t.Fatal("online and delayed projection disagree", online, cities)
			}
		})
	}
}

func TestMistMarchAuditMismatch(t *testing.T) {
	const u = models.Unit
	for _, tc := range []struct {
		name  string
		err   error
		label string
	}{
		{"extra-soldier", (mistMarchTroopAudit{Trained: 6, Forces: mistMarchForces{Garrison: 6}, AttackLoss: 1}).check(), "city troops"},
		{"duplicate-return", (mistMarchAudit{Sent: 4, Lost: 1, Returned: 3, InTransit: 3}).check(), "march troops"},
		{"training-pending", checkMistMarchTraining(8, 6, 1), "training troops"},
		{"one-micro-missing", (mistMarchLootAudit{Taken: models.Goods{Clay: u}, Received: models.Goods{Clay: u - 1}}).check(), "clay loot"},
		{"upkeep-charged-twice", (mistMarchStockAudit{Initial: models.Goods{Crop: 4 * u}, Produced: models.Goods{Crop: 2 * u}, Final: models.Goods{Crop: 5 * u}}).check(), "crop stock"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == nil || !strings.Contains(tc.err.Error(), tc.label) {
				t.Fatalf("missing %q audit failure: %v", tc.label, tc.err)
			}
		})
	}
}
