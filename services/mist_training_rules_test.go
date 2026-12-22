package services

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestMistTrainingAvailability(t *testing.T) {
	const u = models.Unit
	troop := mistTroopDefinition{Cost: models.GoodsFrom([4]int64{50 * u, 40 * u, 60 * u, 25 * u}), Upkeep: u}
	full := models.GoodsFrom([4]int64{1200 * u, 1200 * u, 1200 * u, 1200 * u})
	tests := []struct {
		name     string
		crop     mistTrainingCrop
		stock    models.Goods
		occupied bool
		max      int64
		reasons  []string
	}{
		{"no troops", mistTrainingCrop{7 * u, 7 * u, 0, 0}, full, false, 6, []string{"crop_capacity"}},
		{"existing garrison", mistTrainingCrop{7 * u, 7 * u, 3 * u, 0}, full, false, 3, []string{"crop_capacity"}},
		{"reservation", mistTrainingCrop{7 * u, 7 * u, 3 * u, 2 * u}, full, false, 1, []string{"crop_capacity"}},
		{"busy barracks", mistTrainingCrop{7 * u, 7 * u, 0, 3 * u}, full, true, 0, []string{"queue_busy"}},
		{"market under construction", mistTrainingCrop{7 * u, 3 * u, 0, 0}, full, false, 2, []string{"crop_capacity"}},
		{"farm under construction", mistTrainingCrop{3 * u, 7 * u, 0, 0}, full, false, 2, []string{"crop_capacity"}},
		{"farm complete", mistTrainingCrop{7 * u, 7 * u, 0, 0}, full, false, 6, []string{"crop_capacity"}},
		{"exact reserve boundary", mistTrainingCrop{2 * u, 2 * u, 0, 0}, full, false, 1, []string{"crop_capacity"}},
		{"one micro-unit short", mistTrainingCrop{2*u - 1, 2*u - 1, 0, 0}, full, false, 0, []string{"crop_capacity"}},
		{"stockpile cannot pay for future upkeep", mistTrainingCrop{0, 0, 0, 0}, full, false, 0, []string{"crop_capacity"}},
		{"simultaneous material and crop limits", mistTrainingCrop{3 * u, 3 * u, 0, 0}, models.GoodsFrom([4]int64{100 * u, 200 * u, 120 * u, 100 * u}), false, 2, []string{"crop_capacity", "wood", "iron"}},
		{"cap and material tie", mistTrainingCrop{30 * u, 30 * u, 0, 0}, full, false, 20, []string{"batch_limit", "iron"}},
		{"extreme existing and reserved upkeep", mistTrainingCrop{7 * u, 7 * u, math.MaxInt64, math.MaxInt64}, full, false, 0, []string{"crop_capacity"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := mistTrainingAvailability(tc.stock, tc.crop, troop, tc.occupied)
			if err != nil || got.Max != tc.max || !reflect.DeepEqual(got.Reasons, tc.reasons) {
				t.Fatalf("got %+v, %v, want %d %v", got, err, tc.max, tc.reasons)
			}
			if got.allows(0) || got.allows(tc.max+1) || (tc.max > 0 && !got.allows(tc.max)) {
				t.Fatalf("write admission disagrees with displayed limit: %+v", got)
			}
		})
	}
}

