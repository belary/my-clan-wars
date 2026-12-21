// Package citycache implements the optional single-primary city snapshot protocol.
package citycache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gomodule/redigo/redis"
)

var ErrGuard = errors.New("city cache guard unavailable")
var word = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

type Binding struct {
	World                                      int64
	Dataset, Generation, RunID, Identity, Rule string
}

func (b Binding) Digest() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%s:%s:%s:%s", b.World, b.Dataset, b.Generation, b.RunID, b.Identity, b.Rule))))
}

func validHex(s string, n int) bool {
	_, err := hex.DecodeString(s)
	return err == nil && len(s) == n && strings.ToLower(s) == s
}

type Client struct {
	b       Binding
	prefix  string
	pool    *redis.Pool
	admin   bool
	writers *redis.Pool
	stop    context.CancelFunc
	retryAt atomic.Int64
}

func (c *Client) Binding() Binding { return c.b }
func (c *Client) Close() error {
	if c.stop != nil {
		c.stop()
		c.writers.Close()
	}
	return c.pool.Close()
}

// Pin each physical connection, including replacements. Explicit, dedicated
// Redis ACL users separate control-plane access from the city data path.
func New(b Binding, address, password string, admin bool) (*Client, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || net.ParseIP(host) == nil || port == "" || password == "" || b.World <= 0 || !word.MatchString(b.Dataset) || !word.MatchString(b.Rule) || !validHex(b.Generation, 32) || !validHex(b.Identity, 64) || !validHex(b.RunID, 40) {
		return nil, ErrGuard
	}
	user := "city"
	if admin {
		user = "city_admin"
	}
	c := &Client{b: b, admin: admin, prefix: fmt.Sprintf("mcw:%s:city:v1:w%d:g%s:", b.Dataset, b.World, b.Generation)}
	c.pool = &redis.Pool{MaxIdle: 4, MaxActive: 16, IdleTimeout: time.Minute, DialContext: func(ctx context.Context) (redis.Conn, error) {
		conn, e := redis.DialContext(ctx, "tcp", address, redis.DialUsername(user), redis.DialPassword(password), redis.DialConnectTimeout(150*time.Millisecond), redis.DialReadTimeout(150*time.Millisecond), redis.DialWriteTimeout(150*time.Millisecond))
		if e != nil {
			return nil, ErrGuard
		}
		if admin {
			conf, e := redis.StringMap(redis.DoContext(conn, ctx, "CONFIG", "GET", "save"))
			if e != nil || len(conf) != 1 || conf["save"] != "" {
				conn.Close()
				return nil, ErrGuard
			}
		}
		info, e := redis.String(redis.DoContext(conn, ctx, "INFO"))
		for _, field := range []string{"run_id:" + b.RunID, "role:master", "maxmemory_policy:noeviction", "aof_enabled:0", "loading:0"} {
			if e != nil || !strings.Contains(info, "\r\n"+field+"\r\n") {
				conn.Close()
				return nil, ErrGuard
			}
		}
		return conn, nil
	}}
	if !admin {
		// The writer pool can only dial from the warmer, never under a MySQL lock.
		c.writers = &redis.Pool{MaxIdle: 4, MaxActive: 4, DialContext: func(ctx context.Context) (redis.Conn, error) {
			if ctx.Value(warmKey{}) != true {
				return nil, ErrGuard
			}
			return c.pool.DialContext(ctx)
		}}
		ctx, stop := context.WithCancel(context.WithValue(context.Background(), warmKey{}, true))
		c.stop = stop
		c.warm(ctx)
		go func() {
			t := time.NewTicker(250 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					c.warm(ctx)
				}
			}
		}()
	}
	return c, nil
}

type warmKey struct{}

func (c *Client) warm(ctx context.Context) {
	if c.writers.ActiveCount() >= 4 {
		return
	}
	for range 4 {
		conn, err := c.writers.GetContext(ctx)
		if err != nil {
			return
		}
		defer conn.Close()
	}
}

