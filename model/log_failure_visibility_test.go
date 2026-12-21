package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
)

func TestFailureLogsKeepPublicDiagnosticsAndIsolateUsers(t *testing.T) {
	db := setupLogQueryTestDB(t)
	for _, uid := range []int{1, 2} {
		require.NoError(t, db.Create(&Log{UserId: uid, Type: LogTypeError, ChannelId: 19, RequestId: "req-failure", Content: "raw upstream secret", Other: `{"request_failure":true,"failure_reason":"请求处理失败","failure_hint":"请稍后重试","http_status":200,"status_code":400,"error_code":"content_policy","channel_name":"private-channel","channel_id":19,"upstream":{"url":"https://private.example"},"admin_info":{"error_message":"private detail","preconsume":{"estimated_quota":536742306,"policy":"bounded_chat_wallet"}}}`}).Error)
	}
	logs, total, err := GetUserLogs(1, LogTypeError, 0, 0, "", "", 0, 10, "", "req-failure")
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, logs, 1)
	require.Equal(t, 1, logs[0].UserId)
	require.Zero(t, logs[0].ChannelId)
	require.Equal(t, "请求处理失败", logs[0].Content)
	require.NotContains(t, logs[0].Other, "private")
	require.NotContains(t, logs[0].Other, "preconsume")
	other, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	require.EqualValues(t, 200, other["http_status"])
	require.EqualValues(t, 400, other["status_code"])
	var stored Log
	require.NoError(t, db.Where("user_id = ?", 1).First(&stored).Error)
	require.Contains(t, stored.Other, "preconsume")
	require.Contains(t, stored.Other, "private detail", "user redaction must not change administrator diagnostics")
	require.NoError(t, db.Create(&Log{UserId: 1, Type: LogTypeError, Content: "legacy credential", Other: `{"channel_name":"private-channel","upstream":{"url":"https://private.example"},"status_code":502}`}).Error)
	logs, _, err = GetUserLogs(1, LogTypeError, 0, 0, "", "", 0, 10, "", "")
	require.NoError(t, err)
	for _, log := range logs {
		require.NotContains(t, log.Content, "credential")
		require.NotContains(t, log.Other, "private")
	}
}

func TestAccountPoolErrorHistoricalPublicCode(t *testing.T) {
	row := &Log{Type: LogTypeError, Other: `{"request_failure":true,"error_code":"account_pool_exhausted","failure_reason":"请求受到限流或并发限制","status_code":429}`}
	formatUserLogs([]*Log{row}, 0)
	require.Equal(t, types.ModelBusyMessage, row.Content)
	require.NotContains(t, row.Other, "account_pool_exhausted")
	require.Contains(t, row.Other, `"status_code":429`)
}

func TestLegacyRouteFailureOnlyUsesFinalError(t *testing.T) {
	const raw = `分组 private-group 下模型 demo 无可用渠道（distributor） (request id: vendor-id)`
	for _, tc := range []struct{ other, want, code string }{
		{`{"request_failure":true,"error_code":"model_not_found","failure_reason":"当前模型服务暂不可用","status_code":503,"admin_info":{"error_message":"` + raw + `"}}`, types.ModelUnavailableMessage, "unavailable"},
		{`{"request_failure":true,"error_code":"model_not_found","failure_reason":"` + raw + `","failure_hint":"vendor-id"}`, types.ModelUnavailableMessage, "unavailable"},
		{`{"request_failure":true,"error_code":"model_not_found","failure_reason":"未找到模型","admin_info":{"attempts":[{"message":"` + raw + `"}]}}`, "未找到模型", "model_not_found"},
	} {
		row := &Log{Type: LogTypeError, Content: raw, Other: tc.other}
		formatUserLogs([]*Log{row}, 0)
		require.Equal(t, tc.want, row.Content)
		require.Contains(t, row.Other, `"error_code":"`+tc.code+`"`)
		require.NotContains(t, row.Other, "private-group")
		require.NotContains(t, row.Other, "vendor-id")
	}
}

func TestUserFailurePrivacy(t *testing.T) {
	for _, category := range []string{"upstream_auth", "upstream_stream_break", "upstream_error", "rate_limit", "sampling_parameter", "fixture-secret"} {
		row := &Log{Type: LogTypeError, Content: "上游错误", Other: `{"request_failure":true,"failure_category":"` + category + `","failure_reason":"上游 fixture-secret","failure_hint":"联系上游渠道","error_code":"upstream:fixture-secret","retry_after_seconds":75}`}
		formatUserLogs([]*Log{row}, 0)
		for _, s := range []string{"上游", "渠道", "upstream", "fixture-secret"} {
			require.NotContains(t, row.Content+row.Other, s)
		}
		require.Contains(t, row.Other, `"retry_after_seconds":75`)
	}
}
