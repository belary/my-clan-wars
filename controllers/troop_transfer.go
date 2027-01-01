package controllers

import (
	"github.com/gin-gonic/gin"
	"my-clan-wars/responses"
	"my-clan-wars/services"
)

func (ctl Controller) PreviewTroopTransfer(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var input services.TroopTransferSelection
	if !validBody(c, &input) {
		responses.Fail(c, 400, "invalid troop transfer")
		return
	}
	out, err := ctl.Game.PreviewTroopTransfer(c.Request.Context(), t, input)
	respond(c, out, err)
}

func (ctl Controller) StartTroopTransfer(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	var input services.TroopTransferCommand
	if !validBody(c, &input) {
		responses.Fail(c, 400, "invalid troop transfer")
		return
	}
	out, err := ctl.Game.StartTroopTransfer(c.Request.Context(), t, input)
	respond(c, out, err)
}

func (ctl Controller) TroopTransfers(c *gin.Context) {
	t, ok := trainingTarget(c)
	if !ok {
		return
	}
	out, err := ctl.Game.TroopTransfers(c.Request.Context(), t)
	respond(c, out, err)
}
