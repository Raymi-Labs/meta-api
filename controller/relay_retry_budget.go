package controller

import (
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

func isConversationPath(c *gin.Context) bool {
	return c.Request.URL.Path == "/v1/chat/completions" || c.Request.URL.Path == "/v1/messages"
}

func nonStreamRetryDeadline(c *gin.Context, info *relaycommon.RelayInfo) time.Time {
	if !info.IsStream && common.NonStreamRetryBudget > 0 && !info.StartTime.IsZero() && isConversationPath(c) {
		return info.StartTime.Add(common.NonStreamRetryBudget)
	}
	return time.Time{}
}

func retryBudgetInterrupted(c *gin.Context, info *relaycommon.RelayInfo, err *types.NewAPIError) bool {
	if err == nil || err.UpstreamStatusCode != 0 || !relaycommon.RetryBudgetExceeded(c) {
		return false
	}
	// Some adapters stringify read errors. BadResponseBody is also used
	// for invalid JSON, so require the underlying deadline for that code.
	switch err.GetErrorCode() {
	case types.ErrorCodeRetryBudgetExceeded, types.ErrorCodeReadResponseBodyFailed, types.ErrorCodeDoRequestFailed:
		return true
	case types.ErrorCodeBadResponse, types.ErrorCodeBadResponseBody:
		if info.StreamStatus != nil && info.StreamStatus.EndReason == relaycommon.StreamEndReasonScannerErr {
			return relaycommon.IsRetryBudgetInterruption(c, info.StreamStatus.EndError)
		}
		return relaycommon.IsRetryBudgetInterruption(c, err)
	}
	return false
}

func canRetryWrappedTimeout(c *gin.Context, info *relaycommon.RelayInfo, err *types.NewAPIError, remaining int) bool {
	return info.StreamStatus == nil && len(c.GetStringSlice("use_channel")) <= common.RetryTimes &&
		shouldRetry(c, err, remaining) && canReplayConversationBeforeOutput(c, info)
}
