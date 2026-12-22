package controllers

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"my-clan-wars/forms"
	"my-clan-wars/services"
)

func decimal(s string) (int64, bool) {
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil && v >= 0 && strconv.FormatInt(v, 10) == s
}

func (ctl Controller) Finish(c *gin.Context) {
	world, ok := id(c, "world")
	if !ok {
		return
	}
	city, ok := id(c, "city")
	if !ok {
		return
	}
	order, ok := id(c, "order")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	target := services.FinishTarget{World: world, Player: playerID(c), City: city, Order: order}
	switch c.FullPath() {
	case historyRoute + "/:order/finish-quote":
		q, err := ctl.Game.FinishQuote(ctx, target)
		respond(c, q, err)
	case historyRoute + "/:order/finish-result":
		values := c.Request.Header.Values("X-Request-ID")
		if len(values) > 1 || len(values) == 1 && values[0] == "" {
			respond(c, nil, services.ErrInvalid)
			return
		}
		result, err := ctl.Game.FinishResult(ctx, target, c.GetHeader("X-Request-ID"))
		respond(c, result, err)
	case historyRoute + "/:order/finish-now":
		var f forms.FinishForm
		if !validBody(c, &f) {
			respond(c, nil, services.ErrInvalid)
			return
		}
		price, pok := decimal(f.Price)
		balance, bok := decimal(f.Balance)
		if !pok || !bok {
			respond(c, nil, services.ErrInvalid)
			return
		}
		result, err := ctl.Game.FinishNow(ctx, target, services.FinishCommand{Request: f.RequestID, Version: f.Version, Price: price, Balance: balance})
		respond(c, result, err)
	}
}
