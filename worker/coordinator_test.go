package worker

import (
	"context"
	"crypto/rand"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

func TestScanQueryFailure(t *testing.T) {
	db, _ := testdb.OpenWithDSN(t)
	g, err := services.New(db)
	if err != nil {
		t.Fatal(err)
	}
	s := testLeaseStore(t, testdb.RedisAddr(t), rand.Text())

	c := cityCoordinator{store: s, interval: time.Second, scanner: services.NewScanner(g, 2, 1, 1)}
	// The empty database has no world_event table.
	if _, err = c.round(t.Context()); err == nil {
		t.Fatal("query should fail")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = c.round(ctx); err == nil {
		t.Fatal("canceled scan succeeded")
	}
	n, err := redis.Int(s.client.do(t.Context(), "EXISTS", s.progress))
	if err != nil || n != 0 {
		t.Fatal("published after failed query", err)
	}
}
