package controller

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestNonStreamRetryDeadlineScope(t *testing.T) {
	for _, path := range []string{"/v1/messages", "/v1/chat/completions", "/v1/responses", "/v1/images/generations", "/v1/audio/speech"} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", path, nil)
		info := &relaycommon.RelayInfo{StartTime: time.Now().Add(-15 * time.Minute)}
		deadline := nonStreamRetryDeadline(c, info)
		if path == "/v1/messages" || path == "/v1/chat/completions" {
			require.Equal(t, info.StartTime.Add(common.NonStreamRetryBudget), deadline)
		} else {
			require.True(t, deadline.IsZero())
		}
		info.IsStream = true
		require.True(t, nonStreamRetryDeadline(c, info).IsZero())
		require.Equal(t, c.Request.Context(), relaycommon.UpstreamContext(c))
	}
}

func TestRetryBudgetAttribution(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	info := &relaycommon.RelayInfo{}
	cancel := relaycommon.StartRetryBudget(c, time.Now().Add(-time.Second))
	defer cancel()
	require.True(t, relaycommon.RetryBudgetExceeded(c))
	require.NoError(t, c.Request.Context().Err())
	require.False(t, retryBudgetInterrupted(c, info, nil))
	require.False(t, retryBudgetInterrupted(c, info, types.NewError(errors.New("invalid JSON"), types.ErrorCodeBadResponseBody)))
	actual := types.NewError(context.DeadlineExceeded, types.ErrorCodeBadResponseBody)
	actual.UpstreamStatusCode = 502
	require.False(t, retryBudgetInterrupted(c, info, actual))
	require.False(t, retryBudgetInterrupted(c, info, types.NewClientCanceledError()))
	info.StreamStatus = relaycommon.NewStreamStatus()
	info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonScannerErr, context.Cause(relaycommon.UpstreamContext(c)))
	require.True(t, retryBudgetInterrupted(c, info, types.NewOpenAIError(errors.New("no completed event"), types.ErrorCodeBadResponse, 500)))
	require.False(t, service.ShouldRetryChannelError(c, relaycommon.RetryBudgetError(), 5))
	require.False(t, service.ShouldReleaseChannelAffinityOnFailure(info, relaycommon.RetryBudgetError()))

	other, _ := gin.CreateTestContext(httptest.NewRecorder())
	parent, stop := context.WithCancel(t.Context())
	other.Request = httptest.NewRequest("POST", "/v1/messages", nil).WithContext(parent)
	done := relaycommon.StartRetryBudget(other, time.Now().Add(time.Minute))
	defer done()
	stop()
	require.ErrorIs(t, relaycommon.UpstreamContext(other).Err(), context.Canceled)
	require.False(t, relaycommon.RetryBudgetExceeded(other))
	require.False(t, retryBudgetInterrupted(other, info, types.NewError(context.Canceled, types.ErrorCodeReadResponseBodyFailed)))
}

func TestWrappedTimeoutReplayGuards(t *testing.T) {
	old := common.RetryTimes
	common.RetryTimes = 2
	t.Cleanup(func() { common.RetryTimes = old })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	c.Set("use_channel", []string{"1"})
	req := &dto.ClaudeRequest{}
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, Request: req}
	timeout := types.WithClaudeError(types.ClaudeError{Type: "timeout_error"}, 500)
	require.True(t, canRetryWrappedTimeout(c, info, timeout, 2))
	require.False(t, canRetryWrappedTimeout(c, info, timeout, 0))
	require.False(t, canRetryWrappedTimeout(c, info, types.WithClaudeError(types.ClaudeError{Type: "timeout_error"}, 500, types.ErrOptionWithSkipRetry()), 2))
	req.Container = []byte(`"state"`)
	require.False(t, canRetryWrappedTimeout(c, info, timeout, 2))
	req.Container = nil
	info.StreamStatus = relaycommon.NewStreamStatus()
	require.False(t, canRetryWrappedTimeout(c, info, timeout, 2))
	info.StreamStatus = nil
	c.Set("use_channel", []string{"1", "2", "3"})
	require.False(t, canRetryWrappedTimeout(c, info, timeout, 2))
	c.Set("use_channel", []string{"1"})
	_, _ = c.Writer.Write([]byte("delivered"))
	require.False(t, canRetryWrappedTimeout(c, info, timeout, 2))
}

func TestOpusLongOutputScope(t *testing.T) {
	old := common.ClaudeOpusLongTimeout
	t.Cleanup(func() { common.ClaudeOpusLongTimeout = old })
	common.ClaudeOpusLongTimeout = 28 * time.Minute
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	info := &relaycommon.RelayInfo{OriginModelName: "claude-opus-5-5", RelayFormat: types.RelayFormatClaude}
	require.True(t, opusLongOutput(c, info, 65536))
	require.False(t, opusLongOutput(c, info, 65535))
	info.OriginModelName = "claude-sonnet-5-6"
	require.False(t, opusLongOutput(c, info, 128000))
	info.OriginModelName = "claude-opus-5-5"
	info.IsChannelTest = true
	require.False(t, opusLongOutput(c, info, 128000))
	info.IsChannelTest, info.IsStream = false, true
	require.False(t, opusLongOutput(c, info, 128000))
	info.IsStream = false
	c.Request.URL.Path = "/v1/chat/completions"
	require.False(t, opusLongOutput(c, info, 128000))
	info.RelayFormat = types.RelayFormatOpenAI
	require.True(t, opusLongOutput(c, info, 128000))
	c.Request.URL.Path = "/v1/responses"
	require.False(t, opusLongOutput(c, info, 128000))
	c.Request.URL.Path = "/v1/chat/completions"
	common.ClaudeOpusLongTimeout = 0
	require.False(t, opusLongOutput(c, info, 128000))
}

func TestLongOutputRetryRequiresConfirmedRejection(t *testing.T) {
	old := common.RetryTimes
	common.RetryTimes = 2
	t.Cleanup(func() { common.RetryTimes = old })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	c.Set("use_channel", []string{"1"})
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, Request: &dto.ClaudeRequest{}}
	apiErr := types.WithClaudeError(types.ClaudeError{Type: "invalid_request_error"}, 400)
	apiErr.UpstreamStatusCode = 400
	require.True(t, canRetryLongOutput(c, info, apiErr))
	for _, code := range []int{0, 200, 408, 500, 502, 503, 504} {
		apiErr.UpstreamStatusCode = code
		require.False(t, canRetryLongOutput(c, info, apiErr))
	}
	apiErr.UpstreamStatusCode = 429
	require.True(t, canRetryLongOutput(c, info, apiErr))
	c.Set("specific_channel_id", 1)
	require.False(t, canRetryLongOutput(c, info, apiErr))
}
