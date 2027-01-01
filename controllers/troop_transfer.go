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
