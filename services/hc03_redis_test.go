//go:build hc03

package services

import (
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/internal/testredis"
)

// Explicit opt-in for the project's empty, dedicated PHPTS test instance.
// Never point this at a shared instance. There is no restart or CONFIG REWRITE.
func hcRedis(t *testing.T, world int64, generation string) *testredis.Server {
	t.Helper()
	id := os.Getenv("HC03_REDIS_RUN_ID")
	if id == "" {
		if os.Getenv("SLG_CITY_TEST_SERVER") == "" {
			t.Fatal("missing isolated Redis binary")
		}
		return testredis.Start(t)
	}
	if len(id) != 40 {
		t.Fatal("invalid pinned test run ID")
	}
	const address = "127.0.0.1:6379"
	dial := func() redis.Conn {
		c, err := redis.Dial("tcp", address, redis.DialConnectTimeout(2*time.Second), redis.DialReadTimeout(2*time.Second), redis.DialWriteTimeout(2*time.Second))
		hcMust(t, err)
		info, err := redis.String(c.Do("INFO"))
		hcMust(t, err)
		for _, value := range []string{"run_id:" + id, "role:master", "connected_slaves:0", "aof_enabled:0", "loading:0", "rdb_bgsave_in_progress:0"} {
			if !strings.Contains(info, "\r\n"+value+"\r\n") {
				c.Close()
				t.Fatal("wrong or busy Redis test process", value)
			}
		}
		return c
	}
	c := dial()
	defer c.Close()
	users, err := redis.Strings(c.Do("ACL", "USERS"))
	hcMust(t, err)
	info, err := redis.String(c.Do("INFO", "keyspace"))
	hcMust(t, err)
	if len(users) != 1 || users[0] != "default" || strings.Contains(info, "keys=") {
		t.Fatal("expected empty dedicated Redis with default ACL only")
	}
	original, err := redis.StringMap(c.Do("CONFIG", "GET", "save", "maxmemory-policy"))
	hcMust(t, err)
	if len(original) != 2 {
		t.Fatal("cannot verify Redis settings")
	}
	s := &testredis.Server{Address: address, RunID: id, Password: rand.Text(), Admin: rand.Text()}
	prefix := fmt.Sprintf("mcw:hc03:city:v1:w%d:g%s:", world, generation)
	t.Cleanup(func() {
		r := dial()
		defer r.Close()
		if _, e := r.Do("ACL", "DELUSER", "city", "city_admin"); e != nil {
			t.Error(e)
		}
		// Revoke writers first. Delete only this trial's random generation.
		keys, e := redis.Strings(r.Do("KEYS", prefix+"*"))
		if e != nil {
			t.Error(e)
		}
		for _, key := range keys {
			if strings.HasPrefix(key, prefix) {
				if _, e = r.Do("DEL", key); e != nil {
					t.Error(e)
				}
			}
		}
		_, e = r.Do("CONFIG", "SET", "save", original["save"], "maxmemory-policy", original["maxmemory-policy"])
		hcMust(t, e)
		settings, e := redis.StringMap(r.Do("CONFIG", "GET", "save", "maxmemory-policy"))
		hcMust(t, e)
		n, e := redis.Int(r.Do("DBSIZE"))
		hcMust(t, e)
		remaining, e := redis.Strings(r.Do("ACL", "USERS"))
		hcMust(t, e)
		if n != 0 || len(remaining) != 1 || remaining[0] != "default" || settings["save"] != original["save"] || settings["maxmemory-policy"] != original["maxmemory-policy"] {
			t.Fatal("Redis restoration mismatch")
		}
		t.Log("verified Redis restoration", n, remaining, settings)
	})
	_, err = c.Do("CONFIG", "SET", "save", "", "maxmemory-policy", "noeviction")
	hcMust(t, err)
	_, err = c.Do("ACL", "SETUSER", "city_admin", "on", ">"+s.Admin, "~"+prefix+"*", "+info", "+eval", "+get", "+exists", "+mset", "+set", "+config|get")
	hcMust(t, err)
	_, err = c.Do("ACL", "SETUSER", "city", "on", ">"+s.Password, "+info", "+eval", "+get", "~"+prefix+"*", "(+set +incr +del ~"+prefix+"sequence ~"+prefix+"mirror ~"+prefix+"c[0-9]*)")
	hcMust(t, err)
	return s
}
