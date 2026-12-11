package models

import (
	"math"
	"testing"
	"time"
)

func TestAccrue(t *testing.T) {
	tests := []struct {
		name             string
		b, r, c, s, want int64
		fail             bool
	}{
		{"zero time", 12, 5, 100, 0, 12, false},
		{"hour", 0, 3, 20000, 3600, 10800, false},
		{"saturation", 9, 5, 10, 100, 10, false},
		{"huge product saturates", 1, math.MaxInt64, math.MaxInt64, math.MaxInt64, math.MaxInt64, false},
		{"exact signed boundary", math.MaxInt64 - 1, 1, math.MaxInt64, 1, math.MaxInt64, false},
		{"fractional micro unit", 0, 1, Unit, 1, 1, false},
		{"negative time", 1, 1, 10, -1, 0, true},
		{"invalid balance", 11, 1, 10, 1, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Accrue(tt.b, tt.r, tt.c, tt.s)
			if (err != nil) != tt.fail || got != tt.want {
				t.Fatalf("got %d,%v want %d, failure=%v", got, err, tt.want, tt.fail)
			}
		})
	}
}
func TestResourceTimeAndSegments(t *testing.T) {
	at := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	r := Resources{Rate: Values{Wood: 10}, Warehouse: 100000, Granary: 100000, CrystalCap: 100000, SettledAt: at}
	first, err := r.At(at.Add(10 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	first.Rate.Wood = 20
	last, err := first.At(at.Add(15 * time.Second))
	if err != nil || last.Balance.Wood != 200 {
		t.Fatalf("segmented result %v %v", last, err)
	}
	if _, err = last.At(at); err == nil {
		t.Fatal("time reversal accepted")
	}
}
