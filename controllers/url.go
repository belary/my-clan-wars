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
)

type Controller struct {
	Game     *services.GameService
	PlayerID int64
}

func InitController(s *services.GameService, token string, playerID int64) *gin.Engine {
	gin.EnableJsonDecoderDisallowUnknownFields()
	r := gin.New()
	r.Use(gin.Recovery())
	mountPlay(r)
	r.GET("/healthCheck", func(c *gin.Context) {
		if err := s.DB.PingContext(c.Request.Context()); err != nil {
			responses.Fail(c, 503, "database unavailable")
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
func respond(c *gin.Context, result any, err error) {
	if err == nil {
		responses.Success(c, result)
		return
	}
	status := 500
	message := "internal error"
	switch {
	case errors.Is(err, services.ErrInvalid):
		status = 400
		message = err.Error()
	case errors.Is(err, services.ErrForbidden):
		status = 403
		message = err.Error()
	case errors.Is(err, services.ErrNameTaken), errors.Is(err, services.ErrUnavailable), errors.Is(err, services.ErrConflict), errors.Is(err, services.ErrTime), errors.Is(err, services.ErrPending), errors.Is(err, services.ErrFunds), errors.Is(err, services.ErrSite), errors.Is(err, services.ErrPrerequisite), errors.Is(err, services.ErrCrop):
		status = 409
		message = err.Error()
	case errors.Is(err, services.ErrBlocked), errors.Is(err, services.ErrBacklog):
		status = 503
		message = err.Error()
		c.Header("Retry-After", "1")
	}
	if status == 500 {
		slog.Error("game request failed", "error", err)
	}
	responses.Fail(c, status, message)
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
