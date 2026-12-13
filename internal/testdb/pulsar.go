package testdb

import (
	"crypto/rand"
	"fmt"
	"net"
	"net/url"
	"os"
	"testing"

	"my-clan-wars/config"
)

// Pulsar gives each test its own topic, including when two test binaries run concurrently.
func Pulsar(t *testing.T) config.Config {
	t.Helper()
	addr := os.Getenv("SLG_TEST_PULSAR_URL")
	if addr == "" {
		t.Skip("SLG_TEST_PULSAR_URL unset")
	}
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "pulsar" || !net.ParseIP(u.Hostname()).IsLoopback() || u.User != nil || u.Path != "" || u.Port() == "" || u.RawQuery != "" || u.Fragment != "" {
		t.Fatal("test broker must be a local Pulsar endpoint")
	}
	var id [16]byte
	rand.Read(id[:])
	return config.Config{PulsarURL: addr, PulsarSubscription: config.DefaultSubscription, PulsarTopic: fmt.Sprintf("persistent://public/default/slg-test-%x", id)}
}
