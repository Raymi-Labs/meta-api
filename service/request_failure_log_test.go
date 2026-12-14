package service

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func failureLogContext(t *testing.T) *gin.Context {
	t.Helper()
	truncate(t)
	previous := constant.ErrorLogEnabled
	constant.ErrorLogEnabled = true
	t.Cleanup(func() { constant.ErrorLogEnabled = previous })
	seedUser(t, 992701, 1000)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions?api_key=not-recorded", nil)
	ctx.Set("id", 992701)
	ctx.Set("username", "log-user")
	ctx.Set("token_id", 7)
	ctx.Set("token_name", "my-token")
	ctx.Set("original_model", "claude-opus-5")
	ctx.Set("channel_id", 19)
	ctx.Set(common.RequestIdKey, "req-stream-failure")
	return ctx
}

func TestFinalFailureRecordsHTTP200StreamErrorOnce(t *testing.T) {
	ctx := failureLogContext(t)
	client := newRelayHttpClient(120 * time.Second)
	t.Cleanup(client.CloseIdleConnections)
	RecordRelayHTTPTimeout(ctx, client, true, false)
	ctx.Set(RequestLogStreamKey, true)
	ctx.Header("Content-Type", "text/event-stream")
	ctx.Writer.WriteHeaderNow()
	ctx.Writer.Flush()
	err := types.WithOpenAIError(types.OpenAIError{Type: "invalid_request_error", Code: "content_policy_violation", Message: "blocked by content policy at https://private.example/api?key=secret with Bearer hidden-secret sk-another-secret"}, 400)
	err.Upstream = &types.UpstreamDiagnostics{URL: "https://private.example/api"}
	MarkRequestFailure(ctx, err)
	RecordFinalRequestFailure(ctx, 1554*time.Millisecond)
	RecordFinalRequestFailure(ctx, 2*time.Second)
	var rows []model.Log
	require.NoError(t, model.LOG_DB.Where("request_id = ?", "req-stream-failure").Find(&rows).Error)
	require.Len(t, rows, 1)
	log := rows[0]
	require.Equal(t, model.LogTypeError, log.Type)
	require.True(t, log.IsStream)
	require.Zero(t, log.Quota)
	require.Equal(t, "请求被内容安全策略拒绝", log.Content)
	details, err2 := common.StrToMap(log.Other)
	require.NoError(t, err2)
	require.EqualValues(t, 200, details["http_status"])
	require.EqualValues(t, 400, details["status_code"])
	require.EqualValues(t, 1554, details["latency_ms"])
	require.Equal(t, "/v1/chat/completions", details["request_path"])
	require.Contains(t, details["admin_info"], "relay_http_timeout")
	require.NotContains(t, log.Other, "hidden-secret")
	require.NotContains(t, log.Other, "sk-another-secret")
}

func finalFailureFields(test *testing.T, ctx *gin.Context, failure *types.NewAPIError) map[string]any {
	test.Helper()
	originalMessage, originalStatus := failure.Error(), failure.StatusCode
	MarkRequestFailure(ctx, failure)
	RecordFinalRequestFailure(ctx, time.Second)
	var row model.Log
	require.NoError(test, model.LOG_DB.Where("request_id = ?", ctx.GetString(common.RequestIdKey)).First(&row).Error)
	fields, parseErr := common.StrToMap(row.Other)
	require.NoError(test, parseErr)
	require.Equal(test, model.LogTypeError, row.Type)
	require.Equal(test, row.Content, fields["failure_reason"])
	require.Zero(test, row.Quota)
	require.EqualValues(test, ctx.Writer.Status(), fields["http_status"])
	require.EqualValues(test, originalStatus, fields["status_code"])
	admin := fields["admin_info"].(map[string]any)
	require.Equal(test, originalMessage, admin["error_message"])
	return fields
}

