package services

import (
	"os"
	"testing"
)

func TestGoldTrialCatalog(t *testing.T) {
	if trialGrantCoins != 4 || trialFinishCoins != 2 || trialGrantBatch != "mist-welcome-v1" || trialQuoteVersion != "mist-finish-v1" {
		t.Fatal("unexpected trial terms")
	}
	catalog, err := mistCatalog(os.DirFS("../docs/design"))
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool)
	allowed := 0
	for _, item := range catalog {
		if seen[item.code] {
			t.Fatalf("duplicate type %q", item.code)
		}
		seen[item.code] = true
		got := trialFinishType(item.code)
		if got != (item.code != "residence") {
			t.Errorf("unexpected eligibility for %q", item.code)
		}
		if got {
			allowed++
		}
	}
	if len(seen) != 25 || allowed != 24 || !seen["residence"] || !seen["hero"] {
		t.Fatalf("review the construction catalog: %d types, %d eligible", len(seen), allowed)
	}
	for _, code := range []string{"", "unknown", "training", "lumber", "HERO"} {
		if trialFinishType(code) {
			t.Errorf("unlisted type %q allowed", code)
		}
	}
}
