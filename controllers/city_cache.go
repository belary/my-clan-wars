package controllers

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"my-clan-wars/internal/health"
	"my-clan-wars/internal/identity"
	"my-clan-wars/responses"
	"my-clan-wars/services"
)

// CityBoundary sits outside the normal readiness/database boundary. Only an
// exact city GET can hit. Every fallback re-enters the full protected API.
func CityBoundary(next http.Handler, s *services.GameService, path string, clock *health.CityClock, fast bool, limit int, timeout time.Duration) (http.Handler, error) {
	reg, err := identity.Open(path)
	if err != nil {
		return nil, err
	}
	b := s.CityCache.Binding()
	clock.State.IdentityReady = func() bool { return reg.Matches(b.Identity) }
	if !clock.State.IdentityReady() {
		return nil, services.ErrCacheGuard
	}
	prefix := "/api/v1/worlds/" + strconv.FormatInt(b.World, 10) + "/cities/"
	limit = max(1, limit)
	// Bound cold traffic separately so recovery leaves room for writes.
	origins := make(chan struct{}, max(1, limit/2))
	engine := gin.New()
	engine.Use(gin.Recovery())
	engine.GET("/api/v1/worlds/:world/cities/:city", func(c *gin.Context) {
		var expires int64
		auth := requirePlayer(func(_ context.Context, token string) (int64, error) {
			uid, exp, e := reg.Frozen(token, b.Identity)
			expires = exp
			return uid, e
		}, false)
		auth(c)
		if c.IsAborted() {
			return
		}
		id, ok := id(c, "city")
		if !ok {
			return
		}
		req := c.Request
		if at, valid := clock.Window(expires); valid != nil {
			out, hit, miss := s.CachedCity(req.Context(), playerID(c), id, at)
			if hit && fast && valid() && req.Context().Err() == nil {
				respond(c, out, nil)
				return
			}
			if miss {
				req = req.WithContext(services.OnCityMiss(req.Context()))
			}
		}
		select {
		case origins <- struct{}{}:
			defer func() { <-origins }()
			next.ServeHTTP(c.Writer, req)
		default:
			responses.FailCode(c, 503, "database busy", "database_busy", true)
		}
	})
	limited := DatabaseBoundary(engine, limit, timeout)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tail, ok := strings.CutPrefix(r.URL.Path, prefix)
		if r.Method != http.MethodGet || !ok || tail == "" || strings.Contains(tail, "/") {
			next.ServeHTTP(w, r)
			return
		}
		limited.ServeHTTP(w, r)
	}), nil
}