func TestFinalFailureResponsesUploadRequiresCachedReadError(test *testing.T) {
	const raw = "无效的请求，无效的请求，unexpected EOF"
	const generic = "请求参数或模型不受支持"
	const interrupted = "请求传输中断，服务器未收到完整请求"
	const responsesPath = "/v1/responses"
	local := func(code types.ErrorCode, status int) *types.NewAPIError {
		return types.NewErrorWithStatusCode(errors.New(raw), code, status)
	}
	for _, scenario := range []struct {
		name    string
		path    string
		readErr error
		failure *types.NewAPIError
		want    string
	}{
		{"missing distributor code", responsesPath, io.ErrUnexpectedEOF, local("", 400), interrupted},
		{"wrapped read error", responsesPath, fmt.Errorf("upload: %w", io.ErrUnexpectedEOF), types.NewErrorWithStatusCode(errors.New("Invalid request"), types.ErrorCodeInvalidRequest, 400), interrupted},
		{"complete upload of malformed JSON", responsesPath, nil, local("", 400), generic},
		{"identical text from different read error", responsesPath, errors.New("unexpected EOF"), local("", 400), generic},
		{"other local error", responsesPath, io.ErrUnexpectedEOF, local("other_error", 400), generic},
		{"upstream EOF", responsesPath, io.ErrUnexpectedEOF, types.WithOpenAIError(types.OpenAIError{Message: raw}, 400), generic},
		{"size limit", responsesPath, &http.MaxBytesError{Limit: 8}, local("request_body_too_large", 413), "请求体超过大小限制"},
		{"other endpoint", "/v1/responses/compact", io.ErrUnexpectedEOF, local("", 400), generic},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			ctx := failureLogContext(test)
			ctx.Set("original_model", "")
			ctx.Set("channel_id", 0)
			var body io.Reader = strings.NewReader(`{"model":`)
			if scenario.readErr != nil {
				body = io.MultiReader(body, iotest.ErrReader(scenario.readErr))
			}
			ctx.Request = httptest.NewRequest(http.MethodPost, scenario.path, body)
			ctx.Request.Header.Set("Content-Type", "application/json")
			test.Cleanup(func() { common.CleanupBodyStorage(ctx) })
			var payload map[string]any
			require.Error(test, common.UnmarshalBodyReusable(ctx, &payload))
			ctx.Writer.WriteHeader(scenario.failure.StatusCode)
			fields := finalFailureFields(test, ctx, scenario.failure)
			require.Equal(test, scenario.want, fields["failure_reason"])
			if scenario.want == interrupted {
				require.Equal(test, "请检查网络连接和代理设置，确认请求未被取消后重试。", fields["failure_hint"])
				require.Equal(test, "invalid_request", fields["failure_category"])
				require.Equal(test, "invalid_request", fields["error_code"])
			}
		})
	}
}

func TestFinalFailureDoesNotReadUnobservedRequestBody(test *testing.T) {
	ctx := failureLogContext(test)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", iotest.ErrReader(io.ErrUnexpectedEOF))
	ctx.Writer.WriteHeader(http.StatusBadRequest)
	failure := types.NewErrorWithStatusCode(io.ErrUnexpectedEOF, "", http.StatusBadRequest)
	fields := finalFailureFields(test, ctx, failure)
	require.NoError(test, common.GetCachedRequestBodyReadError(ctx))
	require.Equal(test, "请求参数或模型不受支持", fields["failure_reason"])
}

