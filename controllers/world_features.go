package controllers

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"my-clan-wars/responses"
	"my-clan-wars/services"
)

const briefRoute = "/api/v1/worlds/:world/brief"

func briefQuery(u *url.URL) (string, bool) {
	if u.ForceQuery {
		return "", false
	}
	if u.RawQuery == "" {
		return "", true
	}
	after, found := strings.CutPrefix(u.RawQuery, "after=")
	return after, found && len(after) > 0 && len(after) <= 512 && strings.IndexFunc(after, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) < 0
}

type briefSource interface {
	Brief(context.Context, int64, int64, string) (services.NoticePage, error)
}

func briefHandler(reader briefSource) gin.HandlerFunc {
	return func(c *gin.Context) {
		w, ok := id(c, "world")
		if !ok {
			return
		}
		after, valid := briefQuery(c.Request.URL)
		if strings.HasPrefix(c.Param("world"), "+") || !valid {
			responses.Fail(c, 400, "invalid query")
			return
		}
		page, err := reader.Brief(c.Request.Context(), w, playerID(c), after)
		switch {
		case errors.Is(err, services.ErrNoticeCursor):
			responses.FailCode(c, 400, "reset notice history", "notice_cursor_reset", false)
		case err != nil && !errors.Is(err, services.ErrForbidden) && !errors.Is(err, services.ErrUnavailable) && !errors.Is(err, services.ErrInvalid):
			responses.FailCode(c, 503, "database unavailable", "database_unavailable", true)
		default:
			respond(c, gin.H{"notices": page}, err)
		}
	}
}

func encyclopediaHandler(game *services.GameService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.RawQuery != "" || c.Request.URL.ForceQuery || strings.HasPrefix(c.Param("world"), "+") || strings.HasPrefix(c.Param("city"), "+") {
			responses.Fail(c, 400, "invalid query")
			return
		}
		world, ok := id(c, "world")
		if !ok {
			return
		}
		city, ok := id(c, "city")
		if !ok {
			return
		}
		book, err := game.Encyclopedia(c.Request.Context(), services.TrainingTarget{World: world, City: city, Player: playerID(c)})
		if err != nil && !errors.Is(err, services.ErrForbidden) && !errors.Is(err, services.ErrUnavailable) && !errors.Is(err, services.ErrInvalid) {
			responses.FailCode(c, 503, "database unavailable", "database_unavailable", true)
			return
		}
		respond(c, book, err)
	}
}
