package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestBacklogACKReceiptFieldNames(t *testing.T) {
	var manifest backlogFailedManifest
	if e := json.Unmarshal([]byte(`{"checks":{"held_sequence":4,"acked_message_ids_before_second_crash":["id-1","id-2"]}}`), &manifest); e != nil || manifest.Checks.HeldSequence != 4 || len(manifest.Checks.AckedMessageIDsBeforeSecondCrash) != 2 {
		t.Fatal("persisted ACK evidence field names were not decoded")
	}
}

func TestBacklogEvidenceRejectsChangedMessage(t *testing.T) {
	due := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	body := []byte(`{"world_id":"2","city_id":"1","event_id":"1"}`)
	expected := backlogMessage{MessageID: "1:2:-1:-1", Key: "2:1", PayloadSHA256: fmt.Sprintf("%x", sha256.Sum256(body)), Group: "delayed", DeliverAt: due}
	if e := backlogMatch(expected, expected.MessageID, expected.Key, body, expected.Group, due); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		name, id, key, group string
		body                 []byte
		at                   time.Time
	}{
		{"id", "1:3:-1:-1", "2:1", "delayed", body, due},
		{"key", expected.MessageID, "2:2", "delayed", body, due},
		{"payload", expected.MessageID, "2:1", "delayed", []byte(`{}`), due},
		{"group", expected.MessageID, "2:1", "ready", body, due},
		{"early", expected.MessageID, "2:1", "delayed", body, due.Add(-time.Millisecond)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if backlogMatch(expected, tc.id, tc.key, tc.body, tc.group, tc.at) == nil {
				t.Fatal("invalid recovery evidence accepted")
			}
		})
	}
}
