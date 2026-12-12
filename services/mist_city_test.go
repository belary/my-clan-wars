package services

import (
	"errors"
	"testing"

	"my-clan-wars/models"
)

func TestMistFreeCropAndLastPlot(t *testing.T) {
	site := func(slot int, code string, level int, pop, value int64) models.Site {
		return models.Site{Building: models.Building{ID: int64(slot), Slot: slot, Code: code, Level: level}, Population: pop, Value: value}
	}
	sites := []models.Site{site(mainSlot, "main", 1, 2, 0), site(2, "crop", 0, 0, 3)}
	check := func(c SiteCommand, pop, value int64, want error) {
		t.Helper()
		r, err := (models.MistEconomy{}).WithSites(sites)
		if err != nil {
			t.Fatal(err)
		}
		u := mistUpgrade{level: mistLevel{effect: mistEffect{Population: pop, Value: value, Seconds: [20]int64{150}}}}
		_, _, err = checkMistUpgrade(r, sites, c, u)
		if !errors.Is(err, want) {
			t.Fatalf("%v: got %v, want %v", c, err, want)
		}
	}
	check(SiteCommand{19, "hide", 1}, 1, 0, ErrCrop)
	check(SiteCommand{19, "hide", 1}, 0, 0, nil)
	check(SiteCommand{2, "crop", 1}, 0, 7, nil)
	sites[1] = site(2, "crop", 10, 0, 280)
	sites = append(sites, site(24, "warehouse", 19, 1, 66000))
	check(SiteCommand{19, "warehouse", 1}, 1, 1200, ErrPrerequisite)
	sites[2] = site(24, "warehouse", 20, 1, 80000)
	for i := 19; i < 39; i++ {
		if i != 24 && i != mainSlot && i != rallySlot {
			sites = append(sites, site(i, "hide", 10, 1, 0))
		}
	}
	check(SiteCommand{39, "hide", 1}, 1, 0, ErrSite)
	check(SiteCommand{39, "warehouse", 1}, 1, 1200, nil)
	check(SiteCommand{40, "wall", 1}, 1, 0, nil)
}
