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

	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/settings"
)

type State struct {
	Clock         *Clock
	Probe         func(context.Context) error
	IdentityReady func() bool
	Stop          func()
	Token         string
	Draining      atomic.Bool
	BrokerEnabled bool
	BrokerProbe   func(context.Context) bool
	Broker        atomic.Bool
	ScanFailed    atomic.Bool
	probeFailures atomic.Uint64
}

func Database(db *sql.DB) func(context.Context) error {
	return DatabaseWithClock(db, nil)
}
func DatabaseWithClock(db *sql.DB, c *Clock) func(context.Context) error {
	return func(ctx context.Context) error {
		var ref time.Time
		start := c.LocalNow()
		var ro, super, count, max int
		err := db.QueryRowContext(sqlstats.Stage(ctx, "ready"), "SELECT UTC_TIMESTAMP(6),@@global.read_only,@@global.super_read_only,(SELECT COUNT(*) FROM schema_migration),(SELECT COALESCE(MAX(version),0) FROM schema_migration)").Scan(&ref, &ro, &super, &count, &max)
		if c != nil && c.Check(start, ref, c.LocalNow()) != nil {
			return ErrClock
		}
		if err != nil {
			return err
		}
		if ro != 0 || super != 0 || count != settings.SchemaVersion || max != settings.SchemaVersion {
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
	if s.Probe != nil && s.Probe(call) != nil {
		s.probeFailures.Add(1)
		return false
	}
	return true
}
func (s *State) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch r.URL.Path {
	case "/livez":
		_ = json.NewEncoder(w).Encode(map[string]any{"live": true})
	case "/readyz", "/status":
		ready := s.Ready(r.Context()) && (s.IdentityReady == nil || s.IdentityReady())
		state := "ready"
		result := map[string]any{}
		if s.Clock != nil {
			n, b, blocked := s.Clock.Snapshot()
			result["node_vs_db"] = n
			if s.BrokerEnabled {
				result["broker_vs_db"] = b
				result["broker_clock_blocked"] = blocked
				if blocked {
					ready = false
				} else if b.State != "ok" {
					state = "degraded"
				}
			}
		}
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
		result["ready"], result["state"] = ready, state
		_ = json.NewEncoder(w).Encode(result)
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
			sqlstats.Reject(r.Context(), "not_ready")
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"code":503,"error_code":"not_ready","msg":"service unavailable","retryable":true}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
