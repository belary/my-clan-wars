package baseline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"my-clan-wars/internal/testdb"
)

// Only the task-local standalone broker has the fixed admin endpoint below.
func TestD6LocalBroker(t *testing.T) {
	cfg := testdb.Pulsar(t)
	if cfg.PulsarURL != "pulsar://127.0.0.1:6650" {
		t.Skip("requires standalone loopback broker")
	}
	name := strings.TrimPrefix(cfg.PulsarTopic, "persistent://public/default/slg-test-")
	sub := "d6-" + name
	topic := "persistent://public/default/" + sub
	endpoint := "http://127.0.0.1:8080/admin/v2/persistent/public/default/" + sub
	admin := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer admin.CloseIdleConnections()
	// Create explicitly so we never remove a topic that already existed.
	req, err := http.NewRequest(http.MethodPut, endpoint, strings.NewReader("{}"))
	must(t, err)
	req.Header.Set("Content-Type", "application/json")
	res, err := admin.Do(req)
	must(t, err)
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatal("create topic", res.StatusCode)
	}
	defer func() {
		req, _ := http.NewRequest(http.MethodDelete, endpoint, nil)
		resp, e := admin.Do(req)
		if e != nil {
			t.Error(e)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != 204 {
			t.Error("remove test topic", resp.StatusCode)
		}
	}()
	var clients [2]pulsar.Client
	var consumers [2]pulsar.Consumer
	for i := range clients {
		clients[i], err = pulsar.NewClient(pulsar.ClientOptions{URL: cfg.PulsarURL, OperationTimeout: 5 * time.Second})
		must(t, err)
		defer clients[i].Close()
		consumers[i], err = clients[i].Subscribe(pulsar.ConsumerOptions{Topic: topic, SubscriptionName: sub, Type: pulsar.KeyShared})
		must(t, err)
		defer consumers[i].Close()
	}
	stats, err := admin.Get(endpoint + "/stats")
	must(t, err)
	defer stats.Body.Close()
	var body struct {
		Subscriptions map[string]struct{ Consumers []json.RawMessage }
	}
	must(t, json.NewDecoder(stats.Body).Decode(&body))
	if len(body.Subscriptions[sub].Consumers) != 2 {
		t.Fatal("expected two subscription members")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	due := time.Now().UTC().Add(2 * time.Second).Truncate(time.Millisecond)
	const n = 32
	for i, client := range clients {
		p, e := client.CreateProducer(pulsar.ProducerOptions{Topic: topic, DisableBatching: true})
		must(t, e)
		defer p.Close()
		for j := i; j < n; j += 2 {
			key := fmt.Sprintf("1:%d", j+1)
			_, e = p.Send(ctx, &pulsar.ProducerMessage{Key: key, Payload: []byte(key), DeliverAt: due})
			must(t, e)
		}
	}
	var counts [2]int
	seen := map[string]bool{}
	for len(seen) < n {
		var msg pulsar.Message
		i := 0
		select {
		case m := <-consumers[0].Chan():
			msg = m.Message
		case m := <-consumers[1].Chan():
			i = 1
			msg = m.Message
		case <-ctx.Done():
			t.Fatal("delivery timed out", counts)
		}
		if msg == nil || time.Now().Before(due) || msg.Key() != string(msg.Payload()) || seen[msg.Key()] {
			t.Fatal("invalid, early or duplicate delivery")
		}
		seen[msg.Key()] = true
		counts[i]++
		must(t, consumers[i].Ack(msg))
	}
	t.Log("local Key_Shared deliveries", counts)
	if counts[0] == 0 || counts[1] == 0 {
		t.Fatal("only one member received messages")
	}
}
