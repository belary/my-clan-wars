package controllers

import (
	"crypto/subtle"
	"errors"
	"github.com/gin-gonic/gin"
	"log/slog"
	"my-clan-wars/forms"
	"my-clan-wars/responses"
	"my-clan-wars/services"
	"net/http"
	"strconv"
	"time"
)

type Controller struct {
	Game     *services.GameService
	PlayerID int64
}

func InitController(s *services.GameService, token string, playerID int64) *gin.Engine {
	gin.EnableJsonDecoderDisallowUnknownFields()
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
	mountPlay(r)
	r.GET("/healthCheck", func(c *gin.Context) {
		if err := s.DB.PingContext(c.Request.Context()); err != nil {
			responses.FailCode(c, 503, "database unavailable", "database_unavailable", true)
			return
		}
		responses.Success(c, "ok")
	})
	ctl := Controller{Game: s, PlayerID: playerID}
	g := r.Group("/api/v1")
	g.Use(func(c *gin.Context) {
		if token == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("Authorization")), []byte("Bearer "+token)) != 1 {
			responses.Fail(c, 401, "invalid development token")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024)
		c.Next()
	})
	g.POST("/worlds/:world/join", ctl.Join)
	g.GET("/worlds/:world/gold", ctl.Gold)
	g.GET("/worlds/:world/cities/:city", ctl.City)
	g.GET("/worlds/:world/cities/:city/guide", ctl.Guide)
	g.POST("/worlds/:world/cities/:city/upgrades", ctl.Upgrade)
	g.POST("/worlds/:world/cities/:city/buildings", ctl.Build)
	return r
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
	{services.ErrInvalid, 400, "invalid_request", false},
	{services.ErrForbidden, 403, "forbidden", false},
	{services.ErrConflict, 409, "request_id_conflict", false},
	{services.ErrFunds, 409, "insufficient_resources", false},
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
	c.Header("Cache-Control", "private, no-store")
	out, err := ctl.Game.Gold(c.Request.Context(), w, ctl.PlayerID)
	respond(c, out, err)
}

func (ctl Controller) Join(c *gin.Context) {
	w, ok := id(c, "world")
	if !ok {
		return
	}
	var f forms.JoinForm
	if c.ShouldBindJSON(&f) != nil {
		responses.Fail(c, 400, "invalid join payload")
		return
	}
	join := ctl.Game.Join
	if f.MistOnly {
		join = ctl.Game.JoinMist
	}
	out, err := join(c.Request.Context(), w, ctl.PlayerID, f.FactionID, f.Name)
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
	out, err := ctl.Game.City(c.Request.Context(), w, ctl.PlayerID, city)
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
	if c.ShouldBindJSON(&f) != nil {
		responses.Fail(c, 400, "invalid building payload")
		return
	}
	out, err := ctl.Game.Build(c.Request.Context(), w, ctl.PlayerID, city, services.SiteCommand{Slot: f.Slot, Code: f.Code, TargetLevel: f.TargetLevel}, f.RequestID)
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
	if c.ShouldBindJSON(&f) != nil {
		responses.Fail(c, 400, "invalid upgrade payload")
		return
	}
	out, err := ctl.Game.Upgrade(c.Request.Context(), w, ctl.PlayerID, city, f.BuildingID, f.RequestID)
	respond(c, out, err)
}
