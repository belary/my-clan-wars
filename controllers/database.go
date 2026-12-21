package controllers

import (
	"context"
	"net/http"
	"time"

	"my-clan-wars/internal/sqlstats"
)

func DatabaseBoundary(next http.Handler, concurrency int, timeout time.Duration) http.Handler {
	slots := make(chan struct{}, concurrency)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		diagnostic := false
		switch r.URL.Path {
		case "/livez", "/readyz", "/status", "/internal/drain", "/healthCheck":
			diagnostic = true
		}
		if concurrency > 0 && !diagnostic {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				sqlstats.Reject(r.Context(), "database_busy")
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(503)
				_, _ = w.Write([]byte(`{"code":503,"msg":"database busy","error_code":"database_busy","retryable":true}`))
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
