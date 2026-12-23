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

var errRetryBudget = errors.New("non-streaming relay retry budget exhausted")

// StartRetryBudget is called once, before the first retry. Never replace the
// inbound context: cancellation observations and refunds belong to the caller.
func StartRetryBudget(c *gin.Context, deadline time.Time) context.CancelFunc {
	ctx, cancel := context.WithDeadlineCause(c.Request.Context(), deadline, errRetryBudget)
	c.Set(retryContextKey, ctx)
	return cancel
}

// RetryContext is nil on the first attempt and for unbudgeted requests.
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
