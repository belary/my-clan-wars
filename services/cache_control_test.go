package services

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
	"time"

	"my-clan-wars/internal/citycache"
	"my-clan-wars/internal/testredis"
)

func testBinding(t *testing.T, f *fixture, s *testredis.Server) citycache.Binding {
	var id int64
	var published time.Time
	if err := f.s.DB.QueryRow("SELECT r.id,r.published_at FROM game_world w JOIN cfg_ruleset r ON r.id=w.ruleset_id WHERE w.id=?", f.world).Scan(&id, &published); err != nil {
		t.Fatal(err)
	}
	var gen [16]byte
	rand.Read(gen[:])
	return citycache.Binding{World: f.world, Dataset: "trial", Generation: fmt.Sprintf("%x", gen), RunID: s.RunID, Identity: strings.Repeat("a", 64), Rule: citycache.Revision(id, published)}
}

func testCache(t *testing.T, b citycache.Binding, s *testredis.Server, admin bool) *citycache.Client {
	p := s.Password
	if admin {
		p = s.Admin
	}
	c, e := citycache.New(b, s.Address, p, admin)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestCityCacheModes(t *testing.T) {
	f := mistFixture(t)
	s := testredis.Start(t)
	b := testBinding(t, f, s)
	a, c := testCache(t, b, s, true), testCache(t, b, s, false)
	db, ctx := f.s.DB, t.Context()
	if scalar(t, db, "SELECT COUNT(*) FROM game_world WHERE cache_mode<>'DB_ONLY'") != 0 {
		t.Fatal("not off by default")
	}
	if err := a.Enable(ctx, db, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Invalidate(ctx, 1); err != nil {
		t.Fatal(err)
	}
	other := testCache(t, testBinding(t, f, s), s, true)
	if other.Enable(ctx, db, "") == nil || other.Disable(ctx, db) == nil {
		t.Fatal("stale coordinator")
	}
	if err := a.Disable(ctx, db); err != nil {
		t.Fatal(err)
	}
	if a.Enable(ctx, db, "") == nil || c.Invalidate(ctx, 1) == nil {
		t.Fatal("reopened")
	}
	if scalar(t, db, "SELECT COUNT(*) FROM game_world WHERE cache_mode<>'DB_ONLY'") != 0 {
		t.Fatal("not closed")
	}
}
