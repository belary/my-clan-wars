//go:build hc03

package services

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestHO03Matrix(t *testing.T) {
	root := hcGate(t)
	for _, tc := range []struct {
		layout string
		n      int
		cold   bool
		mode   string
	}{
		{"low", 100, false, "api"}, {"low", 100, true, "api"}, {"spread", 100, false, "api"}, {"high", 100, false, "api"},
		{"legal", 100, false, "legal2"}, {"legal", 100, false, "retry2"}, {"legal", 1, false, "alone"}, {"legal", 0, false, "idle"},
	} {
		name := fmt.Sprintf("ho-%s-%d-%t-%s", tc.layout, tc.n, tc.cold, tc.mode)
		if tc.layout == "legal" {
			name = fmt.Sprintf("ho-legal-%d-%s", tc.n, tc.mode)
		}
		t.Run(name, func(t *testing.T) {
			a := newArena(t, tc.n, tc.layout, tc.cold)
			a.hoRedis(t)
			a.scan.mode = "local"
			for round := 0; round <= 5; round++ {
				for _, v := range []struct {
					name string
					ms   int
				}{{"off", 0}, {"short", 5}, {"long", 20}, {"back", 0}} {
					t.Run(fmt.Sprintf("%d/%s", round, v.name), func(t *testing.T) {
						a.yieldMS = v.ms
						parent := filepath.Join(root, v.name)
						hcMust(t, os.MkdirAll(parent, 0700))
						a.runNodes(t, tc.mode, filepath.Join(parent, fmt.Sprintf("%s-%d", name, round)))
					})
					if t.Failed() {
						return
					}
				}
			}
		})
		if t.Failed() {
			return
		}
	}
}