func TestFinalFailureStreamOverloadPreservesStatusAndSkipRetry(test *testing.T) {
	const raw = "Our servers are currently overloaded. Please try again later."
	ctx := failureLogContext(test)
	ctx.Header("Content-Type", "text/event-stream")
	ctx.Writer.WriteHeaderNow()
	failure := types.WithOpenAIError(types.OpenAIError{Type: "server_error", Message: raw}, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	failure.SetMessage(common.MessageWithRequestId(raw, ctx.GetString(common.RequestIdKey)))
	channel := types.NewChannelError(19, 1, "fixture", false, "", false)
	AppendRequestFailureAttempt(ctx, *channel, failure)
	fields := finalFailureFields(test, ctx, failure)
	require.Equal(test, "unavailable", fields["failure_category"])
	require.Equal(test, "模型服务暂时过载", fields["failure_reason"])
	require.Equal(test, "请稍后重试。如果已经收到部分内容，请先检查结果，避免重复提交。", fields["failure_hint"])
	require.Equal(test, "unknown_error", fields["error_code"])
	require.EqualValues(test, 200, fields["http_status"])
	require.Len(test, fields["admin_info"].(map[string]any)["attempts"], 1)
	require.True(test, types.IsSkipRetryError(failure))
	require.False(test, ShouldRetryChannelError(ctx, failure, 5))
	publicLogs, readErr := model.GetLogByTokenId(ctx.GetInt("token_id"))
	require.NoError(test, readErr)
	require.Len(test, publicLogs, 1)
	require.True(test, publicLogs[0].IsStream)
	require.Equal(test, fields["failure_reason"], publicLogs[0].Content)
	require.NotContains(test, publicLogs[0].Other, raw)
}

func TestUpstreamOverloadRequiresExplicitProviderEvidence(test *testing.T) {
	const raw = "Our servers are currently overloaded. Please try again later."
	const overloaded = "模型服务暂时过载"
	const generic = "当前模型服务暂不可用"
	for _, scenario := range []struct {
		name       string
		failure    *types.NewAPIError
		wireStatus int
		want       string
	}{
		{"message only", types.WithOpenAIError(types.OpenAIError{Message: raw}, 503), 200, overloaded},
		{"explicit provider code", types.WithOpenAIError(types.OpenAIError{Code: "server_is_overloaded", Message: "Capacity unavailable"}, 503), 503, overloaded},
		{"explicit CPU message", types.WithOpenAIError(types.OpenAIError{Message: "System CPU overloaded (current: 99.5%)"}, 503), 503, overloaded},
		{"generic type only", types.WithOpenAIError(types.OpenAIError{Type: "service_unavailable_error", Message: "Service unavailable"}, 503), 503, generic},
		{"unknown code only", types.WithOpenAIError(types.OpenAIError{Code: "unknown_error", Message: "Please try again later."}, 503), 200, generic},
		{"quoted phrase", types.WithOpenAIError(types.OpenAIError{Message: "Expected field: servers are currently overloaded"}, 503), 503, generic},
		{"non-503 status", types.WithOpenAIError(types.OpenAIError{Message: raw}, 502), 502, "请求处理失败"},
		{"mapped to 503", types.WithOpenAIError(types.OpenAIError{Message: raw}, 503), 504, generic},
		{"local after an earlier attempt", types.NewErrorWithStatusCode(errors.New(raw), "unknown_error", 503), 0, generic},
		{"local OpenAI-shaped override", relaycommon.NewAPIErrorFromParamOverride(&relaycommon.ParamOverrideReturnError{StatusCode: 503, Message: raw}), 0, generic},
		{"private pool code", types.WithOpenAIError(types.OpenAIError{Code: "account_pool_exhausted", Message: raw}, 503), 200, types.ModelBusyMessage},
	} {
		test.Run(scenario.name, func(test *testing.T) {
			scenario.failure.UpstreamStatusCode = scenario.wireStatus
			_, reason, _ := describeRequestFailure(scenario.failure, true)
			require.Equal(test, scenario.want, reason)
		})
	}
}

func TestUpstreamOverloadRetrySignalsRemainIndependentOfLogAdvice(test *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	for _, providerError := range []types.OpenAIError{
		{Message: "Our servers are currently overloaded. Please try again later."},
		{Type: "service_unavailable_error", Message: "Maintenance"},
		{Code: "server_is_overloaded"},
		{Message: "system cpu overloaded"},
	} {
		failure := types.WithOpenAIError(providerError, http.StatusServiceUnavailable)
		require.True(test, IsRetryableUpstreamOverloadError(failure))
		require.True(test, ShouldRetryChannelError(ctx, failure, 1))
		require.False(test, ShouldRetryChannelError(ctx, failure, 0))
		types.ErrOptionWithSkipRetry()(failure)
		require.False(test, IsRetryableUpstreamOverloadError(failure))
		require.False(test, ShouldRetryChannelError(ctx, failure, 1))
	}
	require.False(test, IsRetryableUpstreamOverloadError(types.WithOpenAIError(types.OpenAIError{Message: "Maintenance"}, http.StatusServiceUnavailable)))
}

func TestFinalFailureOmitsRecoveredRetryButKeepsFinalDiagnostics(t *testing.T) {
	ctx := failureLogContext(t)
	channel := *types.NewChannelError(19, 1, "private-channel", false, "secret-channel-key", false)
	for i := 0; i < 7; i++ {
		AppendRequestFailureAttempt(ctx, channel, types.NewErrorWithStatusCode(fmt.Errorf("attempt %d", i), "upstream_error", 502))
	}
	RecordFinalRequestFailure(ctx, time.Second)
	var count int64
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Count(&count).Error)
	require.Zero(t, count, "successful retry must not create a failure row")
	MarkRequestFailure(ctx, types.NewErrorWithStatusCode(fmt.Errorf("unavailable"), "get_channel_failed", 503))
	RecordFinalRequestFailure(ctx, time.Second)
	var row model.Log
	require.NoError(t, model.LOG_DB.First(&row).Error)
	other, err := common.StrToMap(row.Other)
	require.NoError(t, err)
	require.Len(t, other["admin_info"].(map[string]interface{})["attempts"], 5)
	require.NotContains(t, row.Other, "secret-channel-key")
}

