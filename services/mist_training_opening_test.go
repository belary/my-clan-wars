package services

import (
	"os"
	"testing"
	"time"

	"my-clan-wars/models"
)

// The expected tuples are the agreed first-session ledger, in micro-units.
func TestMistTrainingOpening(t *testing.T) {
	const unit = models.Unit
	catalog, err := mistCatalog(os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	buildings := make(map[string]mistType, len(catalog))
	for _, building := range catalog {
		buildings[building.code] = building
	}
	steps := []struct {
		command SiteCommand
		at      int64
		rate    int64
		pop     int64
		stock   [4]int64
		carry   [4]int64
	}{
		{SiteCommand{mainSlot, "main", 2}, 2620, 13, 5, [4]int64{668733333, 708733333, 683733333, 735188888}, [4]int64{1200, 1200, 1200, 3200}},
		{SiteCommand{mainSlot, "main", 3}, 5840, 12, 6, [4]int64{564466666, 654466666, 594466666, 711816666}, [4]int64{2400, 2400, 2400, 2400}},
		{SiteCommand{rallySlot, "rally", 1}, 7700, 11, 7, [4]int64{460666666, 500666666, 510666666, 648016666}, [4]int64{2400, 2400, 2400, 2400}},
		{SiteCommand{19, "barracks", 1}, 9560, 7, 11, [4]int64{256866666, 366866666, 256866666, 533700000}, [4]int64{2400, 2400, 2400, 0}},
	}
	start := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	training, err := prepareMistTraining(os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	for _, troop := range training.Troops[:2] {
		t.Run(troop.Code, func(t *testing.T) {
			var sites []models.Site
			for i, code := range starterFields {
				sites = append(sites, models.Site{Building: models.Building{ID: int64(i + 1), Slot: i + 1, Code: code}, Value: 3})
			}
			for _, code := range []string{"warehouse", "granary", "main"} {
				slot := map[string]int{"warehouse": 24, "granary": 25, "main": mainSlot}[code]
				effect := buildings[code].levels[0].effect
				sites = append(sites, models.Site{Building: models.Building{ID: int64(slot), Slot: slot, Code: code, Level: 1}, Population: effect.Population, Value: effect.Value})
			}
			economy := models.MistEconomy{
				Balance:   models.GoodsFrom([4]int64{750 * unit, 750 * unit, 750 * unit, 750 * unit}),
				SettledAt: start,
			}
			applySites := func() {
				t.Helper()
				var err error
				economy, err = economy.WithSites(sites)
				if err != nil {
					t.Fatal(err)
				}
			}
			settle := func(at time.Time) {
				t.Helper()
				var err error
				economy, err = economy.At(at)
				if err != nil {
					t.Fatal(err)
				}
			}
			pay := func(cost models.Goods, quantity int64) {
				t.Helper()
				balance := economy.Balance.Array()
				for i, price := range cost.Array() {
					balance[i] -= price * quantity
					if balance[i] < 0 {
						t.Fatalf("insufficient resource %d", i)
					}
				}
				economy.Balance = models.GoodsFrom(balance)
			}
			check := func(seconds, freeCrop, population int64, stock, carry [4]int64) {
				t.Helper()
				if economy.Balance.Array() != stock || economy.Carry != carry ||
					economy.Population != population || economy.Rate.Crop != freeCrop*unit ||
					!economy.SettledAt.Equal(start.Add(time.Duration(seconds)*time.Second)) {
					t.Fatalf("at %d: got %+v, want balance %v carry %v rate %d population %d", seconds, economy, stock, carry, freeCrop, population)
				}
			}
			applySites()
			for _, step := range steps {
				command := step.command
				definition := buildings[command.Code]
				level := definition.levels[command.TargetLevel-1]
				_, seconds, err := checkMistUpgrade(economy, sites, command, mistUpgrade{req: definition.requires, level: level})
				if err != nil {
					t.Fatalf("%+v: %v", command, err)
				}
				pay(level.cost, 1)
				settle(economy.SettledAt.Add(time.Duration(seconds) * time.Second))
				next := models.Site{
					Building:   models.Building{ID: int64(command.Slot), Slot: command.Slot, Code: command.Code, Level: command.TargetLevel},
					Population: level.effect.Population, Value: level.effect.Value,
				}
				replaced := false
				for i := range sites {
					if sites[i].Slot == command.Slot {
						sites[i] = next
						replaced = true
						break
					}
				}
				if !replaced {
					sites = append(sites, next)
				}
				applySites()
				check(step.at, step.rate, step.pop, step.stock, step.carry)
			}

			limits := [4]int64{5, 9, 4, 21}
			for i, stock := range economy.Balance.Array() {
				got := stock / troop.Cost.Array()[i]
				if got != limits[i] {
					t.Fatalf("resource %d limits training to %d, want %d", i, got, limits[i])
				}
			}
			crop := mistTrainingCrop{Current: economy.Rate.Crop, AfterBuilding: economy.Rate.Crop}
			availability, err := mistTrainingAvailability(economy.Balance, crop, troop, false)
			if err != nil || availability.Max != 4 || len(availability.Reasons) != 1 || availability.Reasons[0] != "iron" {
				t.Fatalf("opening training availability %+v, %v", availability, err)
			}
			for _, row := range []struct{ level, seconds int64 }{{1, 300}, {2, 270}, {4, 219}, {20, 41}} {
				terms, err := prepareMistTrainingTerms(troop, training.Permille["barracks"][row.level-1], 3)
				if err != nil || terms.UnitSeconds != row.seconds || terms.Seconds != 3*row.seconds {
					t.Fatalf("barracks %d: got %+v, %v, want %d seconds per troop", row.level, terms, err, row.seconds)
				}
			}
			terms, err := prepareMistTrainingTerms(troop, training.Permille["barracks"][0], 3)
			if err != nil {
				t.Fatal(err)
			}
			pay(terms.Cost, 1)
			check(9560, 7, 11, [4]int64{106866666, 246866666, 76866666, 458700000}, [4]int64{2400, 2400, 2400, 0})
			settle(economy.SettledAt.Add(time.Duration(terms.Seconds) * time.Second))
			crop.Upkeep = terms.Upkeep
			economy.Rate.Crop, err = crop.net()
			if err != nil {
				t.Fatal(err)
			}
			check(10460, 4, 11, [4]int64{109866666, 249866666, 79866666, 460450000}, [4]int64{2400, 2400, 2400, 0})
			farm := buildings["crop"].levels[0]
			if _, _, err = checkMistUpgrade(economy, sites, SiteCommand{2, "crop", 1}, mistUpgrade{level: farm}); err != nil {
				t.Fatal(err)
			}
			for i, cost := range farm.cost.Array() {
				if economy.Balance.Array()[i] < cost {
					t.Fatalf("cannot afford continuation farm, resource %d", i)
				}
			}
			settle(start.Add(14060 * time.Second))
			check(14060, 4, 11, [4]int64{121866666, 261866666, 91866666, 464450000}, [4]int64{2400, 2400, 2400, 0})
		})
	}
}
