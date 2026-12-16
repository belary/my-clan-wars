package worker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"
	"time"

	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
)

func TestRedisDisabled(t *testing.T) {
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if newRedisClient(config.RedisConfig{Addr: l.Addr().String()}) != nil {
		t.Fatal("disabled client created")
	}
	if err := l.SetDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if conn, err := l.Accept(); err == nil {
		conn.Close()
		t.Fatal("unexpected connection")
	} else if e, ok := err.(net.Error); !ok || !e.Timeout() {
		t.Fatal(err)
	}
}

func TestRedisPoolBudget(t *testing.T) {
	addr := testdb.RedisAddr(t)
	for _, n := range []int{1, 2, 4} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			var c *redisClient
			peak := 0
			for range n {
				c = newRedisClient(config.RedisConfig{Enabled: true, Addr: addr})
				defer c.pool.Close()
				for range 2 {
					conn, err := c.pool.GetContext(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					defer conn.Close()
					if _, err = conn.Do("PING"); err != nil {
						t.Fatal(err)
					}
				}
				peak += c.pool.ActiveCount()
			}
			start := time.Now()
			err := c.probe(t.Context())
			elapsed := time.Since(start)
			t.Logf("workers=%d connections=%d saturated_wait=%v", n, peak, elapsed)
			if peak != 2*n || err != nil || c.contentions != 1 || c.timeouts != 1 || !c.degraded || elapsed > c.callTimeout || c.pool.ActiveCount() != 2 {
				t.Fatal("budget violation", err)
			}
		})
	}
}

func TestRedisLifecycle(t *testing.T) {
	c := newRedisClient(config.RedisConfig{Enabled: true, Addr: testdb.RedisAddr(t)})
	defer c.pool.Close()
	if err := c.ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	if c.pool.Stats().IdleCount != 1 {
		t.Fatal("connection not returned")
	}
	if err := c.pool.Close(); err != nil || c.pool.ActiveCount() != 0 {
		t.Fatal("pool did not shut down", err)
	}
}

func TestRedisUnavailable(t *testing.T) {
	for _, mode := range []string{"refused", "silent"} {
		t.Run(mode, func(t *testing.T) {
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			c := newRedisClient(config.RedisConfig{Enabled: true, Addr: l.Addr().String()})
			defer c.pool.Close()
			if mode == "refused" {
				l.Close()
			}
			for range 2 {
				start := time.Now()
				if err := c.probe(t.Context()); err != nil {
					t.Fatal(err)
				}
				if time.Since(start) > c.callTimeout || !c.degraded || c.degradations != 1 || c.pool.ActiveCount() != 0 {
					t.Fatal("degradation or connection budget violated")
				}
			}
			if mode == "silent" && c.timeouts != 2 {
				t.Fatal("missing read timeouts")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if !errors.Is(c.probe(ctx), context.Canceled) || c.calls != 2 {
				t.Fatal("cancellation counted as failure")
			}
		})
	}
}