func TestFinalFailureCapturesLocalCooldownAndHonorsDisabledSetting(t *testing.T) {
	ctx := failureLogContext(t)
	err := types.NewErrorWithStatusCode(fmt.Errorf("cooldown"), "content_safety_cooldown", 429, types.ErrOptionWithNoRecordErrorLog())
	err.RetryAfter = 3 * time.Second
	MarkRequestFailure(ctx, err)
	constant.ErrorLogEnabled = false
	RecordFinalRequestFailure(ctx, time.Second)
	constant.ErrorLogEnabled = true
	RecordFinalRequestFailure(ctx, time.Second)
	var rows []model.Log
	require.NoError(t, model.LOG_DB.Find(&rows).Error)
	require.Len(t, rows, 1)
	other, e := common.StrToMap(rows[0].Other)
	require.NoError(t, e)
	require.EqualValues(t, 3, other["retry_after_seconds"])
	require.Equal(t, "content_policy", other["failure_category"])
}

func TestDescribeClientCancellation(t *testing.T) {
	err := types.NewErrorWithStatusCode(fmt.Errorf("client canceled while receiving responses stream"), types.ErrorCodeDoRequestFailed, 500)
	category, reason, _ := describeRequestFailure(err, true)
	require.Equal(t, "client_canceled", category)
	require.Equal(t, "客户端连接中断", reason)
}

func TestFinalFailureKeepsUnbilledUsageSnapshotOnlyInAdminDiagnostics(t *testing.T) {
	ctx := failureLogContext(t)
	usage := &dto.Usage{PromptTokens: 41093, CompletionTokens: 1, TotalTokens: 41094,
		InputTokensEstimated: true, InterruptedOutput: true, WebSearchRequests: 2}
	CaptureUnbilledRequestUsage(nil, usage)
	CaptureUnbilledRequestUsage(ctx, nil)
	CaptureUnbilledRequestUsage(ctx, usage)
	usage.PromptTokens = 999 // Later mutations must not change the diagnostic snapshot.
	MarkRequestFailure(ctx, types.NewErrorWithStatusCode(fmt.Errorf("upstream unavailable"), "upstream_error", 500))
	RecordFinalRequestFailure(ctx, time.Second)
	var row model.Log
	require.NoError(t, model.LOG_DB.Where("request_id = ?", "req-stream-failure").First(&row).Error)
	require.Equal(t, model.LogTypeError, row.Type)
	require.Zero(t, row.Quota)
	require.Zero(t, row.PromptTokens)
	require.Zero(t, row.CompletionTokens)
	other, err := common.StrToMap(row.Other)
	require.NoError(t, err)
	require.NotContains(t, other, "unbilled_usage")
	diagnostics := other["admin_info"].(map[string]interface{})["unbilled_usage"].(map[string]interface{})
	require.EqualValues(t, 41093, diagnostics["prompt_tokens"])
	require.EqualValues(t, 1, diagnostics["completion_tokens"])
	require.EqualValues(t, 41094, diagnostics["total_tokens"])
	require.EqualValues(t, 2, diagnostics["web_search_requests"])
	require.Equal(t, true, diagnostics["input_tokens_estimated"])
	require.Equal(t, true, diagnostics["interrupted_output"])
	require.Equal(t, false, diagnostics["charged"])
}

