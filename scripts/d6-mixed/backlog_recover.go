package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
)

// Recover a failed driver's already-published probes by exact ID, never republish.
func recoverBacklogManifest(path string) error {
	repo, e := os.Getwd()
	if e != nil {
		return e
	}
	work := filepath.Join(repo, ".local", "d6-vm")
	path, e = closureOwned(work, path)
	if e != nil {
		return e
	}
	var previous struct {
		Run, State string
		Messages   []backlogMessage
		Deliveries []backlogDelivery
		Checks     struct {
			Identity                         map[string]any `json:"identity"`
			HeldSequence                     int            `json:"held_sequence"`
			AckedMessageIDsBeforeSecondCrash []string       `json:"acked_message_ids_before_second_crash"`
		}
	}
	if e = closureRead(path, &previous); e != nil || previous.State != "failed" || len(previous.Messages) != 12 || (len(previous.Deliveries) != 0 && len(previous.Deliveries) != 8) {
		return fmt.Errorf("requires failed 12-message probe manifest before recovery or after the seven individual ACKs")
	}
	var b backlogBroker
	if e = closureRead(filepath.Join(work, "broker.json"), &b); e != nil {
		return e
	}
	if e = backlogCheckIdentity(work, previous.Checks.Identity); e != nil {
		return e
	}
	stats, e := backlogGet(b)
	if e != nil || stats.Consumers != 0 || stats.Backlog != 12 || stats.Unacked != 0 {
		return fmt.Errorf("recorded backlog is not intact and exclusively available")
	}
	client, e := pulsar.NewClient(pulsar.ClientOptions{URL: "pulsar://" + b.Host + ":16650", OperationTimeout: 5 * time.Second, ConnectionTimeout: 5 * time.Second})
	if e != nil {
		return e
	}
	defer client.Close()
	consumer, e := client.Subscribe(pulsar.ConsumerOptions{Topic: b.Topic, SubscriptionName: b.Subscription, Name: previous.Run + "-recorded-recovery", Type: pulsar.KeyShared, ReceiverQueueSize: 1, AckWithResponse: true})
	if e != nil {
		return e
	}
	defer consumer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	seen := map[int]bool{}
	observations := []backlogDelivery{}
	ackedBefore := map[string]bool{}
	for _, id := range previous.Checks.AckedMessageIDsBeforeSecondCrash {
		ackedBefore[id] = true
	}
	ackReplays := []string{}
	result := map[string]any{"run": previous.Run, "republished": false, "subscription_reset": false, "initial_driver_state": "failed", "recovered_backlog_before_consumer": stats, "delivery_observations": &observations, "previously_ACKed_message_IDs_seen_again": &ackReplays, "unacked_and_ack_cursor_cases": "not exercised in initial round"}
	write := func() error { return save(filepath.Join(filepath.Dir(path), "recorded-message-recovery.json"), result) }
	for len(seen) < 12 {
		msg, err := consumer.Receive(ctx)
		if err != nil {
			return err
		}
		sequence, err := strconv.Atoi(msg.Properties()["sequence"])
		if err != nil || sequence < 0 || sequence >= len(previous.Messages) || seen[sequence] || msg.Properties()["d6_backlog_run"] != previous.Run {
			return fmt.Errorf("unexpected message; do not ACK or reset subscription")
		}
		if err = backlogMatch(previous.Messages[sequence], msg.ID().String(), msg.Key(), msg.Payload(), msg.Properties()["group"], time.Now()); err != nil {
			return err
		}
		observations = append(observations, backlogDelivery{"recorded_recovery_after_driver_failure", msg.ID().String(), sequence, time.Now().UTC(), msg.RedeliveryCount()})
		if ackedBefore[msg.ID().String()] {
			ackReplays = append(ackReplays, msg.ID().String())
		}
		if err = consumer.Ack(msg); err != nil {
			return err
		}
		seen[sequence] = true
		if err = write(); err != nil {
			return err
		}
	}
	if _, e = backlogWait(b, func(s backlogStats) bool { return s.Backlog == 0 && s.Unacked == 0 }, 15*time.Second); e != nil {
		return e
	}
	if len(previous.Deliveries) == 8 {
		result["unacked_and_ack_cursor_cases"] = "observed after original crash; prior ACK replay limitation retained"
		result["same_ID_unacked_recovered"] = seen[previous.Checks.HeldSequence]
		result["seven_individual_ACKs_were_not_durable_across_the_crash"] = len(ackReplays) == 7
		sort.Strings(ackReplays)
		if e = write(); e != nil {
			return e
		}
		consumer.Close()
		client.Close()
		if _, e = backlogWait(b, func(s backlogStats) bool { return s.Consumers == 0 }, 15*time.Second); e != nil {
			return e
		}
		if e = backlogHost("CrashBroker", filepath.Dir(path)); e != nil {
			return e
		}
		if e = backlogHost("StartBroker", filepath.Dir(path)); e != nil {
			return e
		}
		cursor, err := backlogWait(b, func(s backlogStats) bool { return s.Consumers == 0 }, 100*time.Second)
		if err != nil {
			return err
		}
		if e = backlogCheckIdentity(work, previous.Checks.Identity); e != nil {
			return e
		}
		result["after_all_ACKs_third_restart"] = cursor
		if e = write(); e != nil {
			return e
		}
		if cursor.Backlog != 0 || cursor.Unacked != 0 {
			return fmt.Errorf("all-ACKed cursor did not persist; messages retained, inspect without resetting")
		}
		client, err = pulsar.NewClient(pulsar.ClientOptions{URL: "pulsar://" + b.Host + ":16650", OperationTimeout: 5 * time.Second, ConnectionTimeout: 5 * time.Second})
		if err != nil {
			return err
		}
		defer client.Close()
		consumer, err = client.Subscribe(pulsar.ConsumerOptions{Topic: b.Topic, SubscriptionName: b.Subscription, Name: previous.Run + "-cursor-check", Type: pulsar.KeyShared, ReceiverQueueSize: 1, AckWithResponse: true})
		if err != nil {
			return err
		}
		defer consumer.Close()
		wait, done := context.WithTimeout(ctx, 3*time.Second)
		_, err = consumer.Receive(wait)
		done()
		if err != context.DeadlineExceeded {
			return fmt.Errorf("unexpected delivery after all-ACKed cursor restoration")
		}
		result["all_ACKed_cursor_and_no_repeat_observation"] = true
	}
	result["finished"] = time.Now().UTC()
	result["state"] = "passed_with_limits"
	result["unique_message_IDs_recovered"] = len(seen)
	if e = write(); e != nil {
		return e
	}
	fmt.Println("PASS recorded recovery: all 12 original IDs matched and ACKed; no republishing or cursor reset")
	return nil
}
