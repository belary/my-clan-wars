package controllers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"my-clan-wars/services"
)

func (ctl Controller) Settlement(c *gin.Context) {
	ctl.settlement(c, false)
}

func (ctl Controller) PreviewSettlement(c *gin.Context) {
	ctl.settlement(c, true)
}

func (ctl Controller) settlement(c *gin.Context, preview bool) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	if c.Request.Method == http.MethodGet {
		out, err := ctl.Game.Settlement(c.Request.Context(), t)
		respond(c, out, err)
		return
	}
	var cmd struct {
		Request string `json:"request_id"`
		X       *int   `json:"x"`
		Y       *int   `json:"y"`
	}
	if !validBody(c, &cmd) || cmd.X == nil || cmd.Y == nil {
		respond(c, nil, services.ErrInvalid)
		return
	}
	if preview {
		out, err := ctl.Game.PreviewSettlement(c.Request.Context(), t, *cmd.X, *cmd.Y)
		respond(c, out, err)
		return
	}
	out, err := ctl.Game.StartSettlement(c.Request.Context(), t, cmd.Request, *cmd.X, *cmd.Y)
	respond(c, out, err)
}
