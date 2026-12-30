package controllers

import (
	"my-clan-wars/services"

	"github.com/gin-gonic/gin"
)

const governanceRoute = "/api/v1/worlds/:world/cities/:city/governance"

func (ctl Controller) GovernanceQuote(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.GovernanceQuote(c.Request.Context(), t)
	respond(c, out, err)
}

func (ctl Controller) GovernanceResult(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.GovernanceResult(c.Request.Context(), t, c.Query("request_id"))
	respond(c, out, err)
}

func (ctl Controller) SwitchGovernance(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var form services.GovernanceCommand
	if !validBody(c, &form) {
		respond(c, nil, services.ErrInvalid)
		return
	}
	out, err := ctl.Game.SwitchGovernance(c.Request.Context(), t, form)
	respond(c, out, err)
}
