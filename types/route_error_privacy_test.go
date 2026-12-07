package types

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestRouteErrorPublicProjection(t *testing.T) {
	for _, tc := range []struct {
		code, msg string
		private   bool
	}{
		{"model_not_found", "status_code=503, 分组 private-group 下模型 demo 无可用渠道（distributor） (request id: vendor-id)", true},
		{"model_not_found", "No available channel for model demo under group private-group (distributor) (request id: vendor-id)", true},
		{"model_not_found", "当前分组 private-group 下对于模型 demo 无可用渠道 (distributor)", true},
		{"invalid_request_error", "分组 x 下模型 y 无可用渠道参数定义", false},
		{"model_not_found", "分組 private-group 下模型 demo 無可用管道（distributor）", true},
		{"no_available_channel", "arbitrary private diagnostics", true},
		{"get_channel_failed", "获取分组 private-group 下模型 demo 的可用渠道失败（capacity）: database info", true},
		{"get_channel_failed", "分组 private-group 下模型 demo 的可用渠道不存在（retry）", true},
		{"get_channel_failed", "Failed to get available channel for model demo under group private-group (distributor): db", true},
		{"unknown_error", "无可用渠道，请稍后重试", true},
		{"unknown_error", "No available channels", true},
		{"model_not_found", "Model demo does not exist", false},
		{"bad_response_status_code", "service maintenance", false},
		{"get_channel_failed", "channel capacity wait queue is full, please retry later", false},
		{"invalid_request_error", "Invalid argument: expected 'no available channels'", false},
		{"invalid_request_error", "no available channel bandwidth for requested audio", false},
	} {
		t.Run(tc.msg, func(t *testing.T) {
			for _, err := range []*NewAPIError{WithOpenAIError(OpenAIError{Type: "server_error", Code: tc.code, Message: tc.msg, Param: "private-param"}, 503), WithClaudeError(ClaudeError{Type: tc.code, Message: tc.msg}, 503)} {
				client := err.ForClient("local-id")
				if !tc.private {
					require.Same(t, err, client)
					continue
				}
				require.NotSame(t, err, client)
				require.Equal(t, err.StatusCode, client.StatusCode)
				require.Equal(t, tc.msg, err.Error())
				for _, wire := range []any{client.ToOpenAIError(), client.ToClaudeError()} {
					data, e := common.Marshal(wire)
					require.NoError(t, e)
					require.Contains(t, string(data), "当前模型服务暂不可用")
					require.Contains(t, string(data), "local-id")
					for _, s := range []string{"private-", "vendor-id", "distributor", tc.msg} {
						require.NotContains(t, string(data), s)
					}
				}
			}
		})
	}
}
