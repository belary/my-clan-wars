package baseline

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

func marchCounts(t *testing.T, n *cacheNode) map[string]int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), "GET", n.control+"/state", nil)
	must(t, err)
	req.Header.Set("Authorization", "Bearer "+n.key)
	res, err := n.client.Do(req)
	must(t, err)
	defer res.Body.Close()
	var v struct{ Counts map[string]int }
	must(t, json.NewDecoder(res.Body).Decode(&v))
	return v.Counts
}

func TestMarchBrokerRecovery(t *testing.T) {
	gate := os.Getenv("SLG_MARCH_BROKER_GATE")
	if gate == "" {
		t.Skip("requires owned standalone broker restart coordination")
	}
	marchBrokerRecovery(t, gate, testdb.Pulsar(t))
}

func marchBrokerRecovery(t *testing.T, gate string, cfg config.Config) {
	bin := buildTrainingBinary(t)
	var nodes, apis [2]*cacheNode
	d, r, wake := processMarchDatasetWith(t, func(d *dataset) {
		for i := range nodes {
			apis[i] = trainingNode(t, d, bin, "api")
			nodes[i] = startMarchNode(t, d, bin, "worker", cfg)
			nodes[i].arm(t, "publish_claim")
			t.Logf("api=%d worker=%d", apis[i].cmd.Process.Pid, nodes[i].cmd.Process.Pid)
		}
	})
	db := d.game.DB
	var sender *cacheNode
	eventually(t, 5*time.Second, func() bool {
		for _, n := range nodes {
			yes, e := n.fault("state", "")
			must(t, e)
			if yes {
				sender = n
				return true
			}
		}
		return false
	})
	checkMarchStage(t, d, r.MarchID, 0)
	var attempt int
	must(t, db.QueryRow("SELECT publish_attempts FROM world_event WHERE id=? AND status=0 AND published_at IS NULL", wake.Event).Scan(&attempt))
	if attempt != 1 {
		t.Fatal("unexpected claim", attempt)
	}
	start := time.Now()
	t.Logf("event=%d claim=%d worker=%d stop_requested=%s", wake.Event, attempt, sender.cmd.Process.Pid, start.UTC())
	must(t, os.WriteFile(gate, []byte("ready"), 0600))
	eventually(t, 30*time.Second, func() bool {
		c, e := net.DialTimeout("tcp", strings.TrimPrefix(cfg.PulsarURL, "pulsar://"), 100*time.Millisecond)
		if e != nil {
			return true
		}
		c.Close()
		return false
	})
	for _, n := range nodes {
		n.set(t, "release", "")
	}
	eventually(t, 12*time.Second, func() bool { return marchCounts(t, sender)["publish_failed"] > 0 })
	sender.kill()
	checkMarchStage(t, d, r.MarchID, 0)
	t.Logf("event=%d send failed after broker stop, publisher exited at %s (+%s)", wake.Event, time.Now().UTC(), time.Since(start))
	released := time.Now()
	var battle time.Duration
	var state int
	eventually(t, 75*time.Second, func() bool {
		must(t, db.QueryRow("SELECT status FROM army_march WHERE id=?", r.MarchID).Scan(&state))
		if state >= 1 && battle == 0 {
			battle = time.Since(released)
		}
		return state == 2
	})
	t.Logf("since publisher exit battle=%v return=%v", battle, time.Since(released))
	for _, n := range nodes {
		if n == sender {
			continue
		}
		counts := marchCounts(t, n)
		if counts["march_result_scan_committed"] != 1 || counts["ack"] != 0 || counts["nonempty_city_page"] != 2 {
			t.Fatal(counts)
		}
		if cfg.Redis.ScanEnabled && (counts["redis_scan_started"] < 2 || counts["redis_scan_fallback"] != 0) {
			t.Fatal("missing shared takeover", counts)
		}
		t.Logf("coordinated=%t nonempty=%d shared pages started=%d completed=%d return completions=%d", cfg.Redis.ScanEnabled, counts["nonempty_city_page"], counts["redis_scan_started"], counts["redis_scan_completed"], counts["completion_scan"])
		t.Logf("offline recovery worker=%d elapsed=%s scan=%d ACK=%d", n.cmd.Process.Pid, time.Since(start), counts["march_result_scan_committed"], counts["ack"])
		n.kill()
	}
	checkMarchStage(t, d, r.MarchID, 2)
	t.Logf("offline reconciliation after publisher exit=%s", time.Since(released))
	must(t, os.WriteFile(gate, []byte("scan-complete"), 0600))
	eventually(t, 180*time.Second, func() bool { _, err := os.Stat(gate + ".restored"); return err == nil })
	for i := range nodes {
		nodes[i] = startMarchNode(t, d, bin, "worker", cfg)
	}
	var ret services.Wake
	must(t, db.QueryRow("SELECT world_id,city_id,id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID).Scan(&ret.World, &ret.City, &ret.Event))
	notify := d.notify(t, cfg)
	for _, w := range []services.Wake{ret, wake, ret, wake} {
		notify(w)
	}
	var ack, duplicates, received, redelivered int
	eventually(t, 15*time.Second, func() bool {
		ack, duplicates, received, redelivered = 0, 0, 0, 0
		for _, n := range nodes {
			counts := marchCounts(t, n)
			ack += counts["ack"]
			duplicates += counts["wake_duplicate"]
			received += counts["received"]
			redelivered += counts["redelivered"]
		}
		return ack >= 4 && duplicates >= 4
	})
	for _, n := range apis {
		var saved services.MarchReceipt
		n.check(t, fmt.Sprintf("/api/v1/worlds/%d/cities/%d/marches/result?request_id=crash-march", d.world, r.City), "", 200, &saved)
		if !reflect.DeepEqual(saved, r) {
			t.Fatal("receipt changed")
		}
	}
	checkMarchStage(t, d, r.MarchID, 2)
	t.Logf("reverse-order replay events=%d,%d received=%d redelivered=%d duplicate=%d ack=%d total=%s", ret.Event, wake.Event, received, redelivered, duplicates, ack, time.Since(start))
}

func TestMarchBrokerAckLoss(t *testing.T) {
	cfg := testdb.Pulsar(t)
	d, r, arrival := processMarchDataset(t)
	exe, err := os.Executable()
	must(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestBrokerCrash$")
	cmd.Env = append(os.Environ(), "SLG_CHILD_CRASH=event_committed", "SLG_CHILD_DATABASE="+d.dsn, "SLG_CHILD_TOPIC="+cfg.PulsarTopic)
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 73 {
		t.Fatalf("%v %s", err, out)
	}
	var count, state int
	must(t, d.game.DB.QueryRow("SELECT COUNT(*) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&count))
	must(t, d.game.DB.QueryRow("SELECT status FROM army_march WHERE id=?", r.MarchID).Scan(&state))
	if count != 1 || state != 1 {
		t.Fatal(count, state)
	}
	checkMarchStage(t, d, r.MarchID, 1)
	// A disconnected KeyShared consumer can be replaced with a zero
	// redelivery counter. Read the unacked event from the same subscription,
	// then close without ACK so the real worker still has to resolve it.
	func() {
		client, e := pulsar.NewClient(pulsar.ClientOptions{URL: cfg.PulsarURL, OperationTimeout: 5 * time.Second})
		must(t, e)
		defer client.Close()
		sub, e := client.Subscribe(pulsar.ConsumerOptions{Topic: cfg.PulsarTopic, SubscriptionName: cfg.PulsarSubscription, Type: pulsar.KeyShared})
		must(t, e)
		defer sub.Close()
		for {
			msg, e := sub.Receive(ctx)
			must(t, e)
			var old services.Wake
			must(t, json.Unmarshal(msg.Payload(), &old))
			if old != arrival {
				continue
			}
			var attempts int
			must(t, d.game.DB.QueryRow("SELECT publish_attempts FROM world_event WHERE id=? AND status=1", arrival.Event).Scan(&attempts))
			if attempts != 1 || msg.Key() != arrival.Key() {
				t.Fatal("arrival identity or publish count", old, attempts)
			}
			t.Logf("committed unacked event=%d publications=%d message=%s redelivery_count=%d", arrival.Event, attempts, msg.ID(), msg.RedeliveryCount())
			break
		}
	}()
	metrics := newRecorder()
	stop := d.startWorker(t, cfg, metrics, false)
	eventually(t, 25*time.Second, func() bool {
		must(t, d.game.DB.QueryRow("SELECT status FROM army_march WHERE id=?", r.MarchID).Scan(&state))
		return state == 2 && metrics.count("wake_duplicate") >= 1 && metrics.count("ack") >= 2
	})
	stop()
	must(t, d.game.DB.QueryRow("SELECT COUNT(*) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&count))
	if count != 1 {
		t.Fatal(count)
	}
	checkMarchStage(t, d, r.MarchID, 2)
	t.Logf("real unacknowledged delivery recovered, received=%d redelivered=%d duplicate=%d ACK=%d", metrics.count("received"), metrics.count("redelivered"), metrics.count("wake_duplicate"), metrics.count("ack"))
}
