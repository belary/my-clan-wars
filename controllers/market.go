package controllers

import (
	"github.com/gin-gonic/gin"
	"my-clan-wars/responses"
	"my-clan-wars/services"
	"strconv"
	"strings"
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

func (ctl Controller) StartMarketShipment(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var input services.MarketDispatch
	if !validBody(c, &input) {
		responses.Fail(c, 400, "invalid shipment")
		return
	}
	out, err := ctl.Game.StartMarketShipment(c.Request.Context(), t, input)
	respond(c, out, err)
}

func (ctl Controller) MarketCaravans(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.MarketCaravans(c.Request.Context(), t)
	respond(c, out, err)
}

func (ctl Controller) MarketResult(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.MarketResult(c.Request.Context(), t, c.Query("request_id"))
	respond(c, out, err)
}

func (ctl Controller) MarketOffers(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	if c.Request.Method == "POST" {
		var input services.MarketOfferInput
		if !validBody(c, &input) {
			responses.Fail(c, 400, "invalid market offer")
			return
		}
		out, err := ctl.Game.CreateMarketOffer(c.Request.Context(), t, input)
		respond(c, out, err)
		return
	}
	var before int64
	if raw := c.Query("before"); raw != "" {
		var err error
		before, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || before <= 0 {
			responses.Fail(c, 400, "invalid offer cursor")
			return
		}
	}
	var resource int
	if raw := c.Query("want_type"); raw != "" {
		var err error
		resource, err = strconv.Atoi(raw)
		if err != nil || (resource != 1 && resource != 6 && resource != 3 && resource != 4) {
			responses.Fail(c, 400, "invalid resource type")
			return
		}
	}
	out, err := ctl.Game.MarketOffers(c.Request.Context(), t, c.Query("mine") == "1", before, resource)
	respond(c, out, err)
}

func (ctl Controller) MarketOffer(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	offer, ok := id(c, "offer")
	if !ok {
		return
	}
	if strings.HasSuffix(c.FullPath(), "/preview") {
		out, err := ctl.Game.PreviewMarketTrade(c.Request.Context(), t, offer)
		respond(c, out, err)
		return
	}
	var input services.MarketOfferAction
	if !validBody(c, &input) {
		responses.Fail(c, 400, "invalid offer action")
		return
	}
	var out services.MarketReceipt
	var err error
	if strings.HasSuffix(c.FullPath(), "/accept") {
		out, err = ctl.Game.AcceptMarketOffer(c.Request.Context(), t, offer, input)
	} else {
		out, err = ctl.Game.CancelMarketOffer(c.Request.Context(), t, offer, input)
	}
	respond(c, out, err)
}

func (ctl Controller) MarketTarget(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	x, xerr := strconv.Atoi(c.Query("x"))
	y, yerr := strconv.Atoi(c.Query("y"))
	if xerr != nil || yerr != nil {
		responses.Fail(c, 400, "invalid target coordinates")
		return
	}
	out, err := ctl.Game.MarketTarget(c.Request.Context(), t, x, y)
	respond(c, out, err)
}
