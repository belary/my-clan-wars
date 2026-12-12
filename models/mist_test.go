package models

import (
	"testing"
	"time"
)

func TestMistCarryAndSaturation(t *testing.T) {
	now := time.Unix(10, 0).UTC()
	r := MistEconomy{Warehouse: 1200 * Unit, Granary: 1200 * Unit, SettledAt: now, Rate: Goods{Wood: 12 * Unit, Clay: 7 * Unit, Iron: 11 * Unit, Crop: Unit / 20}}
	split := r
	var err error
	for i := 1; i <= 3600; i++ {
		split, err = split.At(now.Add(time.Duration(i) * time.Second))
		if err != nil {
			t.Fatal(err)
		}
	}
	once, err := r.At(now.Add(time.Hour))
	if err != nil || split != once || once.Balance != r.Rate {
		t.Fatal(once, split, err)
	}
	r.Balance.Wood = 1195 * Unit
	r, err = r.At(now.Add(time.Hour / 2))
	if err != nil || r.Balance.Wood != 1200*Unit || r.Carry[0] != 0 {
		t.Fatal(r, err)
	}
	r.Warehouse = 1700 * Unit
	r, err = r.At(now.Add(time.Hour))
	if err != nil || r.Balance.Wood != 1206*Unit {
		t.Fatal(r, err)
	}
	r.Rate.Wood = 3200000 * Unit
	r, err = r.At(time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || r.Balance.Wood != r.Warehouse || r.Balance.Crop != r.Granary {
		t.Fatal(r, err)
	}
	if _, err = r.At(now); err == nil {
		t.Fatal("accepted backward settlement")
	}
}

func TestMistProcessingAndStorage(t *testing.T) {
	site := func(code string, value, pop int64) Site {
		return Site{Building: Building{Code: code}, Value: value, Population: pop}
	}
	sites := []Site{site("warehouse", 80000, 0), site("warehouse", 5000, 0), site("crop", 61, 0), site("mill", 5, 3)}
	r, err := (MistEconomy{}).WithSites(sites)
	if err != nil || r.Warehouse != 85000*Unit || r.Rate.Crop != 61*Unit+50000 {
		t.Fatal(r, err)
	}
	sites[2], sites[3] = site("crop", 1680, 0), site("mill", 25, 3)
	r, err = r.WithSites(append(sites, site("bakery", 25, 4)))
	if err != nil || r.BaseCrop != 1680*Unit || r.Rate.Crop != 2513*Unit || r.Population != 7 {
		t.Fatal(r, err)
	}
}
