package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"my-clan-wars/forms"
	"my-clan-wars/responses"
	"my-clan-wars/services"
)

type Controller struct {
	Game *services.GameService
}

func routes(s *services.GameService, authenticate resolver, development bool) *gin.Engine {
	r := gin.New()
	if s.Observer != nil {
		r.Use(func(c *gin.Context) {
			start := time.Now()
			c.Next()
			s.Observer.Duration("http_"+c.Request.Method+" "+c.FullPath(), time.Since(start))
			if c.Writer.Status() >= 400 {
				s.Observer.Count("http_error")
			}
		})
	}
	r.Use(gin.Recovery())
	if development {
		mountPlay(r)
	}
	r.GET("/healthCheck", func(c *gin.Context) {
		if err := s.DB.PingContext(c.Request.Context()); err != nil {
			responses.FailCode(c, 503, "database unavailable", "database_unavailable", true)
			return
		}
		responses.Success(c, "ok")
	})
	ctl := Controller{Game: s}
	g := r.Group("/api/v1")
	g.Use(requirePlayer(authenticate, development))
	g.POST("/worlds/:world/join", ctl.Join)
	g.GET("/worlds/:world/gold", ctl.Gold)
	g.GET("/worlds/:world/cities/:city", ctl.City)
	g.GET("/worlds/:world/cities/:city/guide", ctl.Guide)
	g.POST("/worlds/:world/cities/:city/upgrades", ctl.Upgrade)
	g.POST("/worlds/:world/cities/:city/buildings", ctl.Build)
	return r
}

// Require exactly one JSON object, including when a second value follows a valid command.
func validBody(c *gin.Context, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && dec.Decode(new(any)) == io.EOF && binding.Validator.ValidateStruct(dst) == nil
}

func id(c *gin.Context, name string) (int64, bool) {
	v, e := strconv.ParseInt(c.Param(name), 10, 64)
	if e != nil || v <= 0 {
		responses.Fail(c, 400, "invalid "+name)
		return 0, false
	}
	return v, true
}

var gameErrors = []struct {
	cause     error
	status    int
	code      string
	retryable bool
}{
	{context.DeadlineExceeded, 503, "database_timeout", true},
	{context.Canceled, 503, "database_timeout", true},
	{services.ErrInvalid, 400, "invalid_request", false},
	{services.ErrForbidden, 403, "forbidden", false},
	{services.ErrConflict, 409, "request_id_conflict", false},
	{services.ErrFunds, 409, "insufficient_resources", false},
	{services.ErrClock, 503, "clock_unavailable", true},
	{services.ErrTime, 409, "clock_regression", true},
	{services.ErrPending, 409, "order_pending", false},
	{services.ErrUnavailable, 409, "world_unavailable", false},
	{services.ErrNameTaken, 409, "name_taken", false},
	{services.ErrSite, 409, "invalid_site", false},
	{services.ErrPrerequisite, 409, "missing_prerequisite", false},
	{services.ErrCrop, 409, "insufficient_crop", false},
	{services.ErrBlocked, 503, "queue_blocked", true},
	{services.ErrBacklog, 503, "queue_backlog", true},
}

func respond(c *gin.Context, result any, err error) {
	if err == nil {
		responses.Success(c, result)
		return
	}
	for _, e := range gameErrors {
		if errors.Is(err, e.cause) {
			responses.FailCode(c, e.status, e.cause.Error(), e.code, e.retryable)
			return
		}
	}
	slog.Error("game request failed", "error", err)
	responses.FailCode(c, 500, "internal error", "internal_error", true)
}

func (ctl Controller) Gold(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	out, err := ctl.Game.Gold(c.Request.Context(), w, playerID(c))
	respond(c, out, err)
}

func (ctl Controller) Join(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	var f forms.JoinForm
	if !validBody(c, &f) {
		responses.Fail(c, 400, "invalid join payload")
		return
	}
	join := ctl.Game.Join
	if f.MistOnly {
		join = ctl.Game.JoinMist
	}
	out, err := join(c.Request.Context(), w, playerID(c), f.FactionID, f.Name)
	respond(c, out, err)
}
func (ctl Controller) City(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	city, ok := id(c, "city")
	if !ok {
		return
	}
	out, err := ctl.Game.City(c.Request.Context(), w, playerID(c), city)
	respond(c, out, err)
}
func (ctl Controller) Build(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	city, ok := id(c, "city")
	if !ok {
		return
	}
	var f forms.BuildForm
	if !validBody(c, &f) {
		responses.Fail(c, 400, "invalid building payload")
		return
	}
	out, err := ctl.Game.Build(c.Request.Context(), w, playerID(c), city, services.SiteCommand{Slot: f.Slot, Code: f.Code, TargetLevel: f.TargetLevel}, f.RequestID)
	respond(c, out, err)
}

func (ctl Controller) Upgrade(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	city, ok := id(c, "city")
	if !ok {
		return
	}
	var f forms.UpgradeForm
	if !validBody(c, &f) {
		responses.Fail(c, 400, "invalid upgrade payload")
		return
	}
	out, err := ctl.Game.Upgrade(c.Request.Context(), w, playerID(c), city, f.BuildingID, f.RequestID)
	respond(c, out, err)
}
