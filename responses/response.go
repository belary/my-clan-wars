package responses

import "github.com/gin-gonic/gin"

type Result struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}

func Success(c *gin.Context, data any) { c.JSON(200, Result{Code: 200, Msg: "ok", Data: data}) }
func Fail(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, Result{Code: status, Msg: message})
}
