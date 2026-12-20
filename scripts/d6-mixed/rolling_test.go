package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Regression for the actual 503 found when switching from only A to only B.
func TestRollingRoutingKeepsOneUpstream(t *testing.T) {
	var mu sync.Mutex
	disabled := map[string]bool{"A": false, "B": true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if req.URL.Path == "/control" {
			var change struct {
				Node     string
				Disabled bool
			}
			if json.NewDecoder(req.Body).Decode(&change) != nil {
				w.WriteHeader(400)
				return
			}
			disabled[change.Node] = change.Disabled
			if disabled["A"] && disabled["B"] {
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(204)
			return
		}
		route := ""
		for _, node := range []string{"A", "B"} {
			if !disabled[node] {
				route += node
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"applied": route, "confirmed": true})
	}))
	defer srv.Close()
	r := &runner{control: srv.Client()}
	r.c.ControlListen = strings.TrimPrefix(srv.URL, "http://")
	for _, node := range []string{"B", "A", "B", "A"} {
		if e := r.rollingRoute(node); e != nil {
			t.Fatalf("lost available upstream while switching to %s: %v", node, e)
		}
	}
}
