package controllers

import (
	"my-clan-wars/services"
	"net/http"

	"github.com/gin-gonic/gin"
)

func (ctl Controller) Alliance(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	if c.Request.Method == http.MethodGet {
		out, err := ctl.Game.Alliance(c.Request.Context(), t)
		respond(c, out, err)
		return
	}
	var cmd services.AllianceCommand
	if !validBody(c, &cmd) {
		respond(c, nil, services.ErrInvalid)
		return
	}
	out, err := ctl.Game.ChangeAlliance(c.Request.Context(), t, cmd)
	respond(c, out, err)
}

func (ctl Controller) AllianceCapital(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var coords struct {
		X *int `json:"x"`
		Y *int `json:"y"`
	}
	if !validBody(c, &coords) || coords.X == nil || coords.Y == nil {
		respond(c, nil, services.ErrInvalid)
		return
	}
	out, err := ctl.Game.AllianceCapital(c.Request.Context(), t, *coords.X, *coords.Y)
	respond(c, out, err)
}

func (ctl Controller) Reinforcements(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	if c.Request.Method == http.MethodGet {
		out, err := ctl.Game.Reinforcements(c.Request.Context(), t)
		respond(c, out, err)
		return
	}
	var cmd services.ReinforcementCommand
	if !validBody(c, &cmd) {
		respond(c, nil, services.ErrInvalid)
		return
	}
	out, err := ctl.Game.ChangeReinforcement(c.Request.Context(), t, cmd)
	respond(c, out, err)
}

func (ctl Controller) PreviewReinforcement(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var cmd services.ReinforcementCommand
	if !validBody(c, &cmd) {
		respond(c, nil, services.ErrInvalid)
		return
	}
	out, err := ctl.Game.PreviewReinforcement(c.Request.Context(), t, cmd)
	respond(c, out, err)
}