func TestVideoFileFailureLogKeepsStreamStatusAndSpecificAdvice(t *testing.T) {
	ctx := failureLogContext(t)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	ctx.Set(RequestLogStreamKey, true)
	ctx.Header("Content-Type", "text/event-stream")
	ctx.Writer.WriteHeaderNow()
	err := types.WithOpenAIError(types.OpenAIError{Type: "invalid_request_error", Code: "invalid_value", Param: "input_file.file_data", Message: "Unsupported MIME type video/mp4 in input_file.file_data"}, 400)
	err.UpstreamStatusCode = 200
	MarkRequestFailure(ctx, err)
	RecordFinalRequestFailure(ctx, time.Second)
	var row model.Log
	require.NoError(t, model.LOG_DB.Where("request_id = ?", "req-stream-failure").First(&row).Error)
	details, parseErr := common.StrToMap(row.Other)
	require.NoError(t, parseErr)
	require.Equal(t, "unsupported_video", details["failure_category"])
	require.Equal(t, "上游不支持此视频提交格式", row.Content)
	require.EqualValues(t, 200, details["http_status"])
	require.EqualValues(t, 400, details["status_code"])
	require.Equal(t, "invalid_value", details["error_code"], "preserve upstream error code")
	require.NotContains(t, details["failure_hint"], "稍后重试")
}

func TestAccountPoolErrorPublicAndAdminLogs(t *testing.T) {
	ctx := failureLogContext(t)
	raw := "No available accounts: no available accounts"
	failure := types.WithOpenAIError(types.OpenAIError{Message: raw, Code: "account_pool_exhausted"}, 400)
	channel := types.NewChannelError(19, 1, "private-channel", false, "", false)
	AppendRequestFailureAttempt(ctx, *channel, failure)
	ctx.Writer.WriteHeaderNow()
	MarkRequestFailure(ctx, failure)
	RecordFinalRequestFailure(ctx, time.Second)
	var row model.Log
	require.NoError(t, model.LOG_DB.Where("request_id = ?", ctx.GetString(common.RequestIdKey)).First(&row).Error)
	require.Equal(t, types.ModelBusyMessage, row.Content)
	details, e := common.StrToMap(row.Other)
	require.NoError(t, e)
	admin := details["admin_info"].(map[string]any)
	require.Equal(t, raw, admin["error_message"])
	require.Contains(t, admin, "attempts")
	require.Equal(t, "unavailable", details["error_code"])
	require.EqualValues(t, 200, details["http_status"])
	require.EqualValues(t, 400, details["status_code"])
	rows, e := model.GetLogByTokenId(7)
	require.NoError(t, e)
	require.Len(t, rows, 1)
	require.NotContains(t, rows[0].Other, raw)
	require.NotContains(t, rows[0].Other, "account_pool_exhausted")
	require.NotContains(t, rows[0].Other, "admin_info")
}

func TestRouteErrorPreservesAdminEvidence(t *testing.T) {
	ctx := failureLogContext(t)
	const raw = "分组 private-group 下模型 demo 无可用渠道（distributor） (request id: vendor-id)"
	apiErr := types.WithOpenAIError(types.OpenAIError{Code: "model_not_found", Message: raw}, 503)
	ch := types.NewChannelError(19, 1, "fixture", false, "", false)
	AppendRequestFailureAttempt(ctx, *ch, apiErr)
	MarkRequestFailure(ctx, apiErr)
	ctx.Writer.WriteHeader(503)
	RecordFinalRequestFailure(ctx, time.Second)
	var row model.Log
	require.NoError(t, model.LOG_DB.Where("request_id = ?", ctx.GetString(common.RequestIdKey)).First(&row).Error)
	require.Equal(t, types.ModelUnavailableMessage, row.Content)
	data, err := common.StrToMap(row.Other)
	require.NoError(t, err)
	admin := data["admin_info"].(map[string]any)
	require.Equal(t, "model_not_found", admin["error_code"])
	require.Equal(t, raw, admin["error_message"])
	require.Contains(t, admin, "attempts")
	rows, err := model.GetLogByTokenId(7)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, types.ModelUnavailableMessage, rows[0].Content)
	require.Contains(t, rows[0].Other, `"status_code":503`)
	require.NotContains(t, rows[0].Other, "vendor-id")
	require.NotContains(t, rows[0].Other, "private-group")
	require.NotContains(t, rows[0].Other, "model_not_found")
}
