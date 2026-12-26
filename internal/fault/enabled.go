//go:build d6fault

package fault

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"my-clan-wars/internal/health"
	"my-clan-wars/services"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type control struct {
	ctx         context.Context
	game        *services.GameService
	mu          sync.Mutex
	point, next string
	entered     bool
	release     chan struct{}
	counts      map[string]int64
	held        []*sql.Conn
	offset      atomic.Int64
	rollback    atomic.Bool
	calls       atomic.Int64
	noScan      atomic.Bool
	trace       []map[string]any
}

var active atomic.Pointer[control]

func TraceEnabled() bool { return active.Load() != nil }

func TraceDelivery(stage, id, key string, event int64, redelivery uint32) {
	c := active.Load()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.trace) >= 128 {
		c.trace = c.trace[1:]
	}
	c.trace = append(c.trace, map[string]any{"stage": stage, "message_id": id, "key": key, "event": event, "redelivery": redelivery, "utc": time.Now().UTC()})
}

func SkipScan() bool { c := active.Load(); return c != nil && c.noScan.Load() }
func (c *control) now() time.Time {
	if c.rollback.Load() {
		return time.Now().Add(-time.Duration(c.calls.Add(1)) * 3 * time.Second)
	}
	return time.Now().Add(time.Duration(c.offset.Load()) * time.Millisecond)
}
func (c *control) hit(point string) {
	c.mu.Lock()
	c.counts[point]++
	if c.point != point || c.entered {
		c.mu.Unlock()
		return
	}
	c.entered = true
	wait := c.release
	c.mu.Unlock()
	select {
	case <-wait:
	case <-c.ctx.Done():
	}
}
func (c *control) Count(name string)                     { c.hit(name) }
func (c *control) Duration(name string, _ time.Duration) { c.hit(name) }
func (c *control) Scanned(_ context.Context, _ *sql.Conn, ids []services.QueueID) {
	if len(ids) > 0 && ids[0].City > 0 {
		c.mu.Lock()
		c.counts["nonempty_city_page"]++
		c.mu.Unlock()
	}
}
func (c *control) releaseGate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.release != nil {
		old := c.release
		c.release = nil
		c.point = c.next
		c.next = ""
		c.entered = false
		if c.point != "" {
			c.release = make(chan struct{})
		}
		close(old)
	}
}
func (c *control) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	encode := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch r.URL.Path {
	case "/state":
		c.mu.Lock()
		counts := map[string]int64{}
		for k, v := range c.counts {
			counts[k] = v
		}
		trace := append([]map[string]any(nil), c.trace...)
		snapshot := map[string]any{"point": c.point, "entered": c.entered, "counts": counts, "trace": trace, "held": len(c.held), "offset_ms": c.offset.Load(), "rollback": c.rollback.Load(), "scan_disabled": c.noScan.Load(), "utc": time.Now().UTC(), "db_stats": c.game.DB.Stats()}
		c.mu.Unlock()
		encode(snapshot)
	case "/arm":
		var input struct{ Point, Next string }
		if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		allowed := map[string]bool{"training_garrison_written": true, "training_order_closed": true, "event_precommit": true, "event_committed": true, "publish_claim": true, "publish_confirmed": true, "completion_consumer": true, "city_before_invalidate": true, "city_invalidated": true, "gold_time_saved": true, "command_tx": true, "event_tx": true, "city_claimed": true, "city_before_publish": true}
		if !allowed[input.Point] || (input.Next != "" && !allowed[input.Next]) {
			w.WriteHeader(400)
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.point != "" {
			w.WriteHeader(409)
			return
		}
		c.point, c.next, c.entered = input.Point, input.Next, false
		c.release = make(chan struct{})
		encode(map[string]bool{"armed": true})
	case "/release":
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		c.releaseGate()
		encode(map[string]bool{"released": true})
	case "/clock":
		var input struct {
			OffsetMS int64
			Rollback bool
		}
		if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil || input.OffsetMS > 600000 || input.OffsetMS < -600000 {
			w.WriteHeader(400)
			return
		}
		c.offset.Store(input.OffsetMS)
		c.calls.Store(0)
		c.rollback.Store(input.Rollback)
		encode(map[string]bool{"updated": true})
	case "/scan":
		var input struct{ Disabled bool }
		if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		c.noScan.Store(input.Disabled)
		encode(map[string]bool{"updated": true})
	case "/pool-hold":
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.held) != 0 {
			w.WriteHeader(409)
			return
		}
		call, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		total := c.game.DB.Stats().MaxOpenConnections
		if total < 1 || total > 12 {
			w.WriteHeader(400)
			return
		}
		for i := 0; i < total; i++ {
			conn, e := c.game.DB.Conn(call)
			if e != nil {
				for _, v := range c.held {
					v.Close()
				}
				c.held = nil
				w.WriteHeader(503)
				return
			}
			c.held = append(c.held, conn)
		}
		encode(map[string]int{"held": len(c.held)})
	case "/pool-release":
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		c.mu.Lock()
		for _, conn := range c.held {
			conn.Close()
		}
		c.held = nil
		c.mu.Unlock()
		encode(map[string]bool{"released": true})
	case "/pool-probe":
		var input struct{ World, Player, City int64 }
		if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		start := time.Now()
		_, err := c.game.City(r.Context(), input.World, input.Player, input.City)
		encode(map[string]any{"deadline": errors.Is(err, context.DeadlineExceeded), "elapsed_ms": time.Since(start).Milliseconds()})
	case "/wake-probe":
		var input services.Wake
		if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		err := c.game.HandleWake(r.Context(), input)
		encode(map[string]any{"unavailable": errors.Is(err, services.ErrUnavailable), "clock_unavailable": errors.Is(err, services.ErrClock)})
	default:
		http.NotFound(w, r)
	}
}
func Attach(ctx context.Context, g *services.GameService, state *health.State) error {
	if os.Getenv("SLG_D6_FAULT_ENABLE") == "" && os.Getenv("SLG_D6_FAULT_ADDR") == "" {
		return nil
	}
	if os.Getenv("SLG_D6_FAULT_ENABLE") != "1" {
		return errors.New("test controls need explicit enable")
	}
	addr := os.Getenv("SLG_D6_FAULT_ADDR")
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("test controls require loopback")
	}
	var database string
	if err = g.DB.QueryRowContext(ctx, "SELECT DATABASE()").Scan(&database); err != nil || !strings.HasPrefix(database, "slg_test_") {
		return errors.New("test controls require isolated database")
	}
	token, err := os.ReadFile(os.Getenv("SLG_D6_FAULT_TOKEN_FILE"))
	if err != nil || len(strings.TrimSpace(string(token))) < 32 {
		return errors.New("test control key missing")
	}
	key := "Bearer " + strings.TrimSpace(string(token))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	c := &control{ctx: ctx, game: g, counts: map[string]int64{}}
	if state.Clock == nil {
		ln.Close()
		return errors.New("test clock unavailable")
	}
	state.Clock.Now = c.now
	g.Now = c.now
	g.Observer = c
	active.Store(c)
	server := &http.Server{ReadHeaderTimeout: time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 20 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte(key)) != 1 {
			http.NotFound(w, r)
			return
		}
		c.serve(w, r)
	})}
	go func() { _ = server.Serve(ln) }()
	go func() {
		<-ctx.Done()
		c.releaseGate()
		c.mu.Lock()
		for _, conn := range c.held {
			conn.Close()
		}
		c.held = nil
		c.mu.Unlock()
		server.Close()
	}()
	slog.Warn("D6 TEST BUILD control enabled", "address", addr)
	fmt.Println("D6 test instrumentation enabled only for isolated rehearsal")
	return nil
}
