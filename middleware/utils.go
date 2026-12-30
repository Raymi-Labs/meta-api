package middleware

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// IsClaudeMessagesRequest reports whether the request targets Anthropic's
// Messages API surface (/v1/messages or /v1/messages/*).
func IsClaudeMessagesRequest(c *gin.Context) bool {
	if c == nil || c.Request == nil || c.Request.URL == nil {
		return false
	}
	p := c.Request.URL.Path
	return p == "/v1/messages" || strings.HasPrefix(p, "/v1/messages/")
}

func writeRelayMiddlewareError(c *gin.Context, statusCode int, apiErr *types.NewAPIError) {
	if IsClaudeMessagesRequest(c) {
		c.JSON(statusCode, gin.H{
			"type":  "error",
			"error": apiErr.ToClaudeError(),
		})
		return
	}
	c.JSON(statusCode, gin.H{"error": apiErr.ToOpenAIError()})
}

func abortWithOpenAiMessage(c *gin.Context, statusCode int, message string, code ...types.ErrorCode) {
	codeStr := ""
	if len(code) > 0 {
		codeStr = string(code[0])
	}
	original := types.NewErrorWithStatusCode(fmt.Errorf("%s", message), types.ErrorCode(codeStr), statusCode)
	service.MarkRequestFailure(c, original)
	userId := c.GetInt("id")
	id := c.GetString(common.RequestIdKey)
	if public := original.ForClient(id); public != original {
		writeRelayMiddlewareError(c, statusCode, public)
	} else if IsClaudeMessagesRequest(c) {
		// Authentication and token limits can surface raw database or Redis errors.
		// Keep those details on the already recorded failure only.
		publicMessage := message
		if statusCode == http.StatusInternalServerError || original.GetErrorCode() == types.ErrorCodeGetChannelFailed {
			publicMessage = http.StatusText(statusCode)
		}
		clientErr := types.NewErrorWithStatusCode(
			fmt.Errorf("%s", common.MessageWithRequestId(publicMessage, id)),
			types.ErrorCode(codeStr),
			statusCode,
		)
		writeRelayMiddlewareError(c, statusCode, clientErr)
	} else {
		c.JSON(statusCode, gin.H{"error": gin.H{"message": common.MessageWithRequestId(message, id), "type": "new_api_error", "code": codeStr}})
	}
	c.Abort()
	logger.LogError(c.Request.Context(), fmt.Sprintf("user %d | %s", userId, message))
}

func abortWithRequestBodyTooLarge(c *gin.Context) {
	limitBytes := common.GetRequestBodyLimitBytes(c)
	actualBytes := int64(0)
	if c != nil && c.Request != nil && c.Request.ContentLength > limitBytes {
		actualBytes = c.Request.ContentLength
	}
	message := common.FormatRequestBodyTooLargeMessage(actualBytes, limitBytes)
	service.MarkRequestFailure(c, types.NewErrorWithStatusCode(fmt.Errorf("%s", message), types.ErrorCode("request_body_too_large"), http.StatusRequestEntityTooLarge))
	decorated := common.MessageWithRequestId(message, c.GetString(common.RequestIdKey))
	if IsClaudeMessagesRequest(c) {
		clientErr := types.NewErrorWithStatusCode(fmt.Errorf("%s", decorated), types.ErrorCode("request_body_too_large"), http.StatusRequestEntityTooLarge)
		writeRelayMiddlewareError(c, http.StatusRequestEntityTooLarge, clientErr)
	} else {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{
			"error": gin.H{
				"message": decorated,
				"type":    "invalid_request_error",
				"code":    "request_body_too_large",
			},
		})
	}
	c.Abort()
	logger.LogError(c.Request.Context(), fmt.Sprintf("user %d | %s", c.GetInt("id"), message))
}

func abortWithMidjourneyMessage(c *gin.Context, statusCode int, code int, description string) {
	c.JSON(statusCode, gin.H{
		"description": description,
		"type":        "new_api_error",
		"code":        code,
	})
	c.Abort()
	logger.LogError(c.Request.Context(), description)
}
