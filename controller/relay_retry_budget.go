package controller

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

func isConversationPath(c *gin.Context) bool {
	return c.Request.URL.Path == "/v1/chat/completions" || c.Request.URL.Path == "/v1/messages"
}

func isLongOutput(info *relaycommon.RelayInfo, maxTokens int) bool {
	return maxTokens >= 65536 && !info.IsStream && !info.IsChannelTest
}

// Snapshot the inbound protocol and model before mapping, independently of
// smart routing. A bridge may change the stream flag on a later attempt.
func opusLongOutput(c *gin.Context, info *relaycommon.RelayInfo, maxTokens int) bool {
	if common.ClaudeOpusLongTimeout <= 0 || !isLongOutput(info, maxTokens) ||
		!strings.HasPrefix(info.OriginModelName, "claude-opus-") {
		return false
	}
	return (info.RelayFormat == types.RelayFormatClaude && c.Request.URL.Path == "/v1/messages") ||
		(info.RelayFormat == types.RelayFormatOpenAI && c.Request.URL.Path == "/v1/chat/completions")
}

func relayDeadlineError(longOutput bool) *types.NewAPIError {
	if longOutput {
		return types.NewErrorWithStatusCode(errors.New("non-streaming long output timed out; use stream=true for long generations"),
			types.ErrorCodeLongOutputTimeout, http.StatusGatewayTimeout, types.ErrOptionWithSkipRetry())
	}
	return relaycommon.RetryBudgetError()
}

// An ambiguous failure can leave a costly generation running upstream. Only
// pass explicit rejections through the existing retry gates. Check the real
// upstream status even when a channel remaps the client-visible status.
func canRetryLongOutput(c *gin.Context, info *relaycommon.RelayInfo, err *types.NewAPIError) bool {
	if err.ResponseHeaderTimeout || service.IsWrappedUpstreamTimeout(err) ||
		err.StatusCode == http.StatusGatewayTimeout || len(c.GetStringSlice("use_channel")) > common.RetryTimes {
		return false
	}
	switch err.UpstreamStatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
		http.StatusUnprocessableEntity, http.StatusTooManyRequests:
		return canReplayConversationBeforeOutput(c, info)
	}
	return false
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
