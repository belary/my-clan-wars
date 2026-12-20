package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/services"
)

type backlogMessage struct {
	Sequence             int
	Group, MessageID     string
	SerializedID         []byte
	Key, PayloadSHA256   string
	DeliverAt, Published time.Time
}

type backlogDelivery struct {
	Phase, MessageID string
	Sequence         int
	At               time.Time
	RedeliveryCount  uint32
}

func executeBacklog(config, directory string) (ret error) {
	r, e := open(config)
	if e != nil {
		return e
	}
	defer r.db.Close()
	defer r.client.CloseIdleConnections()
	defer r.control.CloseIdleConnections()
	work := filepath.Dir(r.c.Prefix)
	directory, e = closureOwned(work, directory)
	if e != nil {
		return e
	}
	if _, e = os.Stat(filepath.Join(directory, "result.json")); !os.IsNotExist(e) {
		return fmt.Errorf("backlog result exists; preserve it and inspect before a new run")
	}
	var b backlogBroker
	if e = closureRead(filepath.Join(work, "broker.json"), &b); e != nil {
		return e
	}
	if b.MetadataURL != "zk:127.0.0.1:12181" || b.Port != 16650 || b.AdminPort != 18080 || !strings.HasPrefix(b.Topic, "persistent://public/default/d6-") || b.Subscription != "d6-"+strings.TrimPrefix(b.Topic, "persistent://public/default/d6-") {
		return fmt.Errorf("backlog target is not the owned persistent D6 broker")
	}
	for _, path := range []string{b.Directory, b.MetadataDirectory, b.Config} {
		if _, e = closureOwned(work, path); e != nil {
			return e
		}
	}
	identity, e := backlogIdentity(b)
	if e != nil {
		return e
	}
	before, e := backlogGet(b)
	if e != nil || before.Consumers != 2 || before.Backlog != 0 || before.Unacked != 0 {
		return fmt.Errorf("backlog baseline not empty with two owned consumers")
	}
	run := fmt.Sprintf("d6-backlog-%d", time.Now().UnixNano())
	checks := map[string]any{"preflight": before, "identity": identity}
	messages := []backlogMessage{}
	deliveries := []backlogDelivery{}
	result := map[string]any{"run": run, "started": time.Now().UTC(), "state": "running", "checks": checks, "scope": "same-host persistent broker and ZooKeeper process crashes; original topic/subscription", "scanning_used_to_prove_recovery": false, "new_business_orders": 0, "cleanup": "not performed"}
	persist := func() error {
		result["messages"], result["deliveries"] = messages, deliveries
		return save(filepath.Join(directory, "result.json"), result)
	}
	defer func() {
		result["finished"] = time.Now().UTC()
		result["state"] = "passed"
		if ret != nil {
			result["state"], result["error"] = "failed", ret.Error()
		}
		result["limits"] = []string{"no host power failure or independent physical machine tested", "no new pending business order; no new scan-compensation or natural-completion claim", "probe AckWithResponse is stronger than ordinary Worker default ACK mode", "original memory-broker history remains unrecoverable", "same subscription counters reset on restart; message IDs are the recovery evidence"}
		_ = persist()
		fmt.Println("Backlog recovery evidence", directory)
	}()
	if e = persist(); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	tx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return e
	}
	if e = closureMigrations(ctx, tx); e != nil {
		tx.Rollback()
		return e
	}
	beforeDigests, e := closureDigests(ctx, tx)
	if e != nil {
		tx.Rollback()
		return e
	}
	var pending int
	var wake services.Wake
	if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM world_event WHERE status<>1").Scan(&pending); e != nil || pending != 0 {
		tx.Rollback()
		return fmt.Errorf("pending business events exist; do not pause workers")
	}
	if e = tx.QueryRowContext(ctx, "SELECT world_id,city_id,id FROM world_event WHERE status=1 AND event_type=1 AND subject_type=1 AND city_id>0 ORDER BY id LIMIT 1").Scan(&wake.World, &wake.City, &wake.Event); e != nil {
		tx.Rollback()
		return e
	}
	tx.Rollback()
	if e = backlogHost("PauseWorkers", directory); e != nil {
		return e
	}
	paused, e := backlogWait(b, func(s backlogStats) bool { return s.Consumers == 0 && s.Backlog == 0 && s.Unacked == 0 }, 15*time.Second)
	if e != nil {
		return e
	}
	checks["workers_paused_empty_subscription"] = paused
	if e = persist(); e != nil {
		return e
	}
	newClient := func() (pulsar.Client, error) {
		return pulsar.NewClient(pulsar.ClientOptions{URL: "pulsar://" + b.Host + ":16650", OperationTimeout: 5 * time.Second, ConnectionTimeout: 5 * time.Second})
	}
	client, e := newClient()
	if e != nil {
		return e
	}
	defer func() { client.Close() }()
	producer, e := client.CreateProducer(pulsar.ProducerOptions{Topic: b.Topic, Name: run, DisableBatching: true, SendTimeout: 6 * time.Second})
	if e != nil {
		return e
	}
	payload, e := json.Marshal(wake)
	if e != nil {
		producer.Close()
		return e
	}
	due := time.Now().UTC().Add(180 * time.Second).Truncate(time.Millisecond)
	for sequence := 0; sequence < 12; sequence++ {
		group, at := "ready", time.Time{}
		if sequence >= 8 {
			group, at = "delayed", due
		}
		id, err := producer.Send(ctx, &pulsar.ProducerMessage{Key: wake.Key(), Payload: payload, DeliverAt: at, Properties: map[string]string{"d6_backlog_run": run, "sequence": strconv.Itoa(sequence), "group": group}})
		if err != nil {
			producer.Close()
			return err
		}
		messages = append(messages, backlogMessage{sequence, group, id.String(), id.Serialize(), wake.Key(), fmt.Sprintf("%x", sha256.Sum256(payload)), at, time.Now().UTC()})
		if e = persist(); e != nil {
			producer.Close()
			return e
		}
	}
	producer.Close()
	client.Close()
	queued, e := backlogWait(b, func(s backlogStats) bool { return s.Consumers == 0 && s.Backlog == 12 && s.Unacked == 0 }, 15*time.Second)
	if e != nil {
		return e
	}
	checks["queued_before_first_crash"] = queued
	restart := func(phase string) error {
		if err := persist(); err != nil {
			return err
		}
		if err := backlogHost("CrashBroker", directory); err != nil {
			return err
		}
		if err := backlogHost("StartBroker", directory); err != nil {
			return err
		}
		stats, err := backlogWait(b, func(s backlogStats) bool { return s.Consumers == 0 }, 100*time.Second)
		if err != nil {
			return err
		}
		if err = backlogCheckIdentity(work, identity); err != nil {
			return err
		}
		checks[phase+"_recovered_without_consumer"] = stats
		fmt.Println("PASS", phase, "same storage and subscription restored; backlog", stats.Backlog)
		return persist()
	}
	if e = restart("backlog"); e != nil {
		return e
	}
	if s := checks["backlog_recovered_without_consumer"].(backlogStats); s.Backlog != 12 || s.Unacked != 0 {
		return fmt.Errorf("persistent backlog count changed across first crash")
	}
	var consumer pulsar.Consumer
	subscribe := func() error {
		if s, err := backlogGet(b); err != nil || s.Consumers != 0 {
			return fmt.Errorf("subscription not exclusively available to recovery probe")
		}
		var err error
		client, err = newClient()
		if err != nil {
			return err
		}
		consumer, err = client.Subscribe(pulsar.ConsumerOptions{Topic: b.Topic, SubscriptionName: b.Subscription, Name: run + "-probe", Type: pulsar.KeyShared, SubscriptionMode: pulsar.Durable, ReceiverQueueSize: 1, AckWithResponse: true})
		if err != nil {
			return err
		}
		_, err = backlogWait(b, func(s backlogStats) bool { return s.Consumers == 1 && s.Type == "Key_Shared" }, 15*time.Second)
		return err
	}
	if e = subscribe(); e != nil {
		return e
	}
	defer func() {
		if consumer != nil {
			consumer.Close()
		}
	}()
	receive := func(phase string, timeout time.Duration) (pulsar.Message, int, error) {
		wait, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		msg, err := consumer.Receive(wait)
		if err != nil {
			return nil, -1, err
		}
		sequence, err := strconv.Atoi(msg.Properties()["sequence"])
		if err != nil || sequence < 0 || sequence >= len(messages) || msg.Properties()["d6_backlog_run"] != run {
			return msg, -1, fmt.Errorf("message outside the preserved probe manifest; do not ACK it")
		}
		if err = backlogMatch(messages[sequence], msg.ID().String(), msg.Key(), msg.Payload(), msg.Properties()["group"], time.Now()); err != nil {
			return msg, sequence, err
		}
		deliveries = append(deliveries, backlogDelivery{phase, msg.ID().String(), sequence, time.Now().UTC(), msg.RedeliveryCount()})
		return msg, sequence, persist()
	}
	seen := map[int]bool{}
	held := -1
	for i := 0; i < 8; i++ {
		msg, sequence, err := receive("ready_after_first_crash", 15*time.Second)
		if err != nil {
			return err
		}
		if sequence >= 8 || seen[sequence] {
			return fmt.Errorf("ready recovery set duplicated or reordered across delayed boundary")
		}
		seen[sequence] = true
		if held < 0 {
			held = sequence
		} else if err = consumer.Ack(msg); err != nil {
			return err
		}
	}
	unacked, e := backlogWait(b, func(s backlogStats) bool { return s.Consumers == 1 && s.Backlog == 5 && s.Unacked == 1 }, 15*time.Second)
	if e != nil {
		return e
	}
	checks["before_unacked_crash"] = unacked
	checks["held_sequence"] = held
	ackedBeforeSecondCrash := []string{}
	for _, message := range messages {
		if message.Sequence < 8 && message.Sequence != held {
			ackedBeforeSecondCrash = append(ackedBeforeSecondCrash, message.MessageID)
		}
	}
	checks["acked_message_ids_before_second_crash"] = ackedBeforeSecondCrash
	if time.Until(due) < 15*time.Second {
		return fmt.Errorf("delay observation window exhausted; keep timing unverified")
	}
	if e = backlogHost("CrashBroker", directory); e != nil {
		return e
	}
	consumer.Close()
	consumer = nil
	client.Close()
	if e = backlogHost("StartBroker", directory); e != nil {
		return e
	}
	recovered, e := backlogWait(b, func(s backlogStats) bool { return s.Consumers == 0 }, 100*time.Second)
	if e != nil || recovered.Backlog != 5 || recovered.Unacked != 0 {
		return fmt.Errorf("unacked/delayed persistent backlog not retained")
	}
	if e = backlogCheckIdentity(work, identity); e != nil {
		return e
	}
	checks["unacked_recovered_without_consumer"] = recovered
	if e = subscribe(); e != nil {
		return e
	}
	msg, sequence, e := receive("unacked_same_id_after_second_crash", 15*time.Second)
	if e != nil || sequence != held {
		return fmt.Errorf("previously unacked message did not return with same ID: %v", e)
	}
	if e = consumer.Ack(msg); e != nil {
		return e
	}
	checks["unacked_same_id_recovered"] = true
	fmt.Println("PASS unacked same message ID recovered; waiting for original delayed deadlines")
	for i := 0; i < 4; i++ {
		msg, sequence, err := receive("delayed_after_two_crashes", time.Until(due)+45*time.Second)
		if err != nil {
			return err
		}
		if sequence < 8 || seen[sequence] {
			return fmt.Errorf("ACKed message repeated or delayed message duplicated")
		}
		seen[sequence] = true
		if err = consumer.Ack(msg); err != nil {
			return err
		}
	}
	acked, e := backlogWait(b, func(s backlogStats) bool { return s.Backlog == 0 && s.Unacked == 0 && s.Delayed == 0 }, 15*time.Second)
	if e != nil {
		return e
	}
	checks["all_twelve_acked_before_third_crash"] = acked
	consumer.Close()
	consumer = nil
	client.Close()
	if _, e = backlogWait(b, func(s backlogStats) bool { return s.Consumers == 0 }, 15*time.Second); e != nil {
		return e
	}
	if e = restart("acked_cursor"); e != nil {
		return e
	}
	if s := checks["acked_cursor_recovered_without_consumer"].(backlogStats); s.Backlog != 0 || s.Unacked != 0 {
		return fmt.Errorf("ACKed cursor did not survive third crash")
	}
	if e = subscribe(); e != nil {
		return e
	}
	_, _, e = receive("empty_after_acked_cursor_restart", 3*time.Second)
	if !errors.Is(e, context.DeadlineExceeded) {
		return fmt.Errorf("unexpected delivery after durable ACK cursor recovery: %v", e)
	}
	consumer.Close()
	consumer = nil
	client.Close()
	checks["acked_messages_not_redelivered_after_third_crash"] = true
	if e = backlogHost("ResumeWorkers", directory); e != nil {
		return e
	}
	start, e := backlogWait(b, func(s backlogStats) bool { return s.Consumers == 2 && s.Backlog == 0 && s.Unacked == 0 }, 30*time.Second)
	if e != nil {
		return e
	}
	checks["restored_two_workers"] = start
	if e = persist(); e != nil {
		return e
	}
	end := time.Now().Add(65 * time.Second)
	for time.Now().Before(end) {
		s, err := backlogGet(b)
		if err != nil || s.Consumers != 2 || s.Backlog != 0 || s.Unacked != 0 {
			return fmt.Errorf("post-recovery worker observation failed")
		}
		time.Sleep(time.Second)
	}
	checks["post_recovery_two_scan_periods"] = true
	afterTx, e := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return e
	}
	defer afterTx.Rollback()
	afterDigests, e := closureDigests(ctx, afterTx)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(beforeDigests, afterDigests) {
		return fmt.Errorf("original database rows changed during broker-only recovery")
	}
	checks["unchanged_original_database_tables"] = len(beforeDigests)
	if e = save(filepath.Join(directory, "table-digests.json"), beforeDigests); e != nil {
		return e
	}
	checks["published_unique_messages"] = len(messages)
	checks["delivery_observations"] = len(deliveries)
	checks["no_early_delayed_delivery"] = true
	checks["same_message_ids_payloads_and_keys"] = true
	checks["workers_stopped_during_all_message_recovery"] = true
	fmt.Println("PASS 12 persisted messages, same-ID unacked recovery, delay deadlines and ACK cursor; original database unchanged")
	return nil
}

func backlogMatch(expected backlogMessage, id, key string, payload []byte, group string, at time.Time) error {
	if id != expected.MessageID || key != expected.Key || fmt.Sprintf("%x", sha256.Sum256(payload)) != expected.PayloadSHA256 || group != expected.Group {
		return fmt.Errorf("recovered message ID, payload, key or group mismatch")
	}
	if !expected.DeliverAt.IsZero() && at.Before(expected.DeliverAt) {
		return fmt.Errorf("delayed message delivered before its original deadline")
	}
	return nil
}
