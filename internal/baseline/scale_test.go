package baseline

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/config"
	"my-clan-wars/internal/testdb"
	"my-clan-wars/services"
)

func (d *dataset) notify(t *testing.T, cfg config.Config) func(services.Wake) {
	client, err := pulsar.NewClient(pulsar.ClientOptions{URL: cfg.PulsarURL, OperationTimeout: 5 * time.Second})
	must(t, err)
	t.Cleanup(client.Close)
	p, err := client.CreateProducer(pulsar.ProducerOptions{Topic: cfg.PulsarTopic, DisableBatching: true, SendTimeout: 5 * time.Second})
	must(t, err)
	t.Cleanup(p.Close)
	return func(w services.Wake) {
		body, err := json.Marshal(w)
		must(t, err)
		_, err = p.Send(t.Context(), &pulsar.ProducerMessage{Key: w.Key(), Payload: body})
		must(t, err)
	}
}

func (d *dataset) wake(t *testing.T, i int) services.Wake {
	var w services.Wake
	must(t, d.game.DB.QueryRow("SELECT world_id,city_id,id FROM world_event WHERE subject_id=? AND world_id=?", d.cities[i].order.ID, d.world).Scan(&w.World, &w.City, &w.Event))
	return w
}

func TestBrokerScale(t *testing.T) {
	for _, n := range []int{1, 4} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			cfg := testdb.Pulsar(t)
			const size = 32
			r := newRecorder()
			d := newDataset(t, size, time.Now().UTC().Add(-180*time.Second).Truncate(time.Second))
			var stops []func()
			for i := range n {
				stops = append(stops, d.startWorker(t, cfg, r, false))
				eventually(t, 10*time.Second, func() bool { return r.count("broker_connected") == int64(i+1) })
			}
			send := d.notify(t, cfg)
			due := time.Now().UTC().Truncate(time.Second).Add(6 * time.Second)
			d.game.Now = func() time.Time { return due.Add(-150 * time.Second) }
			d.buildBurst(t, r)
			d.game.Now = time.Now
			eventually(t, 4*time.Second, func() bool { return d.published(t) == size })
			if !time.Now().Before(due) || d.completed(t) != 0 {
				t.Fatal("not published before due")
			}
			eventually(t, 18*time.Second, func() bool { return r.count("ack") >= size })
			if d.completed(t) != size {
				t.Fatal("incomplete delayed deliveries")
			}
			d.reconcile(t)
			// A delayed duplicate must be harmless after subscription reassignment.
			for _, stop := range stops[1:] {
				stop()
			}
			send(d.wake(t, 0))
			eventually(t, 10*time.Second, func() bool { return r.count("wake_duplicate") >= 1 })
			stops[0]()
			if len(r.times["completion_consumer"]) != size || r.count("scans") != 0 {
				t.Fatal("non-broker completion")
			}
			t.Logf("workers=%d published=%d window=%s received=%d duplicates=%d lag=%+v", n, r.count("publish_confirmed"), r.publishWindow, r.count("received"), r.count("wake_duplicate"), summarize(r.times["completion_consumer"]))
			d.reconcile(t)
		})
	}
}

func TestBrokerCompetition(t *testing.T) {
	for _, mode := range []string{"1", "4", "4-coordinated"} {
		t.Run(mode, func(t *testing.T) {
			cfg := testdb.Pulsar(t)
			n := 4
			if mode == "1" {
				n = 1
			}
			scanners := n
			if mode == "4-coordinated" {
				cfg.Redis = scanRedis(t)
				scanners = 1
			}
			const size = 16
			d := pending(t, size, time.Now())
			r := newRecorder()
			// A held city lock makes the same page visible to every instance.
			tx, err := d.game.DB.Begin()
			must(t, err)
			defer tx.Rollback()
			_, err = tx.Exec("UPDATE city SET id=id WHERE world_id=?", d.world)
			must(t, err)
			var stops []func()
			for range n {
				stops = append(stops, d.startWorker(t, cfg, r, true))
			}
			eventually(t, 10*time.Second, func() bool {
				return r.count("queues") >= int64(scanners*size) && r.count("broker_connected") == int64(n) && r.count("received") > 0 && d.published(t) == size && (!cfg.Redis.ScanEnabled || r.count("redis_lease_busy") == 3)
			})
			first := d.cities[0]
			command := make(chan error, 1)
			go func() {
				// Catch up before rejecting the invalid slot, without creating an extra order.
				_, err := d.game.Build(t.Context(), d.world, first.player, first.city, services.SiteCommand{Slot: 999, Code: "crop", TargetLevel: 1}, "competing-command")
				command <- err
			}()
			must(t, tx.Rollback())
			if err := <-command; !errors.Is(err, services.ErrInvalid) {
				t.Fatal(err)
			}
			eventually(t, 12*time.Second, func() bool { return r.count("ack") >= size && d.completed(t) == size })
			for _, stop := range stops {
				stop()
			}
			must(t, r.scanError)
			if r.count("queues") != int64(scanners*size) || r.count("repeated_queues") != int64((scanners-1)*size) {
				t.Fatal("discovery count mismatch")
			}
			t.Logf("workers=%d published=%d received=%d scanned=%d repeated=%d consumer=%d scan=%d", n, r.count("publish_confirmed"), r.count("received"), r.count("queues"), r.count("repeated_queues"), len(r.times["completion_consumer"]), len(r.times["completion_scan"]))
			d.reconcile(t)
		})
	}
}

