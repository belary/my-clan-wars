package entry

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThresholdsAndManual(t *testing.T) {
	var h Health
	h.Sample(true)
	h.Sample(true)
	if h.Included() {
		t.Fatal("admitted before third probe")
	}
	h.Sample(true)
	if !h.Included() {
		t.Fatal("not admitted")
	}
	h.Sample(false)
	if !h.Included() {
		t.Fatal("one failure removed")
	}
	h.Sample(false)
	if h.Included() {
		t.Fatal("two failures not removed")
	}
	h.Sample(true)
	h.Sample(true)
	h.Sample(true)
	h.Disabled = true
	for range 5 {
		h.Sample(true)
	}
	if h.Included() {
		t.Fatal("manual disable ignored")
	}
	h.Disabled = false
	if !h.Included() {
		t.Fatal("healthy node not restored")
	}
}
func TestConfigRollback(t *testing.T) {
	c := Config{Prefix: t.TempDir()}
	e := NewEngine(c)
	old := "previous live config"
	active := filepath.Join(c.Prefix, "nginx.conf")
	if err := os.WriteFile(active, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	e.Run = func(context.Context, ...string) error { calls++; return errors.New("syntax rejected") }
	if e.Apply(t.Context(), "bad config", false) == nil {
		t.Fatal("accepted")
	}
	b, _ := os.ReadFile(active)
	if string(b) != old || calls != 1 {
		t.Fatal("changed active config")
	}
	e.Run = func(context.Context, ...string) error { calls++; return nil }
	e.Verify = func(context.Context, string) error { return errors.New("generation absent") }
	c.VersionListen = "127.0.0.1:18444"
	c.Listen = "127.0.0.1:18443"
	if e.Apply(t.Context(), Render(c, nil, "test"), false) == nil {
		t.Fatal("unconfirmed reload accepted")
	}
	b, _ = os.ReadFile(active)
	if string(b) != old {
		t.Fatal("rollback did not preserve file")
	}
}
func TestNoReplayNoAffinityAndFailClosed(t *testing.T) {
	c := Config{Listen: "127.0.0.1:18443", VersionListen: "127.0.0.1:18444"}
	nodes := []Node{{"A", "127.0.0.1:18081"}, {"B", "172.20.178.134:18081"}}
	s := Render(c, nodes, "test")
	for _, want := range []string{"server 127.0.0.1:18081", "server 172.20.178.134:18081", "proxy_next_upstream off", "location / {return 404;}"} {
		if !strings.Contains(s, want) {
			t.Fatal(want)
		}
	}
	for _, bad := range []string{"ip_hash", "sticky", "$request_uri", "$http_authorization", "$request_body", "proxy_cache"} {
		if strings.Contains(s, bad) {
			t.Fatal("unsafe logging or affinity", bad)
		}
	}
	s = Render(c, nil, "empty")
	if !strings.Contains(s, "location /api/v1/ {return 503;}") || strings.Contains(s, "proxy_pass") {
		t.Fatal("zero ready nodes not closed")
	}
}
