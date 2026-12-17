package health

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

type State struct {
	Probe         func(context.Context) error
	Stop          func()
	Token         string
	Draining      atomic.Bool
	BrokerEnabled bool
	BrokerProbe   func(context.Context) bool
	Broker        atomic.Bool
	ScanFailed    atomic.Bool
}

func Database(db *sql.DB) func(context.Context) error {
	return func(ctx context.Context) error {
		var ro, super, count, max int
		err := db.QueryRowContext(ctx, "SELECT @@global.read_only,@@global.super_read_only,(SELECT COUNT(*) FROM schema_migration),(SELECT COALESCE(MAX(version),0) FROM schema_migration)").Scan(&ro, &super, &count, &max)
		if err != nil {
			return err
		}
		if ro != 0 || super != 0 || count != 8 || max != 8 {
			return context.Canceled
		}
		return nil
	}
}
func (s *State) Ready(ctx context.Context) bool {
	if s.Draining.Load() || s.ScanFailed.Load() {
		return false
	}
	call, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	return s.Probe == nil || s.Probe(call) == nil
}
func (s *State) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.Path {
	case "/livez":
		_ = json.NewEncoder(w).Encode(map[string]any{"live": true})
	case "/readyz", "/status":
		ready := s.Ready(r.Context())
		state := "ready"
		broker := s.Broker.Load()
		if s.BrokerEnabled && s.BrokerProbe != nil {
			broker = broker && s.BrokerProbe(r.Context())
		}
		if !ready {
			state = "unready"
		} else if s.BrokerEnabled && !broker {
			state = "degraded"
		}
		if s.Draining.Load() {
			state = "draining"
		}
		if !ready {
			w.WriteHeader(503)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ready": ready, "state": state})
	case "/internal/drain":
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if r.Method != "POST" || !net.ParseIP(host).IsLoopback() || s.Token == "" || len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.Token)) != 1 {
			w.WriteHeader(404)
			return
		}
		s.Draining.Store(true)
		w.WriteHeader(202)
		_ = json.NewEncoder(w).Encode(map[string]any{"state": "draining"})
		if s.Stop != nil {
			s.Stop()
		}
	default:
		http.NotFound(w, r)
	}
}
func (s *State) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/livez", "/readyz", "/status", "/internal/drain":
			s.ServeHTTP(w, r)
			return
		}
		if r.URL.Path != "/healthCheck" && !s.Ready(r.Context()) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"code":503,"error_code":"not_ready","msg":"service unavailable","retryable":true}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
