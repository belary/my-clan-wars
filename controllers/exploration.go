package controllers

import (
	"github.com/gin-gonic/gin"
	"my-clan-wars/services"
)

func (ctl Controller) Exploration(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.Exploration(c.Request.Context(), t)
	respond(c, out, err)
}

func (ctl Controller) StartExploration(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var form struct {
		Request string `json:"request_id" binding:"required"`
		X       *int   `json:"x" binding:"required"`
		Y       *int   `json:"y" binding:"required"`
	}
	if !validBody(c, &form) {
		respond(c, nil, services.ErrInvalid)
		return
	}
	out, err := ctl.Game.StartExploration(c.Request.Context(), t, form.Request, *form.X, *form.Y)
	respond(c, out, err)
}

func (ctl Controller) ChooseExploration(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	discovery, ok := id(c, "discovery")
	if !ok {
		return
	}
	var form struct {
		Request string `json:"request_id" binding:"required"`
		Choice  string `json:"choice" binding:"required"`
	}
	if !validBody(c, &form) {
		respond(c, nil, services.ErrInvalid)
		return
	}
	out, err := ctl.Game.ChooseExploration(c.Request.Context(), t, form.Request, discovery, form.Choice)
	respond(c, out, err)
}
