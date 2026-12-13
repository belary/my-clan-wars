package worker

import (
	"testing"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/config"
)

func TestWorkerContract(t *testing.T) {
	cfg := config.Config{PulsarURL: "pulsar://127.0.0.1:6650", PulsarTopic: "persistent://public/default/mist-city-event-v1", PulsarSubscription: config.DefaultSubscription}
	if err := cfg.ValidateWorker(); err != nil {
		t.Fatal(err)
	}
	c, p := options(cfg)
	if c.Type != pulsar.KeyShared || !p.DisableBatching || p.Topic != c.Topic || c.SubscriptionName != config.DefaultSubscription {
		t.Fatal("invalid protocol")
	}
	for _, url := range []string{"http://localhost:6650", "pulsar://localhost:0", "pulsar://localhost:70000", "pulsar://user@localhost", "pulsar://localhost/path"} {
		test := cfg
		test.PulsarURL = url
		if test.ValidateWorker() == nil {
			t.Fatal("invalid broker accepted", url)
		}
	}
	for _, bad := range []string{"", "a b", "../n", "x/y"} {
		test := cfg
		test.PulsarSubscription = bad
		if test.ValidateWorker() == nil {
			t.Fatal(bad)
		}
		test = cfg
		test.PulsarTopic = "persistent://public/default/" + bad
		if test.ValidateWorker() == nil {
			t.Fatal(bad)
		}
	}
	const valid = `{"world_id":"1","city_id":"101","event_id":"501"}`
	if w, err := decodeWake("1:101", []byte(valid)); err != nil || w.Event != 501 {
		t.Fatal(w, err)
	}
	if _, err := decodeWake("1:102", []byte(valid)); err == nil {
		t.Fatal("wrong key accepted")
	}
	for _, raw := range []string{"null", valid + valid, `{"world_id":"1","city_id":"101"}`, `{"world_id":"1","city_id":"101","event_id":501}`,
		`{"world_id":"1","city_id":"101","event_id":"501","event_id":"1"}`, `{"world_id":"1","city_id":"101","event_id":"0"}`,
		`{"world_id":"1","city_id":"101","event_id":"01"}`, `{"world_id":"1","city_id":"101","event_id":"1","amount":1}`} {
		if _, err := decodeWake("1:101", []byte(raw)); err == nil {
			t.Fatal(raw)
		}
	}
}
