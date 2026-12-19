package main

import (
	"my-clan-wars/internal/entry"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeRequiresReadinessAndIdentity(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ready string
		code  int
		ok    bool
	}{
		{"ready", "{\"ready\":true}", 200, true},
		{"unready", "{\"ready\":false}", 200, false},
		{"identity rejected", "{\"ready\":true}", 401, false},
		{"malformed", "not JSON", 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/readyz" {
					_, _ = w.Write([]byte(tc.ready))
					return
				}
				if r.Header.Get("Authorization") != "Bearer test-fixture" {
					t.Error("identity missing")
				}
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte("{\"code\":200}"))
			}))
			defer srv.Close()
			var f fixture
			f.World = 2
			f.Players = append(f.Players, struct {
				City  int64
				Token string
			}{1, "test-fixture"})
			if got := probe(t.Context(), entry.Config{}, entry.Node{Name: "A", Address: strings.TrimPrefix(srv.URL, "http://")}, f); got != tc.ok {
				t.Fatal(got)
			}
		})
	}
}
func TestLocalControlKeyPreserved(t *testing.T) {
	c := entry.Config{Prefix: t.TempDir()}
	a, e := controlKey(c, true)
	if e != nil {
		t.Fatal(e)
	}
	b, e := controlKey(c, false)
	if e != nil || a != b || len(a) != 64 {
		t.Fatal("control key changed")
	}
}
