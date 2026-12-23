package services

import (
	"errors"
	"math"
	"os"
	"testing"
	"time"
)

func mistMarchStarterTroops(t *testing.T) []mistTroopDefinition {
	t.Helper()
	catalog, err := prepareMistTraining(os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	return catalog.Troops
}

func TestMistMarchJourney(t *testing.T) {
	troops := mistMarchStarterTroops(t)
	for _, tc := range []struct {
		name   string
		x, y   int
		speed  int64
		expect int64
	}{
		{"obsidian-five", 3, 4, int64(troops[0].Speed) * 1000, 3000},
		{"forest-five", 3, 4, int64(troops[1].Speed) * 1000, 2572},
		{"adjacent", 1, 0, 6000, 600},
		{"diagonal", 1, 1, 6000, 849},
		{"no-wrap", 127, 0, 6000, 76200},
		{"opposite-corner", 127, 127, 6000, 107764},
		{"fractional-speed", 1, 0, 6001, 600},
		{"minimum-speed", 1, 0, 1, 3600000},
		{"minimum-time", 1, 0, 9_999_999_999, 1},
		{"outside-map", 128, 0, 6000, 0},
		{"negative-coordinate", 0, -1, 6000, 0},
		{"same-tile", 0, 0, 6000, 0},
		{"zero-speed", 1, 0, 0, 0},
		{"speed-overflow", 1, 0, math.MaxInt64, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seconds, err := mistMarchSeconds(0, 0, tc.x, tc.y, tc.speed)
			if seconds != tc.expect || (err != nil) != (tc.expect == 0) {
				t.Fatalf("seconds=%d want %d, error=%v", seconds, tc.expect, err)
			}
		})
	}
}

func TestMistMarchEligibility(t *testing.T) {
	troop := mistMarchStarterTroops(t)[0]
	source := mistMarchSource{mistMarchCity{1, 2, 3, 4, 10, 10, true}, troop.Faction, 1, 6, false}
	target := mistMarchCity{2, 2, 3, 5, 13, 14, true}
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	want := mistMarchTerms{Seconds: 3000, Remaining: 2, MaxCarry: 96_000_000,
		Arrival: at.Add(50 * time.Minute), ExpectedReturn: at.Add(100 * time.Minute)}
	preview, err := prepareMistMarch(2, 4, source, target, troop, 4, at, time.Time{})
	if err != nil || preview != want {
		t.Fatalf("preview=%+v error=%v", preview, err)
	}
	shift := 7 * time.Second
	order, err := prepareMistMarch(2, 4, source, target, troop, 4, at.Add(shift), want.ExpectedReturn.Add(shift+time.Second))
	want.Arrival, want.ExpectedReturn = want.Arrival.Add(shift), want.ExpectedReturn.Add(shift)
	if err != nil || order != want {
		t.Fatalf("accepted=%+v error=%v", order, err)
	}
	for _, tc := range []struct {
		name string
		edit func(*mistMarchSource, *mistMarchCity, *mistTroopDefinition)
		want error
	}{
		{"wrong-owner", func(s *mistMarchSource, _ *mistMarchCity, _ *mistTroopDefinition) { s.City.Player++ }, ErrForbidden},
		{"no-rally", func(s *mistMarchSource, _ *mistMarchCity, _ *mistTroopDefinition) { s.RallyLevel = 0 }, ErrInvalid},
		{"busy", func(s *mistMarchSource, _ *mistMarchCity, _ *mistTroopDefinition) { s.Occupied = true }, ErrInvalid},
		{"not-enough", func(s *mistMarchSource, _ *mistMarchCity, _ *mistTroopDefinition) { s.Available = 3 }, ErrInvalid},
		{"own-other-city", func(s *mistMarchSource, d *mistMarchCity, _ *mistTroopDefinition) { d.Player = s.City.Player }, ErrInvalid},
		{"self", func(s *mistMarchSource, d *mistMarchCity, _ *mistTroopDefinition) { *d = s.City }, ErrInvalid},
		{"empty", func(_ *mistMarchSource, d *mistMarchCity, _ *mistTroopDefinition) { d.ID = 0 }, ErrInvalid},
		{"inactive", func(_ *mistMarchSource, d *mistMarchCity, _ *mistTroopDefinition) { d.Active = false }, ErrInvalid},
		{"cross-world", func(_ *mistMarchSource, d *mistMarchCity, _ *mistTroopDefinition) { d.World++ }, ErrInvalid},
		{"other-rules", func(_ *mistMarchSource, d *mistMarchCity, _ *mistTroopDefinition) { d.Rule++ }, ErrInvalid},
		{"wrong-faction", func(_ *mistMarchSource, _ *mistMarchCity, u *mistTroopDefinition) { u.Faction = "other" }, ErrInvalid},
		{"carry-overflow", func(_ *mistMarchSource, _ *mistMarchCity, u *mistTroopDefinition) { u.Carry = math.MaxInt64 }, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, d, u := source, target, troop
			tc.edit(&s, &d, &u)
			if _, err := prepareMistMarch(2, 4, s, d, u, 4, at, time.Time{}); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
	if _, err := prepareMistMarch(2, 4, source, target, troop, 4, at, preview.ExpectedReturn); err != ErrUnavailable {
		t.Fatalf("expected return at world end to be refused, got %v", err)
	}
	if _, err := prepareMistMarch(2, 4, source, target, troop, 4, time.Date(9999, 12, 31, 23, 0, 0, 0, time.UTC), time.Time{}); err != ErrTime {
		t.Fatalf("expected timestamp overflow to be refused, got %v", err)
	}
	for _, quantity := range []int64{0, -1, math.MaxInt64} {
		if _, err := prepareMistMarch(2, 4, source, target, troop, quantity, at, time.Time{}); err != ErrInvalid {
			t.Fatalf("quantity %d: %v", quantity, err)
		}
	}
}
