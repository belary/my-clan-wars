package controllers

import (
	"github.com/gin-gonic/gin"
	"my-clan-wars/services"
)

func trainingTarget(c *gin.Context) (services.TrainingTarget, bool) {
	w, ok := id(c, "world")
	if !ok {
		return services.TrainingTarget{}, false
	}
	city, ok := id(c, "city")
	return services.TrainingTarget{World: w, City: city, Player: playerID(c)}, ok
}

func (ctl Controller) TrainingOptions(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.TrainingOptions(c.Request.Context(), t)
	respond(c, out, err)
}

func (ctl Controller) TrainingPreview(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	query := c.Request.URL.Query()
	quantity, valid := decimal(query.Get("quantity"))
	if !valid || len(query["quantity"]) != 1 || len(query["troop_code"]) != 1 {
		respond(c, nil, services.ErrInvalid)
		return
	}
	preview, err := ctl.Game.TrainingPreview(c.Request.Context(), t, query.Get("troop_code"), quantity)
	respond(c, preview, err)
}

func (ctl Controller) Train(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var form struct {
		Request  string `json:"request_id" binding:"required"`
		Code     string `json:"troop_code" binding:"required"`
		Quantity int64  `json:"quantity" binding:"required"`
		Version  string `json:"quote_version" binding:"required"`
	}
	if !validBody(c, &form) {
		respond(c, nil, services.ErrInvalid)
		return
	}
	result, err := ctl.Game.Train(c.Request.Context(), t, services.TrainingCommand{
		Request: form.Request, Code: form.Code, Quantity: form.Quantity, Version: form.Version,
	})
	respond(c, result, err)
}

func (ctl Controller) TrainingResult(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	requests := c.Request.URL.Query()["request_id"]
	if len(requests) != 1 {
		respond(c, nil, services.ErrInvalid)
		return
	}
	result, err := ctl.Game.TrainingResult(c.Request.Context(), t, requests[0])
	respond(c, result, err)
}
