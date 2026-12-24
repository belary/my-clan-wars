package baseline

import (
	"context"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

func TestMarchBrokerRecovery(t *testing.T) {
	gate := os.Getenv("SLG_MARCH_BROKER_GATE")
	if gate == "" {
		t.Skip("requires owned standalone broker restart coordination")
	}
	cfg := testdb.Pulsar(t)
	metrics := newRecorder()
	var stop func()
	d, r, wake := processMarchDatasetWith(t, func(d *dataset) {
		stop = d.startWorker(t, cfg, metrics, true)
		eventually(t, 10*time.Second, func() bool { return metrics.count("broker_connected") >= 1 })
		must(t, os.WriteFile(gate, []byte("ready"), 0600))
		eventually(t, 30*time.Second, func() bool {
			c, e := net.DialTimeout("tcp", strings.TrimPrefix(cfg.PulsarURL, "pulsar://"), 100*time.Millisecond)
			if e != nil {
				return true
			}
			c.Close()
			return false
		})
	})
	db := d.game.DB
	var state int
	eventually(t, 75*time.Second, func() bool {
		must(t, db.QueryRow("SELECT status FROM army_march WHERE id=?", r.MarchID).Scan(&state))
		return state == 2
	})
	must(t, os.WriteFile(gate, []byte("scan-complete"), 0600))
	// Port binding precedes namespace bootstrap. The owned driver signals only
	// after the replacement broker and public/default namespace are ready.
	eventually(t, 40*time.Second, func() bool {
		_, err := os.Stat(gate + ".restored")
		return err == nil
	})
	var ret services.Wake
	must(t, db.QueryRow("SELECT world_id,city_id,id FROM world_event WHERE event_type=4 AND subject_id=?", r.MarchID).Scan(&ret.World, &ret.City, &ret.Event))
	notify := d.notify(t, cfg)
	notify(ret)
	notify(wake)
	notify(ret)
	notify(wake)
	eventually(t, 15*time.Second, func() bool { return metrics.count("wake_duplicate") >= 4 })
	stop()
	var reports, home int
	must(t, db.QueryRow("SELECT COUNT(*) FROM battle_report WHERE march_id=?", r.MarchID).Scan(&reports))
	must(t, db.QueryRow("SELECT quantity FROM city_troop WHERE city_id=?", d.cities[0].city).Scan(&home))
	if reports != 1 || home != 2 {
		t.Fatal(reports, home)
	}
	t.Logf("broker offline scan completed; duplicate/old reverse-order wake=%d ack=%d", metrics.count("wake_duplicate"), metrics.count("ack"))
}

func TestMarchBrokerAckLoss(t *testing.T) {
	cfg := testdb.Pulsar(t)
	d, r, _ := processMarchDataset(t)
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
	t.Logf("real unacknowledged delivery recovered, duplicate=%d ACK=%d", metrics.count("wake_duplicate"), metrics.count("ack"))
}