func TestBrokerRedelivery(t *testing.T) {
	cfg := testdb.Pulsar(t)
	r := newRecorder()
	d := pendingAt(t, 8, func() time.Time { return time.Now().Add(8 * time.Second) })
	send := d.notify(t, cfg)
	var stops []func()
	for range 4 {
		stops = append(stops, d.startWorker(t, cfg, r, false))
	}
	eventually(t, 4*time.Second, func() bool { return r.count("broker_connected") == 4 && d.published(t) == 8 })
	first := d.wake(t, 0)
	if lead := time.Until(d.cities[0].order.FinishAt); lead <= 0 {
		t.Fatal("missed early delivery window", lead)
	} else {
		t.Log("early delivery lead", lead)
	}
	send(first)
	eventually(t, 2*time.Second, func() bool { return r.count("wake_early") > 0 })
	for _, stop := range stops[1:] {
		stop()
	}
	if d.completed(t) != 0 {
		t.Fatal("early completion during scale down")
	}
	eventually(t, 22*time.Second, func() bool { return d.completed(t) == 8 && r.count("ack") >= 9 && r.count("wake_duplicate") >= 1 })
	stops[0]()
	t.Logf("early=%d nacks=%d redelivered=%d duplicates=%d", r.count("wake_early"), r.count("nack"), r.count("redelivered"), r.count("wake_duplicate"))
	d.reconcile(t)
}

func TestBrokerReorder(t *testing.T) {
	cfg := testdb.Pulsar(t)
	d := pending(t, 1, time.Now().Add(-time.Hour))
	g := d.game
	s := d.cities[0]
	g.Now = func() time.Time { return s.order.FinishAt }
	must(t, g.Tick(t.Context()))
	d.reconcile(t)
	first := d.wake(t, 0)
	next, err := g.Build(t.Context(), d.world, s.player, s.city, services.SiteCommand{Slot: 5, Code: "clay", TargetLevel: 1}, "next")
	must(t, err)
	g.Now = time.Now
	var second services.Wake
	must(t, g.DB.QueryRow("SELECT world_id,city_id,id FROM world_event WHERE world_id=? AND subject_id=?", d.world, next.ID).Scan(&second.World, &second.City, &second.Event))
	_, err = g.DB.Exec("UPDATE world_event SET retry_after=UTC_TIMESTAMP(3)+INTERVAL 1 MINUTE WHERE id=?", second.Event)
	must(t, err)
	r := newRecorder()
	send := d.notify(t, cfg)
	stop := d.startWorker(t, cfg, r, false)
	eventually(t, 6*time.Second, func() bool { return r.count("wake_blocked") > 0 })
	// Deliver the old notification after the second. The second is still due.
	_, err = g.DB.Exec("UPDATE world_event SET retry_after=NULL WHERE id=?", second.Event)
	must(t, err)
	send(first)
	eventually(t, time.Second, func() bool { return r.count("wake_duplicate") > 0 })
	if d.completed(t) != 1 {
		t.Fatal("duplicate advanced the next order")
	}
	send(second)
	eventually(t, 6*time.Second, func() bool { return d.completed(t) == 2 && r.count("ack") >= 2 })
	stop()
	g.Now = func() time.Time { return next.FinishAt }
	city, err := g.City(t.Context(), d.world, s.player, s.city)
	must(t, err)
	page, err := g.History(t.Context(), d.world, s.player, s.city, 0, 20)
	must(t, err)
	if len(page.Items) != 2 || city.ActiveOrder != nil || city.Economy.Rate.Crop != 16000000 || city.Economy.Balance.Crop != 681683333 {
		t.Fatal("incorrect post-completion state", city.Economy)
	}
}
