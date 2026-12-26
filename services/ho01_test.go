//go:build hc03

package services

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
)

// The isolated instance has no other clients. Questions includes startup,
// control and monitor traffic. Keep it separate from business statements.
type hoMonitor struct {
	db    *sql.DB
	r     *HCRecord
	start int64
}

func hoQuestions(t *testing.T, db *sql.DB) int64 {
	return scalar(t, db, "SELECT VARIABLE_VALUE FROM performance_schema.global_status WHERE VARIABLE_NAME='Questions'")
}
func hoStart(t *testing.T, db *sql.DB, r *HCRecord) *hoMonitor {
	return &hoMonitor{db, r, hoQuestions(t, db)}
}
func (m *hoMonitor) sample(t *testing.T) {
	rows, err := m.db.QueryContext(t.Context(), "SELECT w.REQUESTING_THREAD_ID,w.BLOCKING_THREAD_ID,l.OBJECT_NAME,COALESCE(l.LOCK_DATA,'?') FROM performance_schema.data_lock_waits w JOIN performance_schema.data_locks l ON l.ENGINE=w.ENGINE AND l.ENGINE_LOCK_ID=w.REQUESTING_ENGINE_LOCK_ID WHERE l.OBJECT_SCHEMA=DATABASE()")
	hcMust(t, err)
	defer rows.Close()
	m.r.Count("lock_resample")
	for rows.Next() {
		var req, block int64
		var table, key string
		hcMust(t, rows.Scan(&req, &block, &table, &key))
		m.r.Count(fmt.Sprintf("edge/%d/%d/%s/%s", req, block, table, key))
	}
	hcMust(t, rows.Err())
}
func (m *hoMonitor) finish(t *testing.T) {
	m.r.Point("questions", hoQuestions(t, m.db)-m.start)
}

func TestHO01Matrix(t *testing.T) {
	root := hcGate(t)
	run := func(layout string, n int, controls bool, modes ...string) {
		name := fmt.Sprintf("ho-%s-%d-%t", layout, n, controls)
		t.Run(name, func(t *testing.T) {
			a := newArena(t, n, layout, controls)
			for i := 0; i < 4; i++ {
				for j := range modes {
					mode := modes[(j+i)%len(modes)]
					label := fmt.Sprintf("%s-%s-%d", name, mode, i)
					t.Run(label, func(t *testing.T) { a.runNodes(t, mode, filepath.Join(root, label)) })
					if t.Failed() {
						return
					}
				}
			}
		})
	}
	for _, layout := range []string{"low", "high", "spread"} {
		modes := []string{"scan", "two", "oneapi", "api", "early", "late"}
		if layout == "low" {
			modes = append(modes, "bare")
		}
		run(layout, 100, false, modes...)
	}
	for _, layout := range []string{"low", "spread"} {
		for _, n := range []int{63, 64, 65, 100, 129} {
			if n == 129 && layout == "low" {
				continue
			}
			run(layout, n, true, "two")
		}
	}
	run("low", 1, false, "api", "bare")
}
