package controllers

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"my-clan-wars/internal/identity"
	"my-clan-wars/internal/sqlstats"
	"my-clan-wars/responses"
	"my-clan-wars/services"
)

type resolver func(context.Context, string) (int64, error)
type playerKey struct{}

func playerID(c *gin.Context) int64 { return c.MustGet(playerKey{}).(int64) }

// InitController retains the single-player development API and local play page.
func InitController(s *services.GameService, token string, player int64) *gin.Engine {
	return routes(s, func(_ context.Context, supplied string) (int64, error) {
		if token == "" || subtle.ConstantTimeCompare([]byte(supplied), []byte(token)) != 1 {
			return 0, nil
		}
		return player, nil
	}, true)
}

func DeploymentAPI(s *services.GameService, path string) (*gin.Engine, error) {
	registry, err := identity.Open(path)
	if err != nil {
		return nil, err
	}
	return routes(s, func(ctx context.Context, token string) (int64, error) {
		if s.CityCache != nil {
			return registry.ResolveBound(ctx, s.DB, token, s.CityCache.Binding().Identity)
		}
		return registry.Resolve(ctx, s.DB, token)
	}, false), nil
}

func requirePlayer(resolve resolver, development bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		sqlstats.Route(c.Request.Context(), c.FullPath())
		c.Header("Cache-Control", "private, no-store")
		h := c.Request.Header
		values := h.Values("Authorization")
		var token string
		if len(values) == 1 {
			if value, ok := strings.CutPrefix(values[0], "Bearer "); ok {
				token = value
			}
		}
		if token == "" {
			responses.Fail(c, http.StatusUnauthorized, "invalid credentials")
			return
		}
		id, err := resolve(sqlstats.Stage(c.Request.Context(), "identity"), token)
		if err != nil {
			sqlstats.Reject(c.Request.Context(), "identity_unavailable")
			responses.FailCode(c, http.StatusServiceUnavailable, "identity unavailable", "identity_unavailable", true)
			return
		}
		if id <= 0 {
			responses.Fail(c, http.StatusUnauthorized, "invalid credentials")
			return
		}
		if !development && ((c.Request.URL.RawQuery != "" && c.FullPath() != historyRoute) || len(h.Values("X-Player-ID")) != 0 || len(h.Values("X-World-Player-ID")) != 0) {
			responses.Fail(c, http.StatusBadRequest, "unexpected query or identity header")
			return
		}
		c.Set(playerKey{}, id)
		c.Next()
	}
}
