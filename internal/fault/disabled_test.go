//go:build !d6fault

package fault

import (
	"context"
	"testing"
)

func TestOrdinaryBuildRejectsControls(t *testing.T) {
	t.Setenv("SLG_D6_FAULT_ENABLE", "1")
	if Attach(context.Background(), nil, nil) == nil {
		t.Fatal("ordinary build accepted controls")
	}
	if SkipScan() {
		t.Fatal("ordinary scanner disabled")
	}
}
