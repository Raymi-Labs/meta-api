package middleware

import (
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// RequestFailureLog observes the final result without buffering or reading the
// response body. Anonymous failures cannot be attributed to a user's logs.
func RequestFailureLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		finishObservation := service.BeginRequestCancellationObservation(c, start)
		defer func() {
			finishObservation()
			if c.GetString(RouteTagKey) != "relay" {
				return // Leave other routes to the outer recovery middleware.
			}
			// Relay itself owns billing and protocol-aware stream recovery.
			// Also cover early failures in authentication and distribution.
			if recover() != nil {
				apiErr := service.NewRelayPanicError(c)
				service.MarkRequestFailure(c, apiErr)
				c.Set(service.RequestOutcomeKey, false)
				c.Abort()
				if !c.Writer.Written() && c.Request.Context().Err() == nil {
					apiErr.SetMessage(common.MessageWithRequestId(apiErr.Error(), c.GetString(common.RequestIdKey)))
					c.JSON(apiErr.StatusCode, gin.H{"error": apiErr.ToOpenAIError()})
				}
			}
			service.RecordFinalRequestFailure(c, time.Since(start))
			service.ObserveQuotaNoticeOutcome(c)
			service.ObserveTokenQuotaOutcome(c)
		}()
		c.Next()
	}
}
