package citycache

import (
	"github.com/gomodule/redigo/redis"
	"my-clan-wars/internal/testredis"
	"strings"
	"testing"
	"time"
)

func TestGeneration(t *testing.T) {
	s := testredis.Start(t)
	ctx := t.Context()
	b := Binding{1, "unit", strings.Repeat("a", 32), s.RunID, strings.Repeat("b", 64), "rule"}
	client := func(b Binding, admin bool) *Client {
		pass := s.Password
		if admin {
			pass = s.Admin
		}
		c, e := New(b, s.Address, pass, admin)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	a, c := client(b, true), client(b, false)
	ok := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	reject := func(e error) {
		t.Helper()
		if e == nil {
			t.Fatal("not rejected")
		}
	}
	claim := func() string {
		t.Helper()
		v, e := c.Claim(ctx, 1)
		ok(e)
		if v == "" {
			t.Fatal("no ticket")
		}
		return v
	}
	ok(a.transition(ctx, "prepare"))
	reject(c.Invalidate(ctx, 1))
	reject(c.transition(ctx, "open"))
	ok(a.transition(ctx, "open"))
	// Test the Redis-side ACL as well as the local client type check.
	raw, e := c.pool.GetContext(ctx)
	ok(e)
	_, e = raw.Do("SET", c.prefix+"gate", "bad")
	reject(e)
	raw.Close()
	ok(c.Invalidate(ctx, 1))
	wrong := b
	wrong.Generation = strings.Repeat("e", 32)
	reject(client(wrong, false).Invalidate(ctx, 1))
	x := claim()
	ok(c.Invalidate(ctx, 1))
	y := claim()
	if x == y {
		t.Fatal("ticket reused")
	}
	publish := func(ticket string) error { return c.Publish(ctx, 1, 2, 9007199254740993, ticket, []byte("body")) }
	reject(publish(x))
	c.Release(ctx, 1, x)
	ok(publish(y))
	v, n, e := c.Read(ctx, 1, 2)
	ok(e)
	if string(v) != "body" || n != 9007199254740993 {
		t.Fatal(n)
	}
	_, _, e = c.Read(ctx, 1, 3)
	reject(e)
	// READY expiry drops only the snapshot. A new ticket must still differ.
	_, e = s.Root.Do("PEXPIRE", c.prefix+"c1", 1)
	ok(e)
	time.Sleep(10 * time.Millisecond)
	expired, _, e := c.Read(ctx, 1, 2)
	ok(e)
	if expired != nil {
		t.Fatal("expired key reused")
	}
	x = claim()
	time.Sleep(1050 * time.Millisecond)
	reject(publish(x))
	y = claim()
	reject(publish(x))
	ok(publish(y))
	// Exhaust only the disposable server, then restore it without deleting keys.
	_, e = s.Root.Do("CONFIG", "SET", "maxmemory", "1024")
	ok(e)
	// DEL may still succeed under OOM. Allocation of a new ticket must fail.
	_, e = c.Claim(ctx, 2)
	reject(e)
	_, e = s.Root.Do("CONFIG", "SET", "maxmemory", "0")
	ok(e)
	// Script errors (including a wrong counter type) must never acknowledge a write.
	_, e = s.Root.Do("DEL", c.prefix+"sequence")
	ok(e)
	_, e = s.Root.Do("LPUSH", c.prefix+"sequence", "0")
	ok(e)
	reject(c.Invalidate(ctx, 1))
	_, e = s.Root.Do("SET", c.prefix+"sequence", "1")
	ok(e)
	reject(c.Invalidate(ctx, 1))
	_, e = s.Root.Do("DEL", c.prefix+"sequence")
	ok(e)
	reject(c.Invalidate(ctx, 1))
	ok(a.transition(ctx, "close"))
	reject(a.transition(ctx, "open"))
	reject(a.transition(ctx, "prepare"))
}

func TestPinnedProcess(t *testing.T) {
	s := testredis.Start(t)
	b := Binding{2, "reconnect", strings.Repeat("a", 32), s.RunID, strings.Repeat("b", 64), "rule"}
	c, e := New(b, s.Address, s.Password, false)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	check := func(expect bool) {
		t.Helper()
		r, err := c.pool.GetContext(t.Context())
		if err == nil {
			_, err = redis.String(r.Do("INFO", "server"))
			r.Close()
		}
		if (err == nil) != expect {
			t.Fatal(err)
		}
	}
	check(true)
	s.Restart(t)
	check(false)
	check(false)
}
