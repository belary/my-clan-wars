//go:build hc03

package services

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestM14Mix(t *testing.T) {
	root := hcGate(t)
	a := newArena(t, 50, "high", true)
	explain := func(query string, args ...any) {
		var plan string
		hcMust(t, a.s.DB.QueryRow("EXPLAIN FORMAT=TREE "+query, args...).Scan(&plan))
		t.Log(plan)
	}
	var member int64
	hcMust(t, a.s.DB.QueryRow("SELECT world_player_id FROM city WHERE id=?", a.target.City).Scan(&member))
	for _, role := range []string{"attacker", "defender"} {
		explain(reportBranch(role, feedAnchor{}), a.world, member, a.target.City, 11)
	}
	a.restore(t)
	explain(incomingSQL+" ORDER BY m.arrival_at,m.id LIMIT ?", a.world, a.target.City, 11)
	explain(ownMarchSQL+" AND m.active_source_city_id=?", a.world, member, a.target.City, a.target.City)
	for _, cache := range []string{"db", "guard"} {
		for _, rate := range []int{20, 100} {
			for round := 0; round <= 3; round++ {
				for _, layout := range []string{"city", "private"} {
					mode := fmt.Sprintf("%s-%s-%d", cache, layout, rate)
					label := fmt.Sprintf("m14-%s-%d", mode, round)
					t.Run(label, func(t *testing.T) { a.runNodes(t, mode, filepath.Join(root, label)) })
					if t.Failed() {
						return
					}
				}
			}
		}
	}
}