func (c *Client) call(ctx context.Context, script string, city int64, args ...any) (string, error) {
	pool := c.pool
	timeout := 100 * time.Millisecond
	if script == data {
		if args[0] == "invalidate" {
			if c.writers == nil {
				return "", ErrGuard
			}
			pool = c.writers
			timeout = 40 * time.Millisecond
		} else if time.Now().UnixNano() < c.retryAt.Load() {
			return "", ErrGuard
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := pool.GetContext(ctx)
	if err != nil {
		if script == data {
			c.retryAt.Store(time.Now().Add(250 * time.Millisecond).UnixNano())
		}
		return "", ErrGuard
	}
	defer conn.Close()
	a := []any{script, 4, c.prefix + "gate", c.prefix + "sequence", c.prefix + "mirror", c.prefix + "c" + strconv.FormatInt(city, 10), c.b.Digest()}
	v, err := redis.String(redis.DoContext(conn, ctx, "EVAL", append(a, args...)...))
	if err != nil && script == data {
		c.retryAt.Store(time.Now().Add(250 * time.Millisecond).UnixNano())
	}
	if err != nil || v == "!" {
		return "", ErrGuard
	}
	return v, nil
}

const control = `
local gate=redis.call('GET',KEYS[1])
local p,o,x='P'..ARGV[1],'O'..ARGV[1],'X'..ARGV[1]
if ARGV[2]=='prepare' and not gate and redis.call('EXISTS',KEYS[2],KEYS[3])==0 then
 redis.call('MSET',KEYS[1],p,KEYS[2],'0',KEYS[3],'0')
elseif ARGV[2]=='open' and gate==p and redis.call('GET',KEYS[2])=='0' and redis.call('GET',KEYS[3])=='0' then
 redis.call('SET',KEYS[1],o)
elseif ARGV[2]=='close' and (gate==p or gate==o or gate==x) then
 redis.call('SET',KEYS[1],x)
else return '!' end
return 'ok'`

func (c *Client) transition(ctx context.Context, op string) error {
	if !c.admin {
		return ErrGuard
	}
	_, err := c.call(ctx, control, 0, op)
	return err
}

// A second non-expiring copy detects a missing or rewound counter. Redis
// increments signed integers exactly. Never stringify a Lua floating number.
const data = `
if redis.call('GET',KEYS[1])~='O'..ARGV[1] then return '!' end
local n=redis.call('GET',KEYS[2])
if not n or n~=redis.call('GET',KEYS[3]) or n=='9223372036854775807' or not string.match(n,'^%d+$') then return '!' end
local k,op=KEYS[4],ARGV[2]
if op=='invalidate' then redis.call('DEL',k) return 'ok' end
local v=redis.call('GET',k)
if op=='read' then
 if not v then return '' end
 if string.sub(v,1,#ARGV[3])==ARGV[3] then return v end
 return '-'
elseif op=='claim' then
 if v then return '' end
 redis.call('INCR',KEYS[2])
 local t=redis.call('GET',KEYS[2])
 redis.call('SET',KEYS[3],t)
 redis.call('SET',k,'B'..t,'PX',ARGV[3])
 return t
elseif op=='publish' and v=='B'..ARGV[3] then
 redis.call('SET',k,ARGV[4],'PX',ARGV[5])
elseif op=='release' and v=='B'..ARGV[3] then redis.call('DEL',k)
elseif op=='reject' and v==ARGV[3] then redis.call('DEL',k)
else return '!' end
return 'ok'`

func (c *Client) Invalidate(ctx context.Context, id int64) error {
	_, err := c.call(ctx, data, id, "invalidate")
	return err
}
func (c *Client) Claim(ctx context.Context, id int64) (string, error) {
	return c.call(ctx, data, id, "claim", 1000)
}
func (c *Client) Release(ctx context.Context, id int64, ticket string) {
	c.call(ctx, data, id, "release", ticket)
}

func (c *Client) header(city, player int64) string {
	return fmt.Sprintf("R%s:%d:%d:", c.b.Digest(), city, player)
}

const maxSize = 32 << 10

func (c *Client) Publish(ctx context.Context, city, player, rev int64, ticket string, body []byte) error {
	if len(body) == 0 || len(body) > maxSize || rev <= 0 || player <= 0 || city <= 0 || ticket == "" {
		return ErrGuard
	}
	payload := fmt.Sprintf("%s%d:%x:%s", c.header(city, player), rev, sha256.Sum256(body), body)
	_, err := c.call(ctx, data, city, "publish", ticket, payload, 60000)
	return err
}

// An empty body with no error means the key is absent and eligible for a ticket.
func (c *Client) Read(ctx context.Context, city, player int64) ([]byte, int64, error) {
	head := c.header(city, player)
	v, err := c.call(ctx, data, city, "read", head)
	if err != nil || v == "-" {
		return nil, 0, ErrGuard
	}
	if v == "" {
		return nil, 0, nil
	}
	parts := strings.SplitN(strings.TrimPrefix(v, head), ":", 3)
	rev, e := strconv.ParseInt(parts[0], 10, 64)
	if e != nil || rev <= 0 || len(parts) != 3 || len(parts[2]) > maxSize || fmt.Sprintf("%x", sha256.Sum256([]byte(parts[2]))) != parts[1] {
		c.call(ctx, data, city, "reject", v)
		return nil, 0, ErrGuard
	}
	return []byte(parts[2]), rev, nil
}
