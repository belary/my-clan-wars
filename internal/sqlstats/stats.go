// Package sqlstats measures HTTP SQL calls without recording SQL text, arguments or URLs.
package sqlstats

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

type requestKey struct{}
type stageKey struct{}

type Call struct {
	Stage  string
	Op     string
	Micros int64
	Failed bool
}

type Request struct {
	Route   string
	Reason  string
	Calls   []Call
	Selects int
	Micros  int64
}

// HTTP database work in this service is synchronous within each request.
func Start(ctx context.Context) (context.Context, *Request) {
	r := &Request{Route: "unmatched"}
	return context.WithValue(ctx, requestKey{}, r), r
}
func current(ctx context.Context) *Request {
	r, _ := ctx.Value(requestKey{}).(*Request)
	return r
}
func Route(ctx context.Context, route string) {
	if r := current(ctx); r != nil {
		r.Route = route
	}
}
func Reject(ctx context.Context, reason string) {
	if r := current(ctx); r != nil {
		r.Reason = reason
	}
}
func Stage(ctx context.Context, name string) context.Context {
	if current(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, stageKey{}, name)
}
func record(ctx context.Context, op string, start time.Time, err error) {
	r := current(ctx)
	if r == nil {
		return
	}
	stage, _ := ctx.Value(stageKey{}).(string)
	r.Calls = append(r.Calls, Call{stage, op, time.Since(start).Microseconds(), err != nil})
	if op == "SELECT" {
		r.Selects++
	}
}

type response struct {
	http.ResponseWriter
	status, bytes int
}

func (w *response) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *response) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}
func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func HTTP(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		ctx, stats := Start(r.Context())
		out := &response{ResponseWriter: w}
		next.ServeHTTP(out, r.WithContext(ctx))
		stats.Micros = time.Since(start).Microseconds()
		log.Info("http_sql", "method", r.Method, "route", stats.Route, "status", out.status, "reason", stats.Reason,
			"bytes", out.bytes, "elapsed_us", stats.Micros, "selects", stats.Selects, "statements", len(stats.Calls), "calls", stats.Calls)
	})
}

// WaitCount and WaitDuration are shared by all goroutines in the pool.
func Pool(ctx context.Context, db *sql.DB, log *slog.Logger) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	prev := db.Stats()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := db.Stats()
			log.Info("sql_pool", "in_use", now.InUse, "open", now.OpenConnections, "waits", now.WaitCount-prev.WaitCount, "wait_us", (now.WaitDuration - prev.WaitDuration).Microseconds())
			prev = now
		}
	}
}
