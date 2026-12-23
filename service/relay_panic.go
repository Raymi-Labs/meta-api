package service

import (
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

var errRelayPanic = errors.New(model.LocalFailureReason)

func IsRelayPanicError(err *types.NewAPIError) bool {
	return err != nil && err.GetErrorCode() == types.ErrorCodeRelayPanic && errors.Is(err, errRelayPanic)
}

// NewRelayPanicError runs from a recovery defer. Never format the recovered
// value or stack arguments, which can include request bodies and credentials.
func NewRelayPanicError(c *gin.Context) *types.NewAPIError {
	var pcs [16]uintptr
	n := runtime.Callers(3, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if !strings.HasPrefix(frame.Function, "runtime.") || !more {
			logger.LogError(c, fmt.Sprintf("recovered relay panic at %s:%d", frame.Function, frame.Line))
			break
		}
	}
	return types.NewErrorWithStatusCode(errRelayPanic, types.ErrorCodeRelayPanic, http.StatusInternalServerError, types.ErrOptionWithSkipRetry())
}
