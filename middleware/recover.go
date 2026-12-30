package middleware

import (
	"fmt"
	"net/http"
	"runtime/debug"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

func writePanicErrorResponse(c *gin.Context, err any) {
	message := fmt.Sprintf("Panic detected, error: %v. Please submit a issue here: https://github.com/Calcium-Ion/new-api", err)
	if IsClaudeMessagesRequest(c) {
		c.JSON(http.StatusInternalServerError, gin.H{
			"type": "error",
			"error": types.ClaudeError{
				Type:    types.ClaudeErrorTypeForStatus(http.StatusInternalServerError),
				Message: common.MaskSensitiveInfo(message),
			},
		})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{
		"error": gin.H{
			"message": message,
			"type":    "new_api_panic",
		},
	})
}

// PanicRecover keeps Gin's stack output on the current file after rotation.
func PanicRecover() gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(common.ErrorLogWriter, func(c *gin.Context, err any) {
		common.SysLog(fmt.Sprintf("panic detected: %v", err))
		writePanicErrorResponse(c, err)
	})
}

func RelayPanicRecover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				common.SysLog(fmt.Sprintf("panic detected: %v", err))
				common.SysLog(fmt.Sprintf("stacktrace from panic: %s", string(debug.Stack())))
				writePanicErrorResponse(c, err)
				c.Abort()
			}
		}()
		c.Next()
	}
}
