package relay

import (
	"errors"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	grouphealth "github.com/QuantumNous/new-api/pkg/group_health"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
)

func TestThinkingSignatureStatusBoundaries(t *testing.T) {
	const sig = "messages.0.content.0: Invalid `signature` in `thinking` block"
	for _, tc := range []struct {
		name, typ, msg string
		status         int
		edit           func(*relaycommon.RelayInfo, *types.NewAPIError)
		mapping        string
		want           int
		marked         bool
	}{
		{"gateway-rewritten", "api_error", sig, 500, nil, "", 500, false},
		{"indexed", "api_error", sig, 500, nil, "", 400, true},
		{"legacy 400 placeholder", "<nil>", "status_code=400, ***.***.content.0: Invalid `signature` in `thinking` block (request id: hop1) (request id: hop2)", 400, nil, "", 400, true},
		{"legacy 500 placeholder", "<nil>", sig, 500, nil, "", 500, false},
		{"block_binding", "invalid_request_error", sig + `. The block is bound to a different conversation. Remove the block, or set ` + "`thinking.block_binding.prefix_mismatch_behavior`" + ` to "drop_block". (request id: abc-123)`, 400, nil, "", 400, true},
		{"wrapped", "server_error", "status_code=500, ***.***.content.0: Invalid `signature` in `thinking` block (request id: abc-123)", 500, nil, "", 400, true},
		{"unrelated override", "api_error", sig, 500, nil, `{"429":"503"}`, 400, true},
		{"explicit override", "api_error", sig, 500, nil, `{"500":"502"}`, 502, false},
		{"real 503", "api_error", sig, 503, nil, "", 503, false},
		{"rate limit", "api_error", sig, 429, nil, "", 429, false},
		{"authentication", "authentication_error", sig, 500, nil, "", 500, false},
		{"auth code", "api_error", sig, 500, func(_ *relaycommon.RelayInfo, e *types.NewAPIError) {
			v := e.RelayError.(types.OpenAIError)
			v.Code = "invalid_api_key"
			e.RelayError = v
		}, "", 500, false},
		{"ordinary server fault", "server_error", "signature verifier unavailable", 500, nil, "", 500, false},
		{"quoted text", "api_error", "upstream traceback: " + sig, 500, nil, "", 500, false},
		{"trailing text", "invalid_request_error", sig + "; internal error", 500, nil, "", 500, false},
		{"wrong index", "invalid_request_error", "messages.1.content.0: Invalid `signature` in `thinking` block", 500, nil, "", 500, false},
		{"wrong block", "invalid_request_error", "***.***.content.1: Invalid `signature` in `thinking` block", 500, nil, "", 500, false},
		{"user message", "invalid_request_error", sig, 500, func(i *relaycommon.RelayInfo, _ *types.NewAPIError) {
			i.Request.(*dto.ClaudeRequest).Messages[0].Role = "user"
		}, "", 500, false},
		{"unsigned", "invalid_request_error", sig, 500, func(i *relaycommon.RelayInfo, _ *types.NewAPIError) {
			i.Request.(*dto.ClaudeRequest).Messages[0].Content = []dto.ClaudeMediaMessage{{Type: "thinking"}}
		}, "", 500, false},
		{"absent request", "invalid_request_error", sig, 500, func(i *relaycommon.RelayInfo, _ *types.NewAPIError) { i.Request = nil }, "", 500, false},
		{"foreign adapter", "invalid_request_error", sig, 500, func(i *relaycommon.RelayInfo, _ *types.NewAPIError) { i.ApiType = constant.APITypeOpenAI }, "", 500, false},
		{"untrusted provenance", "invalid_request_error", sig, 500, func(_ *relaycommon.RelayInfo, e *types.NewAPIError) { e.UpstreamStatusCode = 0 }, "", 500, false},
		{"forged public code", "invalid_request_error", "billing service unavailable", 500, nil, "", 500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{ApiType: constant.APITypeAnthropic}, Request: &dto.ClaudeRequest{Messages: []dto.ClaudeMessage{{Role: "assistant", Content: []dto.ClaudeMediaMessage{{Type: "thinking", Signature: "fixture"}}}}}}
			e := types.WithOpenAIError(types.OpenAIError{Type: tc.typ, Message: tc.msg}, tc.status)
			e.UpstreamStatusCode = tc.status
			if tc.edit != nil {
				tc.edit(info, e)
			}
			setClaudeFinalErrorStatus(info, &http.Response{StatusCode: tc.status}, e, tc.mapping, tc.name != "gateway-rewritten")
			require.Equal(t, tc.want, e.StatusCode)
			require.Equal(t, tc.marked, e.IsThinkingSignatureRejection())
			require.Equal(t, tc.marked, types.ClassifyFailure(e) == types.FailureUserRequest)
			require.Equal(t, tc.marked, types.IsSkipRetryError(e))
			require.Equal(t, tc.marked, grouphealth.OutcomeForError(e) == grouphealth.OutcomeUserError)
			if tc.marked {
				require.Equal(t, tc.msg, e.Error())
				require.NotContains(t, e.ForClient("local").ToClaudeError().Message, "request id: abc-123")
			}
			local := types.NewErrorWithStatusCode(errors.New(tc.msg), "invalid_request_error", 500)
			require.False(t, nativeThinkingSignatureRejected(info, &http.Response{StatusCode: 200}, local))
		})
	}
}
