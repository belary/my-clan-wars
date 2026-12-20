package main

import (
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"my-clan-wars/models"
)

func TestClosureExactArithmetic(t *testing.T) {
	start := time.Unix(0, 0).UTC()
	initial := models.MistEconomy{Balance: models.Goods{Wood: 5}, Rate: models.Goods{Wood: 1800}, Warehouse: 10, Granary: 10, SettledAt: start}
	for _, tc := range []struct {
		name        string
		seconds     int64
		want, carry int64
	}{{"fractional", 1, 5, 1800}, {"whole", 2, 6, 0}, {"exact-cap", 10, 10, 0}, {"large-product", 1_000_000_000_000, 10, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			input := initial
			if tc.name == "large-product" {
				input.Rate.Wood = 1_000_000_000_000
			}
			got, e := closureSettle(input, time.Unix(tc.seconds, 0).UTC())
			if e != nil || got.Balance.Wood != tc.want || got.Carry[0] != tc.carry {
				t.Fatalf("exact settlement got %v/%d/%d", e, got.Balance.Wood, got.Carry[0])
			}
		})
	}
	if _, e := closureSettle(initial, start.Add(-time.Second)); e == nil {
		t.Fatal("regressing timestamp accepted")
	}
	initial.Carry[0] = 3600
	if _, e := closureSettle(initial, start); e == nil {
		t.Fatal("invalid fractional carry accepted")
	}
}

func TestClosureLedgerDetectsCorruption(t *testing.T) {
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	initial := models.MistEconomy{Balance: models.Goods{Wood: 750, Clay: 750, Iron: 750, Crop: 750}, Rate: models.Goods{Wood: 3600, Clay: 3600, Iron: 3600, Crop: 3600}, Warehouse: 1000, Granary: 1000, SettledAt: start}
	order := models.Order{ID: 7, StartAt: start.Add(10 * time.Second), FinishAt: start.Add(20 * time.Second)}
	want, _, e := closureLedgerExpected(1, 11, 12, initial, order, models.Goods{Wood: 2, Clay: 2, Iron: 2, Crop: 2})
	if e != nil || verifyClosureLedger(want, want) != nil {
		t.Fatal("valid ledger rejected")
	}
	for _, name := range []string{"missing", "duplicate", "amount", "wrong-time", "wrong-source", "opening", "balanced-redistribution"} {
		t.Run(name, func(t *testing.T) {
			bad := append([]closureLedger(nil), want...)
			switch name {
			case "missing":
				bad = bad[1:]
			case "duplicate":
				bad[5] = bad[4]
			case "amount":
				bad[4].Delta++
			case "wrong-time":
				bad[4].At = bad[4].At.Add(time.Second)
			case "wrong-source":
				bad[4].Source++
			case "opening":
				bad[0].Before++
			case "balanced-redistribution":
				// Same final stock; only the split of pre/post completion income is wrong.
				bad[4].Delta++
				bad[4].After++
				bad[5].Before++
				bad[5].After++
				bad[6].Before++
				bad[6].Delta--
			}
			if verifyClosureLedger(bad, want) == nil {
				t.Fatal("corruption escaped the independent ledger audit")
			}
		})
	}
}

func TestClosurePayloadContract(t *testing.T) {
	raw := `{"Type":"build","World":2,"City":3,"Site":{"Slot":2,"Code":"crop","TargetLevel":1}}`
	if closurePayloadHash(2, 3) != fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) {
		t.Fatal("persisted command payload contract changed")
	}
}
