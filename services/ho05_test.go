//go:build hc03

package services

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestHO05Broker(t *testing.T) { hoShutdown(t, 5) }

func TestHO05Long20(t *testing.T) { ho05Compare(t, hcGate(t), "stream", 1200, false, "two", 0, 3) }
func TestHO05Long50(t *testing.T) { ho05Compare(t, hcGate(t), "stream50", 3000, false, "two", 0, 3) }

func TestHO05Short(t *testing.T) {
	root := hcGate(t)
	for _, layout := range []string{"stream", "stream50"} {
		t.Run(layout, func(t *testing.T) {
			ho05Compare(t, root, layout, 100, false, "two", 0, 3)
		})
		if t.Failed() {
			return
		}
	}
}

func TestHO05Guard(t *testing.T) {
	ho05Compare(t, hcGate(t), "high", 50, true, "guard100", 0, 5)
}

func TestHO05Matrix(t *testing.T) {
	root := hcGate(t)
	for _, tc := range []struct {
		layout, mode string
		n            int
		controls     bool
	}{
		{"low", "two", 100, true}, {"high", "two", 100, true}, {"spread", "two", 129, true},
		{"high", "guard100", 50, true}, {"legal", "legal2", 100, false},
	} {
		t.Run(tc.layout+"-"+tc.mode, func(t *testing.T) {
			ho05Compare(t, root, tc.layout, tc.n, tc.controls, tc.mode, 0, 5)
		})
		if t.Failed() {
			return
		}
	}
}

func ho05Compare(t *testing.T, root, layout string, n int, controls bool, mode string, first, last int) {
	a := newArena(t, n, layout, controls)
	label := fmt.Sprintf("ho-%s-%d-%t-%s", layout, n, controls, mode)
	if mode != "two" {
		label = fmt.Sprintf("ho-%s-%d-%s", layout, n, mode)
	}
	for i := first; i <= last; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			prefix := a.hoRedis(t)
			var saved string
			for _, variant := range []string{"local", "coord", "back"} {
				t.Run(variant, func(t *testing.T) {
					a.scan.mode = "local"
					if variant == "coord" {
						a.scan.mode = "coord"
					}
					parent := filepath.Join(root, variant)
					hcMust(t, os.MkdirAll(parent, 0700))
					dir := filepath.Join(parent, fmt.Sprintf("%s-%d", label, i))
					a.runNodes(t, mode, dir)
					saved = a.ho04Check(t, dir, prefix, saved)
				})
				if t.Failed() {
					return
				}
			}
		})
		if t.Failed() {
			return
		}
	}
}
