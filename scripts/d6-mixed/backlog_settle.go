package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
)

type backlogFailedManifest struct {
	Run, State string
	Messages   []backlogMessage
	Deliveries []backlogDelivery
	Checks     struct {
		Identity                         map[string]any `json:"identity"`
		HeldSequence                     int            `json:"held_sequence"`
		AckedMessageIDsBeforeSecondCrash []string       `json:"acked_message_ids_before_second_crash"`
	}
}

// Preserve immediate-crash failures; derive replay counts from raw IDs.
func settleBacklogManifest(path string) error {
	repo, e := os.Getwd()
	if e != nil {
		return e
	}
	work := filepath.Join(repo, ".local", "d6-vm")
	path, e = closureOwned(work, path)
	if e != nil {
		return e
	}
	directory := filepath.Dir(path)
	var original backlogFailedManifest
	if e = closureRead(path, &original); e != nil || original.State != "failed" || len(original.Messages) != 12 || len(original.Deliveries) != 8 || len(original.Checks.AckedMessageIDsBeforeSecondCrash) != 7 {
		return fmt.Errorf("requires preserved failed individual-ACK test")
	}
	var recovered struct {
		DeliveryObservations     []backlogDelivery `json:"delivery_observations"`
		AfterAllACKsThirdRestart backlogStats      `json:"after_all_ACKs_third_restart"`
	}
	if e = closureRead(filepath.Join(directory, "recorded-message-recovery.json"), &recovered); e != nil || len(recovered.DeliveryObservations) != 12 || recovered.AfterAllACKsThirdRestart.Backlog != 3 {
		return fmt.Errorf("requires intact twelve-ID recovery and recorded three-message cursor replay")
	}
	ids := map[string]bool{}
	sequences := map[int]bool{}
	delayed := 0
	for _, observation := range recovered.DeliveryObservations {
		if observation.Sequence < 0 || observation.Sequence >= 12 || sequences[observation.Sequence] || observation.MessageID != original.Messages[observation.Sequence].MessageID {
			return fmt.Errorf("raw recovery IDs incomplete or duplicated")
		}
		sequences[observation.Sequence], ids[observation.MessageID] = true, true
		message := original.Messages[observation.Sequence]
		if message.Group == "delayed" {
			if observation.At.Before(message.DeliverAt) {
				return fmt.Errorf("recorded delayed delivery was early")
			}
			delayed++
		}
	}
	replays := 0
	for _, id := range original.Checks.AckedMessageIDsBeforeSecondCrash {
		if ids[id] {
			replays++
		}
	}
	if replays != 7 || delayed != 4 || !sequences[original.Checks.HeldSequence] {
		return fmt.Errorf("unacked recovery or seven-ACK replay evidence missing")
	}
	var b backlogBroker
	if e = closureRead(filepath.Join(work, "broker.json"), &b); e != nil {
		return e
	}
	if e = backlogCheckIdentity(work, original.Checks.Identity); e != nil {
		return e
	}
	stats, e := backlogGet(b)
	if e != nil || stats.Consumers != 0 || stats.Backlog != 3 || stats.Unacked != 0 {
		return fmt.Errorf("expected three retained probe messages, no other consumer")
	}
	result := map[string]any{"run": original.Run, "started": time.Now().UTC(), "state": "running", "recovered_unique_original_IDs": 12, "unacked_same_ID_recovered": true, "delayed_messages_not_early": delayed, "ACKed_before_second_crash_redelivered": replays, "immediate_all_ACK_cursor_replay_count": 3, "immediate_ACK_no_redelivery_condition": "failed", "raw_driver_results_rewritten": false, "derived_counter_note": "missing JSON tags in earlier derived ACK list corrected here from preserved raw delivery IDs", "republished": false, "subscription_reset": false}
	write := func() error { return save(filepath.Join(directory, "verified-settled-recovery.json"), result) }
	if e = write(); e != nil {
		return e
	}
	client, e := pulsar.NewClient(pulsar.ClientOptions{URL: "pulsar://" + b.Host + ":16650", OperationTimeout: 5 * time.Second, ConnectionTimeout: 5 * time.Second})
	if e != nil {
		return e
	}
	defer client.Close()
	consumer, e := client.Subscribe(pulsar.ConsumerOptions{Topic: b.Topic, SubscriptionName: b.Subscription, Name: original.Run + "-settled-cursor", Type: pulsar.KeyShared, ReceiverQueueSize: 1, AckWithResponse: true})
	if e != nil {
		return e
	}
	defer consumer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	lastIDs := []string{}
	for i := 0; i < 3; i++ {
		msg, err := consumer.Receive(ctx)
		if err != nil {
			return err
		}
		sequence, err := strconv.Atoi(msg.Properties()["sequence"])
		if err != nil || sequence < 0 || sequence >= 12 || msg.Properties()["d6_backlog_run"] != original.Run {
			return fmt.Errorf("unexpected retained message, not ACKed")
		}
		if err = backlogMatch(original.Messages[sequence], msg.ID().String(), msg.Key(), msg.Payload(), msg.Properties()["group"], time.Now()); err != nil {
			return err
		}
		if err = consumer.Ack(msg); err != nil {
			return err
		}
		lastIDs = append(lastIDs, msg.ID().String())
	}
	result["three_remaining_original_IDs_ACKed"] = lastIDs
	if _, e = backlogWait(b, func(s backlogStats) bool { return s.Backlog == 0 && s.Unacked == 0 }, 15*time.Second); e != nil {
		return e
	}
	result["stable_interval_started"] = time.Now().UTC()
	for i := 0; i < 15; i++ {
		s, err := backlogGet(b)
		if err != nil || s.Backlog != 0 || s.Unacked != 0 {
			return fmt.Errorf("cursor did not remain stable before crash")
		}
		time.Sleep(time.Second)
	}
	result["stable_interval_finished"] = time.Now().UTC()
	if e = write(); e != nil {
		return e
	}
	// Leave the consumer connected until the crash, without graceful-close flushing.
	if e = backlogHost("CrashBroker", directory); e != nil {
		return e
	}
	consumer.Close()
	client.Close()
	if e = backlogHost("StartBroker", directory); e != nil {
		return e
	}
	current, e := backlogWait(b, func(s backlogStats) bool { return s.Consumers == 0 }, 100*time.Second)
	if e != nil {
		return e
	}
	result["after_stable_cursor_restart"] = current
	if e = write(); e != nil {
		return e
	}
	if e = backlogCheckIdentity(work, original.Checks.Identity); e != nil {
		return e
	}
	if current.Backlog != 0 || current.Unacked != 0 {
		return fmt.Errorf("even settled ACK cursor replayed; keep boundary unverified")
	}
	checkClient, e := pulsar.NewClient(pulsar.ClientOptions{URL: "pulsar://" + b.Host + ":16650", OperationTimeout: 5 * time.Second})
	if e != nil {
		return e
	}
	defer checkClient.Close()
	checkConsumer, e := checkClient.Subscribe(pulsar.ConsumerOptions{Topic: b.Topic, SubscriptionName: b.Subscription, Name: original.Run + "-empty-check", Type: pulsar.KeyShared, ReceiverQueueSize: 1, AckWithResponse: true})
	if e != nil {
		return e
	}
	defer checkConsumer.Close()
	wait, stop := context.WithTimeout(ctx, 3*time.Second)
	_, e = checkConsumer.Receive(wait)
	stop()
	if e != context.DeadlineExceeded {
		return fmt.Errorf("unexpected message after settled cursor recovery")
	}
	result["state"], result["finished"] = "passed_with_limits", time.Now().UTC()
	result["settled_cursor_zero_repeat_observation_seconds"] = 3
	result["scanning_used"] = false
	if e = write(); e != nil {
		return e
	}
	fmt.Println("PASS all original IDs recovered, seven+three immediate ACK replays recorded; 15-second stable cursor survived crash")
	return nil
}
