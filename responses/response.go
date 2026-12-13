package responses

import "github.com/gin-gonic/gin"

type Result struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}

func Success(c *gin.Context, data any) { c.JSON(200, Result{Code: 200, Msg: "ok", Data: data}) }
func Fail(c *gin.Context, status int, message string) {
	code := "invalid_request"
	if status == 401 {
		code = "unauthorized"
	}
	FailCode(c, status, message, code, false)
}

// Preserve the existing code and msg for older clients.
func FailCode(c *gin.Context, status int, msg, code string, retryable bool) {
	if retryable {
		c.Header("Retry-After", "1")
	}
	c.AbortWithStatusJSON(status, struct {
		Result
		ErrorCode string `json:"error_code"`
		Retryable bool   `json:"retryable"`
	}{Result{Code: status, Msg: msg}, code, retryable})
}
