package api

import "github.com/gin-gonic/gin"

type errorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

// writeError sends the same JSON error shape everywhere and stops the request.
func writeError(c *gin.Context, status int, code, msg string) {
	c.AbortWithStatusJSON(status, errorResponse{Error: errorBody{
		Code:      code,
		Message:   msg,
		RequestID: c.GetString(requestIDKey),
	}})
}
