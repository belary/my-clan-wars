package baseline

import (
	"fmt"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

// An external owner restarts only its newly created standalone broker between
// the two gate files. No process ownership is inferred from a failed dial.
func TestTrainingBrokerRecovery(t *testing.T) {
	gate := os.Getenv("SLG_TRAINING_BROKER_GATE")
	if gate == "" {
		t.Skip("requires owned standalone broker restart coordination")
	}
	cfg := testdb.Pulsar(t)
	d := trainingDataset(t, 1)
	actor, ctx := d.cities[0], t.Context()
	metrics := newRecorder()
	stop := d.startWorker(t, cfg, metrics, true)
	eventually(t, 10*time.Second, func() bool { return metrics.count("broker_connected") >= 1 })
	must(t, os.WriteFile(gate, []byte("ready"), 0600))
	eventually(t, 30*time.Second, func() bool {
		conn, err := net.DialTimeout("tcp", strings.TrimPrefix(cfg.PulsarURL, "pulsar://"), 100*time.Millisecond)
		if err != nil {
			return true
		}
		conn.Close()
		return false
	})
	t.Log("owned broker stopped; training accepted while disconnected")
	target := services.TrainingTarget{World: d.world, Player: actor.player, City: actor.city}
	q, err := d.game.TrainingPreview(ctx, target, "obs_shield", 3)
	must(t, err)
	first, err := d.game.Train(ctx, target, services.TrainingCommand{Request: "broker-down", Code: "obs_shield", Quantity: 3, Version: q.Version})
	must(t, err)
	quantity := func() int64 {
		var n int64
		must(t, d.game.DB.QueryRow("SELECT COALESCE(SUM(quantity),0) FROM city_troop WHERE city_id=?", actor.city).Scan(&n))
		return n
	}
	eventually(t, 10*time.Second, func() bool { return quantity() == 3 })
	must(t, os.WriteFile(gate, []byte("scan-complete"), 0600))
	t.Log("scan completed training once while the broker was down")
	eventually(t, 40*time.Second, func() bool { return metrics.count("broker_connected") >= 2 })
	notify := d.notify(t, cfg)
	var event int64
	must(t, d.game.DB.QueryRow("SELECT id FROM world_event WHERE event_type=2 AND subject_id=?", first.Order.ID).Scan(&event))
	old := services.Wake{World: d.world, City: actor.city, Event: event}
	notify(old)
	notify(old)
	eventually(t, 10*time.Second, func() bool { return metrics.count("wake_duplicate") >= 2 })
	stop()

	q, err = d.game.TrainingPreview(ctx, target, "obs_shield", 1)
	must(t, err)
	next, err := d.game.Train(ctx, target, services.TrainingCommand{Request: "broker-restored", Code: "obs_shield", Quantity: 1, Version: q.Version})
	must(t, err)
	must(t, func() error {
		_, e := d.game.DB.Exec("UPDATE world_event SET publish_after=NULL WHERE subject_id=? AND event_type=2", next.Order.ID)
		return e
	}())
	eventually(t, 4*time.Second, func() bool { return !time.Now().Before(next.Order.Finish) })
	stop = d.startWorker(t, cfg, metrics, false)
	eventually(t, 10*time.Second, func() bool { return metrics.count("broker_connected") >= 3 })
	notify(old)
	notify(old)
	eventually(t, 8*time.Second, func() bool { return metrics.count("wake_duplicate") >= 4 })
	if quantity() != 3 {
		t.Fatal("old messages settled successor")
	}
	must(t, d.game.DB.QueryRow("SELECT id FROM world_event WHERE event_type=2 AND subject_id=?", next.Order.ID).Scan(&event))
	notify(services.Wake{World: d.world, City: actor.city, Event: event})
	notify(old)
	eventually(t, 10*time.Second, func() bool { return quantity() == 4 })
	stop()
	checkTrainingDetails(t, d, actor.city)
	t.Log(fmt.Sprintf("recovered quantity=%d duplicates=%d ACKs=%d", quantity(), metrics.count("wake_duplicate"), metrics.count("ack")))
}
