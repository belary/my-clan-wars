//go:build hc03

package baseline

import (
	"crypto/rand"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/internal/testredis"
	"my-clan-wars/services"
)

func ho04Broker(t *testing.T) (config.Config, *testredis.Server) {
	t.Helper()
	if os.Getenv("HC03_UUID") == "" || os.Getenv("SLG_TEST_PULSAR_URL") != "pulsar://127.0.0.1:26691" {
		t.Skip("requires HO04 isolated broker")
	}
	cfg := testdb.Pulsar(t).WorkerDefaults()
	if cfg.QueueDepth != 8 || cfg.Shards != 32 || cfg.Consumers != 4 || cfg.Prefetch != 64 || cfg.Publishers != 1 {
		t.Fatal("unexpected broker limits")
	}
	s := testredis.Start(t)
	env := "ho04-" + rand.Text()
	_, err := s.Root.Do("ACL", "SETUSER", "scanner", "on", ">"+s.Password, "~my-clan-wars:"+env+":*", "+ping", "+set", "+get", "+del", "+hset", "+hmget", "+eval", "+time", "+expire", "+pexpire")
	must(t, err)
	cfg.Redis = config.RedisConfig{Enabled: true, ScanEnabled: true, Environment: env, Addr: s.Address, Username: "scanner", Password: s.Password}
	t.Logf("isolated redis=%s run=%s queue depth=%d", s.Address, s.RunID, cfg.QueueDepth)
	return cfg, s
}

func TestHO04BrokerRecovery(t *testing.T) {
	gate := os.Getenv("SLG_MARCH_BROKER_GATE")
	if gate == "" {
		t.Skip("requires standalone broker restart")
	}
	cfg, _ := ho04Broker(t)
	marchBrokerRecovery(t, gate, cfg)
}

// Both workers exit while the arrival is claimed, before publication. Local
// workers must rediscover the same arrival without touching shared progress.
func TestHO04Rollback(t *testing.T) {
	cfg, s := ho04Broker(t)
	bin := buildTrainingBinary(t)
	var owners [2]*cacheNode
	var api *cacheNode
	d, r, wake := processMarchDatasetWith(t, func(d *dataset) {
		api = trainingNode(t, d, bin, "api")
		for i := range owners {
			owners[i] = startMarchNode(t, d, bin, "worker", cfg)
			owners[i].arm(t, "publish_claim")
		}
		eventually(t, 4*time.Second, func() bool {
			return marchCounts(t, owners[0])["redis_scan_completed"]+marchCounts(t, owners[1])["redis_scan_completed"] > 0
		})
	})
	db := d.game.DB
	eventually(t, 6*time.Second, func() bool {
		for _, n := range owners {
			entered, e := n.fault("state", "")
			must(t, e)
			if entered {
				return true
			}
		}
		return false
	})
	for _, n := range owners {
		n.kill()
	}
	start := time.Now()
	checkMarchStage(t, d, r.MarchID, 0)
	prefix, err := cfg.Redis.ScanPrefix(d.dsn)
	must(t, err)
	cursor := func() string {
		v, e := redis.String(s.Root.Do("HGET", prefix+"{mist}:progress", "completed"))
		must(t, e)
		return v
	}
	saved := cursor()
	checkClaim := func(status int) {
		var n int
		must(t, db.QueryRow("SELECT COUNT(*) FROM world_event WHERE world_id=? AND id=? AND status=? AND publish_attempts=1 AND published_at IS NULL", d.world, wake.Event, status).Scan(&n))
		if n != 1 {
			t.Fatal("unexpected claim", status, n)
		}
	}
	checkClaim(0)
	_, err = db.Exec("UPDATE game_world SET march_enabled=0 WHERE id=?", d.world)
	must(t, err)
	if os.Getenv("HC_ACTOR_FENCING") == "1" {
		api.kill()
		eventually(t, 2*time.Second, func() bool {
			var live int
			must(t, db.QueryRow("SELECT COUNT(*) FROM city_actor_fence WHERE world_id=? AND lease_until>UTC_TIMESTAMP(6)", d.world).Scan(&live))
			return live == 0
		})
		for _, key := range []string{"HC_ACTOR_FENCING", "HC_CITY_ACTORS", "HC_SCAN_BURST", "HC_SCAN_DYNAMIC"} {
			t.Setenv(key, "0")
		}
		api = trainingNode(t, d, bin, "api")
		t.Log("old processes stopped, no live DB tickets; all four Actor/scan switches disabled")
	}
	cfg.Redis = config.RedisConfig{}
	for i := range owners {
		owners[i] = startMarchNode(t, d, bin, "worker", cfg)
	}
	eventually(t, 12*time.Second, func() bool {
		var state int
		must(t, db.QueryRow("SELECT status FROM army_march WHERE id=?", r.MarchID).Scan(&state))
		return state == 2
	})
	checkClaim(1)
	checkMarchStage(t, d, r.MarchID, 2)
	var receipt services.MarchReceipt
	api.check(t, fmt.Sprintf("/api/v1/worlds/%d/cities/%d/marches/result?request_id=crash-march", d.world, r.City), "", 200, &receipt)
	if receipt != r || cursor() != saved {
		t.Fatal("receipt or shared cursor changed")
	}
	commits := 0
	for _, n := range owners {
		counts := marchCounts(t, n)
		if counts["redis_lease_acquired"] != 0 || counts["redis_scan_started"] != 0 {
			t.Fatal("coordination remained enabled")
		}
		commits += counts["march_result_scan_committed"]
	}
	if commits != 1 {
		t.Fatal("not recovered by local scan", commits)
	}
	t.Logf("arrival=%d pending claim recovered by local scan without republication, receipt and return verified in %s", wake.Event, time.Since(start))
}
