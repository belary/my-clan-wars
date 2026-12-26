//go:build hc03

package services

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Keep the failed attempt's rows in place. Only the next independent trial
// restores the original fixture. Recovery uses two API and two scan processes.
func TestHC05InnoDB(t *testing.T) {
	root := hcGate(t)
	a := newArena(t, 20, "low", false)
	for _, fault := range []string{"timeout", "deadlock", "disconnect"} {
		t.Run(fault, func(t *testing.T) {
			dir := filepath.Join(root, fault)
			a.runWithFault(t, "api", dir, func() { a.breakPair(t, fault) })
			if scalar(t, a.s.DB, "SELECT COUNT(*) FROM world_event WHERE status<>1") != 0 {
				t.Fatal("unfinished queue")
			}
		})
	}
}

func (a *arena) breakPair(t *testing.T, fault string) {
	ctx, db := t.Context(), a.s.DB
	var w Wake
	var peer int64
	hcMust(t, db.QueryRow("SELECT world_id,city_id,id,peer_city_id FROM world_event WHERE event_type=3 AND status=0 ORDER BY due_at,priority,id LIMIT 1").Scan(&w.World, &w.City, &w.Event, &peer))
	if w.City >= peer {
		t.Fatal("expected low defender")
	}
	cfg, err := mysql.ParseDSN(a.dsn)
	hcMust(t, err)
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	if fault == "timeout" {
		cfg.Params["innodb_lock_wait_timeout"] = "2"
	}
	pool, err := sql.Open("mysql", cfg.FormatDSN())
	hcMust(t, err)
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	victim := scalar(t, pool, "SELECT CONNECTION_ID()")
	g := GameService{DB: pool, Now: time.Now, MaxCatchup: 64}
	o := recordArrivals(&g)
	tx, err := db.BeginTx(ctx, nil)
	hcMust(t, err)
	defer tx.Rollback()
	// Give the blocker enough weight that the smaller battle is the deadlock victim.
	if fault == "deadlock" {
		_, err = tx.Exec("UPDATE hc_world_event SET retry_count=retry_count+1")
		hcMust(t, err)
	}
	var blocker int64
	hcMust(t, tx.QueryRow("SELECT PS_CURRENT_THREAD_ID() FROM city WHERE id=? FOR UPDATE", peer).Scan(&blocker))
	done := make(chan error, 1)
	started := time.Now()
	go func() { done <- g.HandleWake(ctx, w) }()
	for scalar(t, db, `SELECT COUNT(*) FROM performance_schema.data_lock_waits w
 JOIN performance_schema.data_locks l ON l.ENGINE=w.ENGINE AND l.ENGINE_LOCK_ID=w.REQUESTING_ENGINE_LOCK_ID
 JOIN performance_schema.threads th ON th.THREAD_ID=w.REQUESTING_THREAD_ID
 WHERE w.BLOCKING_THREAD_ID=? AND th.PROCESSLIST_ID=? AND l.OBJECT_SCHEMA=DATABASE() AND l.OBJECT_NAME='city'`, blocker, victim) == 0 {
		if time.Since(started) > 4*time.Second {
			t.Fatal("missing matching second city wait")
		}
		time.Sleep(5 * time.Millisecond)
	}
	switch fault {
	case "deadlock":
		var id int64
		hcMust(t, tx.QueryRow("SELECT id FROM city WHERE id=? FOR UPDATE", w.City).Scan(&id))
	case "disconnect":
		// Only the single connection created for this trial, on the verified test instance.
		exec(t, db, fmt.Sprintf("KILL CONNECTION %d", victim))
	}
	select {
	case err = <-done:
	case <-time.After(6 * time.Second):
		t.Fatal("blocked attempt did not exit")
	}
	hcMust(t, tx.Rollback())
	var me *mysql.MySQLError
	if err == nil || len(o.samples) != 1 || o.samples[0].Outcome == "committed" {
		t.Fatal(err, o.samples)
	}
	if fault != "disconnect" {
		if !errors.As(err, &me) || fault == "timeout" && me.Number != 1205 || fault == "deadlock" && me.Number != 1213 {
			t.Fatal(err)
		}
	} else if scalar(t, db, "SELECT COUNT(*) FROM performance_schema.threads WHERE PROCESSLIST_ID=?", victim) != 0 {
		t.Fatal("connection still live")
	}
	t.Logf("fault=%s event=%d elapsed=%s outcome=%s err=%v", fault, w.Event, time.Since(started), o.samples[0].Outcome, err)
}