func TestMistTrainingCropAndConstruction(t *testing.T) {
	const u = models.Unit
	site := func(slot int, code string, population, value int64) models.Site {
		return models.Site{Building: models.Building{ID: int64(slot), Code: code, Slot: slot, Level: 1}, Population: population, Value: value}
	}
	sites := []models.Site{site(mainSlot, "main", 2, 0), site(2, "crop", 0, 7), site(25, "granary", 0, 1200), site(24, "warehouse", 0, 1200)}
	current, err := (models.MistEconomy{}).WithSites(sites)
	if err != nil || current.Rate.Crop != 5*u {
		t.Fatalf("initial crop %+v %v", current, err)
	}
	milled, err := current.WithSites(append(sites, site(21, "mill", 0, 10)))
	if err != nil || milled.BaseCrop != 7*u || milled.Rate.Crop != 5700000 {
		t.Fatalf("milled crop %+v %v", milled, err)
	}
	withMarket, err := milled.WithSites(append(sites, site(21, "mill", 0, 10), site(22, "market", 4, 0)))
	if err != nil || withMarket.Rate.Crop != 1700000 {
		t.Fatalf("projected market crop %+v %v", withMarket, err)
	}
	budget := mistTrainingCrop{Current: milled.Rate.Crop, AfterBuilding: withMarket.Rate.Crop, Reserved: u}
	if err := budget.checkConstruction(); !errors.Is(err, ErrCrop) {
		t.Fatalf("training first then market got %v", err)
	}
	if net, err := budget.net(); err != nil || net != milled.Rate.Crop {
		t.Fatalf("a reservation changed actual net crop: %d %v", net, err)
	}
	budget.Upkeep, budget.Reserved = u, 0
	if err := budget.checkConstruction(); !errors.Is(err, ErrCrop) {
		t.Fatalf("garrison first then market got %v", err)
	}
	if net, err := budget.net(); err != nil || net != 4700000 {
		t.Fatalf("upkeep was not subtracted from the milled crop: %d %v", net, err)
	} else {
		milled.Rate.Crop = net
	}
	milled.SettledAt = time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	milled.Balance.Crop, milled.Carry[3] = 1200*u-1, 1
	full, err := milled.At(milled.SettledAt.Add(time.Second))
	if err != nil || full.Balance.Crop != 1200*u || full.Carry[3] != 0 {
		t.Fatalf("granary at cap: %+v %v", full, err)
	}

	// The old farm and main-building exemptions still use the building-only check.
	low := []models.Site{site(mainSlot, "main", 2, 0), site(2, "crop", 0, 2)}
	poor, err := current.WithSites(low)
	if err != nil {
		t.Fatal(err)
	}
	crop := SiteCommand{2, "crop", 2}
	farm := mistUpgrade{level: mistLevel{effect: mistEffect{Seconds: [20]int64{10}, Value: 2}}}
	if _, _, err := checkMistUpgrade(poor, low, crop, farm); err != nil {
		t.Fatalf("farm exemption changed: %v", err)
	}
	if err := (mistTrainingCrop{}).checkConstruction(); err != nil {
		t.Fatalf("no troops must preserve the old exemption: %v", err)
	}
	if err := (mistTrainingCrop{Current: 2 * u, AfterBuilding: 2 * u, Reserved: u}).checkConstruction(); err != nil {
		t.Fatalf("exact building reserve denied: %v", err)
	}
	if err := (mistTrainingCrop{Current: 2 * u, AfterBuilding: 2*u - 1, Reserved: u}).checkConstruction(); !errors.Is(err, ErrCrop) {
		t.Fatalf("building reserve one micro-unit short: %v", err)
	}
}

func TestMistTrainingTermsBounds(t *testing.T) {
	troop := mistTroopDefinition{Cost: models.Goods{Wood: 1, Clay: 1, Iron: 1, Crop: 1}, Upkeep: 1, BaseSeconds: 1}
	if terms, err := prepareMistTrainingTerms(troop, 1, 20); err != nil || terms.UnitSeconds != 1 || terms.Seconds != 20 {
		t.Fatalf("minimum unit time %+v, %v", terms, err)
	}
	for _, tc := range []struct {
		name string
		edit func(*mistTroopDefinition)
	}{
		{"cost overflow", func(troop *mistTroopDefinition) { troop.Cost.Iron = math.MaxInt64 }},
		{"upkeep overflow", func(troop *mistTroopDefinition) { troop.Upkeep = math.MaxInt64 }},
		{"seconds exceed schema bound", func(troop *mistTroopDefinition) { troop.BaseSeconds = math.MaxInt64 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := troop
			tc.edit(&bad)
			if _, err := prepareMistTrainingTerms(bad, 1000, 2); !errors.Is(err, ErrInvalid) {
				t.Fatalf("got %v, want ErrInvalid", err)
			}
		})
	}
	for _, qty := range []int64{math.MinInt64, -1, 0, 21, math.MaxInt64} {
		if _, err := prepareMistTrainingTerms(troop, 1000, qty); !errors.Is(err, ErrInvalid) {
			t.Errorf("quantity %d: %v", qty, err)
		}
	}
}
