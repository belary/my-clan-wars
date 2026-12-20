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

func finishBacklogKnown(path string) error {
	repo, e := os.Getwd()
	if e != nil {
		return e
	}
	work := filepath.Join(repo, ".local", "d6-vm")
	path, e = closureOwned(work, path)
	if e != nil {
		return e
	}
	var original backlogFailedManifest
	if e = closureRead(path, &original); e != nil || original.State != "failed" || len(original.Messages) != 12 {
		return fmt.Errorf("requires preserved probe manifest")
	}
	var settled struct {
		AfterStableCursorRestart backlogStats `json:"after_stable_cursor_restart"`
	}
	if e = closureRead(filepath.Join(filepath.Dir(path), "verified-settled-recovery.json"), &settled); e != nil || settled.AfterStableCursorRestart.Backlog != 2 {
		return fmt.Errorf("two-message settled-cursor failure evidence missing")
	}
	var b backlogBroker
	if e = closureRead(filepath.Join(work, "broker.json"), &b); e != nil {
		return e
	}
	if e = backlogCheckIdentity(work, original.Checks.Identity); e != nil {
		return e
	}
	before, e := backlogGet(b)
	if e != nil || before.Consumers != 0 || before.Backlog != 2 || before.Unacked != 0 {
		return fmt.Errorf("remaining messages not exclusively available; preserve state")
	}
	client, e := pulsar.NewClient(pulsar.ClientOptions{URL: "pulsar://" + b.Host + ":16650", OperationTimeout: 5 * time.Second})
	if e != nil {
		return e
	}
	defer client.Close()
	consumer, e := client.Subscribe(pulsar.ConsumerOptions{Topic: b.Topic, SubscriptionName: b.Subscription, Name: original.Run + "-final-known-confirmation", Type: pulsar.KeyShared, ReceiverQueueSize: 1, AckWithResponse: true})
	if e != nil {
		return e
	}
	defer consumer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	confirmed := []backlogDelivery{}
	seen := map[int]bool{}
	for len(confirmed) < 2 {
		msg, err := consumer.Receive(ctx)
		if err != nil {
			return err
		}
		sequence, err := strconv.Atoi(msg.Properties()["sequence"])
		if err != nil || sequence < 0 || sequence >= 12 || seen[sequence] || msg.Properties()["d6_backlog_run"] != original.Run {
			return fmt.Errorf("unexpected message; no ACK or subscription reset")
		}
		if err = backlogMatch(original.Messages[sequence], msg.ID().String(), msg.Key(), msg.Payload(), msg.Properties()["group"], time.Now()); err != nil {
			return err
		}
		if err = consumer.Ack(msg); err != nil {
			return err
		}
		confirmed = append(confirmed, backlogDelivery{"final_known_ACK_replay", msg.ID().String(), sequence, time.Now().UTC(), msg.RedeliveryCount()})
		seen[sequence] = true
	}
	after, e := backlogWait(b, func(s backlogStats) bool { return s.Backlog == 0 && s.Unacked == 0 }, 10*time.Second)
	if e != nil {
		return e
	}
	if e = save(filepath.Join(filepath.Dir(path), "final-known-message-confirmation.json"), map[string]any{"state": "passed", "confirmed_known_original_IDs": confirmed, "before": before, "after": after, "republished": false, "subscription_reset": false, "additional_crash": false, "ACK_cursor_durability": "failed immediate and 15-second stable cases; no stronger guarantee inferred"}); e != nil {
		return e
	}
	fmt.Println("PASS final two original IDs matched and ACKed; ACK durability failures retained")
	return nil
}
