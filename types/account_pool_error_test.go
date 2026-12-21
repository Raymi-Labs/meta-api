package types

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestAccountPoolErrorPublicProjection(t *testing.T) {
	for _, status := range []int{400, 429, 503} {
		for _, raw := range []string{"No available accounts: no available accounts", "No available accounts for this request. Please retry later.", "暂无可用账号，请稍后重试", "account resource temporarily empty"} {
			code := "unknown_error"
			if raw == "account resource temporarily empty" {
				code = "account_pool_exhausted"
			}
			for _, original := range []*NewAPIError{WithOpenAIError(OpenAIError{Type: "server_error", Code: code, Message: raw, Param: "private-param", Metadata: []byte(`{"debug":"private-extension"}`)}, status), WithClaudeError(ClaudeError{Type: code, Message: raw}, status)} {
				before := original.Error()
				original.SetMessage(common.MessageWithRequestId(before, "local-id"))
				client := original.ForClient("local-id")
				require.NotSame(t, original, client)
				require.Equal(t, status, client.StatusCode)
				require.Contains(t, original.Error(), raw)
				require.Equal(t, ErrorCode(code), original.GetErrorCode())
				for _, wire := range []any{client.ToClaudeError(), client.ToOpenAIError()} {
					payload, err := common.Marshal(wire)
					require.NoError(t, err)
					require.Contains(t, string(payload), ModelBusyMessage)
					require.Contains(t, string(payload), "local-id")
					for _, secret := range []string{raw, "private-extension", "private-param", "account_pool_exhausted"} {
						require.NotContains(t, string(payload), secret)
					}
				}
			}
		}
	}
	for _, raw := range []string{"account balance insufficient", "invalid tool_choice", "invalid argument: expected 'No available accounts'", "no available accounting information", "no available account balance", "no available account credits", "无可用账户余额", "用户账户额度不足", "invalid API key", "rate limit exceeded for account", "upstream timed out", "user exceeded token quota"} {
		original := WithOpenAIError(OpenAIError{Message: raw}, 400)
		require.Same(t, original, original.ForClient("r"))
	}
}

func TestPublicRelayFailure(t *testing.T) {
	for _, status := range []int{400, 401, 403, 429, 502, 504} {
		for _, e := range []*NewAPIError{
			WithOpenAIError(OpenAIError{Type: "upstream_private", Code: "fixture-secret", Param: "supplier", Message: "Too many requests for team fixture-secret and model grok-imagine-image. 0/0", Metadata: []byte(`{"private":"fixture-secret"}`)}, status),
			WithClaudeError(ClaudeError{Type: "upstream_error", Message: "上游 fixture-secret"}, status),
		} {
			before := e.Error()
			client := e.ForProviderClient("site-id")
			require.Equal(t, status, client.StatusCode)
			require.Equal(t, before, e.Error())
			for _, wire := range []any{client.ToOpenAIError(), client.ToClaudeError()} {
				raw, err := common.Marshal(wire)
				require.NoError(t, err)
				for _, s := range []string{"上游", "upstream", "supplier", "fixture-secret", "0/0"} {
					require.NotContains(t, string(raw), s)
				}
				require.Contains(t, string(raw), "site-id")
				if status == 429 {
					require.Contains(t, string(raw), "稍后")
				}
			}
		}
	}
}
