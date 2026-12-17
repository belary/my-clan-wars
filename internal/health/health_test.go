package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthStates(t *testing.T) {
	s := &State{Probe: func(context.Context) error { return nil }, BrokerEnabled: true, Token: "test-control-token-at-least-24"}
	check := func(path string, status int, contains string) {
		t.Helper()
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	check("/livez", 200, "true")
	check("/status", 200, "degraded")
	s.Broker.Store(true)
	check("/readyz", 200, "ready")
	s.BrokerProbe = func(context.Context) bool { return false }
	check("/status", 200, "degraded")
	s.Probe = func(context.Context) error { return errors.New("read only or incompatible") }
	check("/readyz", 503, "unready")
	check("/livez", 200, "true")
	s.Probe = func(context.Context) error { return nil }
	calls := 0
	s.Stop = func() { calls++ }
	for _, remote := range []string{"192.0.2.1:80", "127.0.0.1:80"} {
		req := httptest.NewRequest("POST", "/internal/drain", nil)
		req.RemoteAddr = remote
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != 404 {
			t.Fatal(w.Code)
		}
		req.Header.Set("Authorization", "Bearer "+s.Token)
		w = httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if remote == "127.0.0.1:80" && w.Code != 202 {
			t.Fatal(w.Code)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	check("/readyz", 503, "draining")
	w := httptest.NewRecorder()
	s.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("admitted after drain") })).ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/worlds/1/gold", nil))
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}
