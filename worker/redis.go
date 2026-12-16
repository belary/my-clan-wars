package worker

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/config"
	"my-clan-wars/services"
)

type redisClient struct {
	pool           *redis.Pool
	acquireTimeout time.Duration
	callTimeout    time.Duration
	observer       services.Observer
	// Only the probe loop updates these counters.
	degraded     bool
	calls        int64
	timeouts     int64
	contentions  int64
	degradations int64
	recoveries   int64
	waitTotal    time.Duration
}

func newRedisClient(cfg config.RedisConfig) *redisClient {
	if !cfg.Enabled {
		return nil
	}
	cfg = cfg.Defaults()
	return &redisClient{
		acquireTimeout: cfg.AcquireTimeout,
		callTimeout:    cfg.AcquireTimeout + 2*cfg.IOTimeout,
		pool: &redis.Pool{
			MaxActive: cfg.PoolSize, MaxIdle: cfg.PoolSize, Wait: true,
			DialContext: func(ctx context.Context) (redis.Conn, error) {
				return redis.DialContext(ctx, "tcp", cfg.Addr,
					redis.DialUsername(cfg.Username), redis.DialPassword(cfg.Password),
					redis.DialConnectTimeout(cfg.DialTimeout),
					redis.DialReadTimeout(cfg.IOTimeout), redis.DialWriteTimeout(cfg.IOTimeout))
			},
		},
	}
}

// One attempt only. Acquisition includes pool wait, dial and authentication.
func (c *redisClient) do(parent context.Context, command string, args ...any) (any, error) {
	ctx, cancel := context.WithTimeout(parent, c.callTimeout)
	defer cancel()
	acquire, release := context.WithTimeout(ctx, c.acquireTimeout)
	conn, err := c.pool.GetContext(acquire)
	release()
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return redis.DoContext(conn, ctx, command, args...)
}

func (c *redisClient) ping(parent context.Context) error {
	pong, err := redis.String(c.do(parent, "PING"))
	if err != nil {
		return err
	}
	if pong != "PONG" {
		return errors.New("invalid Redis PING response")
	}
	return nil
}

func (c *redisClient) count(name string) {
	if c.observer != nil {
		c.observer.Count(name)
	}
}

// Run independently of both scan loops. Never log raw server replies or credentials.
func (c *redisClient) probe(ctx context.Context) error {
	before := c.pool.Stats()
	start := time.Now()
	err := c.ping(ctx)
	elapsed := time.Since(start)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.calls++
	after := c.pool.Stats()
	wait := after.WaitDuration - before.WaitDuration
	// Redigo excludes waits that end with a context deadline from WaitDuration.
	if before.ActiveCount == c.pool.MaxActive && before.IdleCount == 0 && errors.Is(err, context.DeadlineExceeded) && wait == 0 {
		wait = elapsed
	}
	if wait > 0 {
		c.contentions++
		c.waitTotal += wait
		c.count("redis_pool_contention")
	}
	if c.observer != nil {
		c.observer.Duration("redis_probe", elapsed)
		c.observer.Duration("redis_pool_wait", wait)
	}
	reason := "ok"
	var netErr net.Error
	var reply redis.Error
	switch {
	case err == nil:
		c.count("redis_probe_ok")
	case errors.As(err, &netErr) && netErr.Timeout():
		reason = "timeout"
		c.timeouts++
		c.count("redis_timeout")
	case errors.As(err, &reply):
		reason = "server_rejection"
	default:
		reason = "connection_or_protocol"
	}
	changed := c.degraded != (err != nil)
	if changed {
		c.degraded = err != nil
		if c.degraded {
			c.degradations++
			c.count("redis_degraded")
		} else {
			c.recoveries++
			c.count("redis_recovered")
		}
	}
	if changed || c.calls == 1 || c.calls%12 == 0 {
		level := slog.LevelInfo
		if c.degraded {
			level = slog.LevelWarn
		}
		slog.Log(ctx, level, "redis health", "degraded", c.degraded, "result", reason,
			"elapsed", elapsed, "calls", c.calls, "timeouts", c.timeouts, "pool_wait_total", c.waitTotal,
			"pool_contentions", c.contentions, "degradations", c.degradations, "recoveries", c.recoveries)
	}
	return nil
}
