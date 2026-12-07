package middleware

import (
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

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
		c.JSON(statusCode, gin.H{"error": public.ToOpenAIError()})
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
	c.JSON(http.StatusRequestEntityTooLarge, gin.H{
		"error": gin.H{
			"message": common.MessageWithRequestId(message, c.GetString(common.RequestIdKey)),
			"type":    "invalid_request_error",
			"code":    "request_body_too_large",
		},
	})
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
