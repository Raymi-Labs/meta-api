package middleware

import (
	"fmt"
	"net/http"
	"runtime/debug"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func writePanicErrorResponse(c *gin.Context, err any) {
	message := fmt.Sprintf("Panic detected, error: %v. Please submit a issue here: https://github.com/Calcium-Ion/new-api", err)
	c.JSON(http.StatusInternalServerError, gin.H{
		"error": gin.H{
			"message": message,
			"type":    "new_api_panic",
		},
	})
}

// Never format a panic value or dump request headers on the Messages path.
func recoverRelayFailure(c *gin.Context) {
	apiErr := service.NewRelayPanicError(c)
	service.MarkRequestFailure(c, apiErr)
	c.Set(service.RequestOutcomeKey, false)
	c.Abort()
	if c.Request == nil || c.Request.Context().Err() != nil {
		return
	}
	apiErr.SetMessage(common.MessageWithRequestId(apiErr.Error(), c.GetString(common.RequestIdKey)))
	if !c.Writer.Written() {
		writeRelayMiddlewareError(c, apiErr.StatusCode, apiErr)
	} else if IsClaudeMessagesRequest(c) && strings.HasPrefix(c.Writer.Header().Get("Content-Type"), "text/event-stream") &&
		!c.GetBool(service.RequestDeliveredCompletionKey) && !common.GetContextKeyBool(c, constant.ContextKeyResponsesStreamErrorWritten) {
		_ = helper.ClaudeData(c, dto.ClaudeResponse{Type: "error", Error: apiErr.ToClaudeError()})
	}
}

// PanicRecover keeps Gin's stack output on the current file after rotation.
func PanicRecover() gin.HandlerFunc {
	fallback := gin.CustomRecoveryWithWriter(common.ErrorLogWriter, func(c *gin.Context, err any) {
		common.SysLog(fmt.Sprintf("panic detected: %v", err))
		writePanicErrorResponse(c, err)
	})
	relay := RelayPanicRecover()
	return func(c *gin.Context) {
		if IsClaudeMessagesRequest(c) {
			relay(c)
			return
		}
		fallback(c)
	}
}

func RelayPanicRecover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				if IsClaudeMessagesRequest(c) {
					recoverRelayFailure(c)
					return
				}
				common.SysLog(fmt.Sprintf("panic detected: %v", err))
				common.SysLog(fmt.Sprintf("stacktrace from panic: %s", string(debug.Stack())))
				writePanicErrorResponse(c, err)
				c.Abort()
			}
		}()
		c.Next()
	}
}
