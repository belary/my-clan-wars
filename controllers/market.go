package controllers

import (
	"github.com/gin-gonic/gin"
	"my-clan-wars/responses"
	"my-clan-wars/services"
)

func (ctl Controller) Market(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.Market(c.Request.Context(), t)
	respond(c, out, err)
}

func (ctl Controller) PreviewMarket(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var input services.MarketShipment
	if !validBody(c, &input) {
		responses.Fail(c, 400, "invalid shipment")
		return
	}
	out, err := ctl.Game.PreviewMarket(c.Request.Context(), t, input)
	respond(c, out, err)
}
