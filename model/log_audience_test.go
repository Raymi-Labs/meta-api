package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestUserLogAudienceIsIndependentOfModelAndType(t *testing.T) {
	const raw = `{
		"channel_id": 94631,
		"channel_name": "PRIVATE",
		"admin_info": {"use_channel": [94631]},
		"responses_auto_continue": {"from_channel": 94631, "to_channel": 94632},
		"unknown_extension": [{"channel": 94631}],
		"is_model_mapped": true,
		"upstream_model_name": "gpt-PRIVATE",
		"response_model": {"upstream": "PRIVATE"},
		"request_path": "/v1/responses",
		"error_message": "PRIVATE",
		"reason": "PRIVATE",
		"stream_status": {"status": "error", "end_reason": "timeout", "end_error": "PRIVATE", "error_count": 1},
		"model_price": {"channel": 94631},
		"task_billing": {"kind": "video_expression", "charged_quota": 42, "channel": 94631},
		"tiered_params": {"len": 12, "p": 12, "debug": "PRIVATE"},
		"cache_tokens": 5,
		"group_ratio": 0.5,
		"subscription_post_delta": -2,
		"request_failure": true,
		"failure_category": "rate_limit"
	}`
	for _, name := range []string{"gpt-6.1-terra", "codex", "claude", "gemini-2.5-pro", "custom", ""} {
		for _, typ := range []int{LogTypeUnknown, LogTypeConsume, LogTypeRefund, LogTypeError, LogTypeManage, LogTypeSystem, LogTypeTopup, 99} {
			row := &Log{Type: typ, ChannelId: 94631, ChannelName: "PRIVATE", ModelName: name, RequestId: "local-request", Quota: 42, Other: raw, Content: "PRIVATE 94631"}
			formatUserLogs([]*Log{row}, 20)
			require.Zero(t, row.ChannelId, "%s type %d", name, typ)
			require.Empty(t, row.ChannelName)
			require.Equal(t, 21, row.Id)
			require.Equal(t, name, row.ModelName)
			require.Equal(t, "local-request", row.RequestId)
			require.Equal(t, 42, row.Quota)
			for _, marker := range []string{"94631", "94632", "PRIVATE", "is_model_mapped", "admin_info"} {
				require.NotContains(t, row.Other+row.Content, marker)
			}
			if typ == LogTypeConsume {
				fields, err := common.StrToMap(row.Other)
				require.NoError(t, err)
				require.Equal(t, 0.5, fields["group_ratio"])
				require.EqualValues(t, -2, fields["subscription_post_delta"])
				require.EqualValues(t, 5, fields["cache_tokens"])
				require.NotContains(t, fields, "model_price")
				require.Equal(t, map[string]any{"status": "error", "end_reason": "timeout", "error_count": float64(1)}, fields["stream_status"])
				require.Equal(t, map[string]any{"kind": "video_expression", "charged_quota": float64(42)}, fields["task_billing"])
				require.Equal(t, map[string]any{"p": float64(12), "len": float64(12)}, fields["tiered_params"])
			}
		}
	}
}

func TestUserLogLegacyProjection(t *testing.T) {
	rows := []*Log{
		{Type: LogTypeConsume, PromptTokens: 12, Other: `{"claude":true,"cache_tokens":4,"billing_mode":"tiered_expr","tiered_params":{"len":12},"request_conversion":["Claude Messages","OpenAI Compatible"]}`},
		{Type: LogTypeConsume, ChannelId: 94631, Other: `{"channel":94631,`, Content: "渠道 94631 连接中断"},
		{Type: LogTypeRefund, Content: "发票申请（ID 7）被驳回，退还手续费 500 额度"},
		{Type: LogTypeSystem, Other: `{"pulse_reward":{"quota_delta":8,"source_ref":"bonus","channel":94631}}`},
	}
	formatUserLogs(rows, 0)
	require.Contains(t, rows[0].Other, `"prompt_tokens_semantic":"inclusive"`)
	require.NotContains(t, rows[0].Other, "request_conversion")
	require.Zero(t, rows[1].ChannelId)
	require.NotContains(t, rows[1].Other+rows[1].Content, "94631")
	require.Contains(t, rows[2].Content, "退还手续费 500")
	require.JSONEq(t, `{"pulse_reward":{"quota_delta":8,"source_ref":"bonus"}}`, rows[3].Other)
}

func TestUserLogPublicBillingNotes(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"大小 1024x1024, 请求品质 hd, 生成数量 2, PRIVATE 94631", "大小 1024x1024, 请求品质 hd, 生成数量 2"},
		{"大小 1024x1024 PRIVATE 94631, 生成数量 2", "生成数量 2"},
		{"web_search 调用 3 次，花费 200, PRIVATE 94631", "web_search 调用 3 次，花费 200"},
		{"模型价格 0.75，分组倍率 1.20, 语音合成累计用量；每连接结算一次；任务未完整结束，仅结算已确认用量", "模型价格 0.75，分组倍率 1.20, 语音合成累计用量；每连接结算一次；任务未完整结束，仅结算已确认用量"},
		{"上游没有返回计费信息，无法扣费（可能是上游超时） PRIVATE", "未收到计费信息，未扣费"},
	} {
		require.Equal(t, tc.want, publicConsumptionNote(tc.raw))
	}
	log := &Log{Type: LogTypeSystem, Content: "查看渠道密钥信息 (渠道ID: 94631)"}
	formatUserLogs([]*Log{log}, 0)
	require.Equal(t, "查看渠道密钥信息", log.Content)
}
