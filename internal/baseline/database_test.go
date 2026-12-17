package baseline

import (
	"context"
	"database/sql"
	"errors"
	"my-clan-wars/config"
	"my-clan-wars/settings"
	"testing"
	"time"
)

func TestDatabaseSaturation(t *testing.T) {
	d := newDataset(t, 1, time.Now().UTC().Truncate(time.Second))
	var pools []*sql.DB
	var held []*sql.Conn
	total := 0
	for _, n := range []int{2, 3, 1} {
		pool, err := settings.OpenPool(d.dsn, config.Database{MaxOpen: n, MaxIdle: 1, MaxLifetime: time.Second, MaxIdleTime: time.Second})
		must(t, err)
		defer pool.Close()
		pools = append(pools, pool)
		for range n {
			conn, err := pool.Conn(t.Context())
			must(t, err)
			held = append(held, conn)
			total++
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		_, err = pool.Conn(ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || pool.Stats().OpenConnections != n || pool.Stats().WaitCount == 0 {
			t.Fatal("pool bound", n, err, pool.Stats())
		}
	}
	if total != 6 {
		t.Fatal(total)
	}
	for _, conn := range held {
		must(t, conn.Close())
	}
	for _, pool := range pools {
		must(t, pool.PingContext(t.Context()))
	}
	time.Sleep(1100 * time.Millisecond)
	for _, pool := range pools {
		must(t, pool.PingContext(t.Context()))
		if pool.Stats().MaxLifetimeClosed+pool.Stats().MaxIdleTimeClosed == 0 {
			t.Fatal("connection expiry not applied")
		}
	}
	t.Log("three independent pools reached 2+3+1=6 connections, all waits timed out and recovered")
	d.game.DB.SetMaxOpenConns(1)
	heldConnection, err := d.game.DB.Conn(t.Context())
	must(t, err)
	d.game.DatabaseTimeout = 30 * time.Millisecond
	_, err = d.build(t.Context(), 0)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	must(t, heldConnection.Close())
	var commands int
	must(t, d.game.DB.QueryRow("SELECT COUNT(*) FROM command_request WHERE world_id=?", d.world).Scan(&commands))
	if commands != 0 {
		t.Fatal("partial command")
	}
	d.game.DatabaseTimeout = time.Second
	d.cities[0].order, err = d.build(t.Context(), 0)
	must(t, err)
	d.game.Now = func() time.Time { return d.cities[0].order.FinishAt.Add(time.Second) }
	heldConnection, err = d.game.DB.Conn(t.Context())
	must(t, err)
	d.game.DatabaseTimeout = 30 * time.Millisecond
	for range 3 {
		_, err = d.game.ProcessOne(t.Context(), d.world)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	}
	must(t, heldConnection.Close())
	var retries, status int
	must(t, d.game.DB.QueryRow("SELECT retry_count,status FROM world_event WHERE world_id=?", d.world).Scan(&retries, &status))
	if retries != 0 || status != 0 {
		t.Fatal("temporary failure changed event", retries, status)
	}
	d.game.DatabaseTimeout = time.Second
	must(t, d.game.Tick(t.Context()))
	d.reconcile(t)
	t.Log("timed-out command retried with original ID, blocked event recovered without consuming business retries; reconciliation passed")
}
