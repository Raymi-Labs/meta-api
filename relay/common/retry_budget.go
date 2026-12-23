package common

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

const retryContextKey = "nonstream_relay_retry_context"

// The original client request keeps the same policy across adapter conversions.
const LongOutputTimeoutKey = "relay_long_output_timeout"
const LongOutputTransportErrorKey = "relay_long_output_transport_error"

// Parameter repair may return the earlier rejection after a failed second
// send. That second request may still be running at the provider.
func LongOutputTransportError(c *gin.Context) *types.NewAPIError {
	value, _ := c.Get(LongOutputTransportErrorKey)
	err, _ := value.(*types.NewAPIError)
	return err
}

var errRetryBudget = errors.New("non-streaming relay retry budget exhausted")

// StartRetryBudget runs once, before retries or the first long output. Keep the
// inbound context: cancellation observations and refunds belong to the caller.
func StartRetryBudget(c *gin.Context, deadline time.Time) context.CancelFunc {
	ctx, cancel := context.WithDeadlineCause(c.Request.Context(), deadline, errRetryBudget)
	c.Set(retryContextKey, ctx)
	return cancel
}

// RetryContext is nil until a shared deadline is active.
func RetryContext(c *gin.Context) context.Context {
	value, _ := c.Get(retryContextKey)
	ctx, _ := value.(context.Context)
	return ctx
}

func UpstreamContext(c *gin.Context) context.Context {
	if ctx := RetryContext(c); ctx != nil {
		return ctx
	}
	return c.Request.Context()
}

func RetryBudgetExceeded(c *gin.Context) bool {
	ctx := RetryContext(c)
	return ctx != nil && context.Cause(ctx) == errRetryBudget
}

// net/http may return the custom cause or context.DeadlineExceeded.
func IsRetryBudgetInterruption(c *gin.Context, err error) bool {
	return RetryBudgetExceeded(c) && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errRetryBudget))
}

func RetryBudgetError() *types.NewAPIError {
	return types.NewErrorWithStatusCode(errRetryBudget, types.ErrorCodeRetryBudgetExceeded, http.StatusGatewayTimeout, types.ErrOptionWithSkipRetry())
}
