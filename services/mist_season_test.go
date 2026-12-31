package services

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"
)

func seasonFixture(t *testing.T) (*fixture, []TrainingTarget) {
	t.Helper()
	f := mistFixture(t)
	ordinary := governanceTarget(f)
	guide, err := f.s.MistGuide(t.Context(), ordinary.World, ordinary.Player, ordinary.City)
	if err != nil || guide.Season != nil {
		t.Fatal(guide.Season, err)
	}
	startSettlementAt := f.clock.Load()
	config := MistSeasonConfig{72, [3]int{10, 12, 16}}
	world, err := f.s.CreateMistSeasonWorld(t.Context(), "season-test", 42, os.DirFS("../docs/design"), config)
	if err != nil {
		t.Fatal(err)
	}
	f.world = world
	homes := make([]TrainingTarget, 4)
	for i := range homes {
		homes[i] = addMarchCity(t, f, fmt.Sprint("season-player-", i))
		settlementResidence(t, f, homes[i])
	}
	if scalar(t, f.s.DB, "SELECT UNIX_TIMESTAMP(starts_at) FROM mist_season WHERE world_id=?", world) != startSettlementAt ||
		scalar(t, f.s.DB, "SELECT TIMESTAMPDIFF(HOUR,starts_at,ends_at) FROM mist_season WHERE world_id=?", world) != 72 {
		t.Fatal("wrong season clock")
	}
	same, err := f.s.CreateMistSeasonWorld(t.Context(), "season-test", 42, nil, config)
	if err != nil || same != world {
		t.Fatal(same, err)
	}
	config.DurationHours++
	if _, err := f.s.CreateMistSeasonWorld(t.Context(), "season-test", 42, nil, config); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	return f, homes
}

func TestMySQLSeasonStrategicCities(t *testing.T) {
	f, homes := seasonFixture(t)
	ctx, db := t.Context(), f.s.DB
	type founding struct {
		home    TrainingTarget
		site    MapCell
		seconds int64
		trip    SettlementExpedition
		wake    Wake
	}
	var trips []founding
	used := map[[2]int]bool{}
	for _, home := range homes {
		for _, site := range settlementCells(t, f, home) {
			key := [2]int{site.X, site.Y}
			if used[key] {
				continue
			}
			quote, err := f.s.PreviewSettlement(ctx, home, site.X, site.Y)
			if err != nil {
				t.Fatal(err)
			}
			used[key] = true
			trips = append(trips, founding{home: home, site: site, seconds: int64(quote.Return.Sub(quote.Arrival) / time.Second)})
			break
		}
	}
	if len(trips) != 4 {
		t.Fatalf("found only %d distinct sites", len(trips))
	}
	sort.SliceStable(trips, func(i, j int) bool { return trips[i].seconds > trips[j].seconds })
	due := f.clock.Load() + trips[0].seconds
	for i := range trips {
		p := &trips[i]
		f.clock.Store(due - p.seconds)
		p.trip = startSettlement(t, f, p.home, p.site)
		p.wake = settlementWake(t, f, p.home, p.trip.ID, settlementArrivalEvent)
	}
	f.clock.Store(due)
	if err := f.s.HandleWake(ctx, trips[3].wake); !errors.Is(err, ErrBacklog) {
		t.Fatal(err)
	}
	for _, p := range trips {
		if err := f.s.HandleWake(ctx, p.wake); err != nil {
			t.Fatal(err)
		}
	}
	last := trips[3]
	guide, err := f.s.MistGuide(ctx, last.home.World, last.home.Player, last.home.City)
	if err != nil || guide.Season == nil || guide.Objective != nil || len(guide.Season.Cities) != 3 {
		t.Fatal(guide.Season, err)
	}
	f.clock.Store(last.trip.Return.Unix())
	if err := f.s.HandleWake(ctx, settlementWake(t, f, last.home, last.trip.ID, settlementReturnEvent)); err != nil {
		t.Fatal(err)
	}
	view, err := f.s.Settlement(ctx, last.home)
	if err != nil || view.Expedition.Status != 3 || view.HasBranch {
		t.Fatal(view, err)
	}
	if _, err := f.s.StartSettlement(ctx, last.home, "full", last.site.X, last.site.Y); !errors.Is(err, ErrStrategicCitiesFull) {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	member := scalar(t, db, "SELECT world_player_id FROM city WHERE id=?", last.home.City)
	for i, city := range guide.Season.Cities {
		want := trips[i]
		if city.SiegeObjective == nil || city.X != want.site.X || city.Y != want.site.Y || city.Rate != [3]int{10, 12, 16}[i] {
			t.Fatal(city, want.site)
		}
		if err := siegeEligibility(ctx, tx, MarchTarget(last.home), member, city.ID, time.Unix(due, 0).Add(3*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
}
