package relay

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestStripThinkingSignatures(t *testing.T) {
	for _, tc := range []struct {
		name         string
		input        string
		wantErr      error
		wantStripped bool
	}{
		{
			name: "strips_thinking_in_assistant",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "hi"},
					{"role": "assistant", "content": [
						{"type": "thinking", "thinking": "I think", "signature": "sig123"},
						{"type": "text", "text": "hello"}
					]}
				]
			}`,
			wantStripped: true,
		},
		{
			name: "strips_redacted_thinking",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "hi"},
					{"role": "assistant", "content": [
						{"type": "redacted_thinking", "data": "encrypted"},
						{"type": "text", "text": "hello"}
					]}
				]
			}`,
			wantStripped: true,
		},
		{
			name: "preserves_text_blocks",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "hi"},
					{"role": "assistant", "content": [
						{"type": "thinking", "thinking": "I think", "signature": "sig"},
						{"type": "text", "text": "result"}
					]}
				]
			}`,
			wantStripped: true,
		},
		{
			name: "no_change_without_thinking",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "hi"},
					{"role": "assistant", "content": [{"type": "text", "text": "hello"}]}
				]
			}`,
			wantStripped: false,
		},
		{
			name: "skips_user_messages",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": [{"type": "thinking", "thinking": "user thinking"}]},
					{"role": "assistant", "content": [{"type": "text", "text": "ok"}]}
				]
			}`,
			wantStripped: false,
		},
		{
			name: "handles_multiple_assistant_turns",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "q1"},
					{"role": "assistant", "content": [
						{"type": "thinking", "thinking": "t1", "signature": "s1"},
						{"type": "text", "text": "a1"}
					]},
					{"role": "user", "content": "q2"},
					{"role": "assistant", "content": [
						{"type": "thinking", "thinking": "t2", "signature": "s2"},
						{"type": "text", "text": "a2"}
					]}
				]
			}`,
			wantStripped: true,
		},
		{
			name: "refuses_empty_assistant_content",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "q1"},
					{"role": "assistant", "content": [
						{"type": "thinking", "thinking": "only thinking", "signature": "s1"}
					]},
					{"role": "user", "content": "q2"}
				]
			}`,
			wantErr: errStripThinkingLeavesEmptyContent,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := []byte(tc.input)
			got, err := stripThinkingSignatures(input)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.True(t, bytes.Equal(got, input), "input must remain unchanged on error")
				return
			}
			require.NoError(t, err)
			if tc.wantStripped {
				require.False(t, bytes.Equal(got, input), "expected JSON to change")
			} else {
				require.True(t, bytes.Equal(got, input), "expected JSON to be unchanged")
			}
			if tc.wantStripped {
				// Verify no thinking/redacted_thinking type remains and assistant content stays non-empty.
				var result map[string]any
				require.NoError(t, common.Unmarshal(got, &result))
				msgs, _ := result["messages"].([]any)
				for _, m := range msgs {
					msg, _ := m.(map[string]any)
					if msg["role"] != "assistant" {
						continue
					}
					content, _ := msg["content"].([]any)
					require.NotEmpty(t, content)
					for _, b := range content {
						block, _ := b.(map[string]any)
						bt, _ := block["type"].(string)
						require.NotEqual(t, "thinking", bt)
						require.NotEqual(t, "redacted_thinking", bt)
					}
				}
			}
		})
	}
}

func TestStripThinkingSignaturesPreservesToolHistory(t *testing.T) {
	const call = `{"type":"tool_use","id":"tool_one","name":"lookup","input":{"n":9007199254740993,"label":"thinking"}}`
	const result = `{"type":"tool_result","tool_use_id":"tool_one","content":"ok"}`
	const block = `{"type":"thinking","thinking":"","signature":"rejected"},`
	const request = `{"thinking":{"type":"adaptive"},"messages":[{"role":"assistant","content":[` + block + call + `]},` +
		`{"role":"user","content":[` + result + `] }]}`
	input := []byte(request)
	got, err := stripThinkingSignatures(input)
	require.NoError(t, err)
	require.Equal(t, strings.Replace(request, block, "", 1), string(got))
	require.Equal(t, request, string(input))
}

func TestTryHealClaudeInvalidThinkingSignatureBoundaries(t *testing.T) {
	oldPass := model_setting.GetGlobalSettings().PassThroughRequestEnabled
	model_setting.GetGlobalSettings().PassThroughRequestEnabled = false
	t.Cleanup(func() { model_setting.GetGlobalSettings().PassThroughRequestEnabled = oldPass })

	oldGlobalHeal := model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled
	require.True(t, oldGlobalHeal, "claude.thinking_signature_heal_enabled must default to true")
	t.Cleanup(func() { model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled = oldGlobalHeal })

	oldLog := constant.ErrorLogEnabled
	constant.ErrorLogEnabled = true
	t.Cleanup(func() { constant.ErrorLogEnabled = oldLog })

	const defaultRequest = `{"model":"claude-sonnet-5-5","thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"q1"},{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"sig-from-other-channel"},{"type":"text","text":"a1"}]},{"role":"user","content":"q2"}]}`
	const shiftedIndexRequest = `{"model":"claude-sonnet-5","thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"q0"},{"role":"user","content":"q1"},{"role":"assistant","content":[{"type":"thinking","thinking":"t","signature":"sig-shifted"},{"type":"text","text":"a1"}]},{"role":"user","content":"q2"}]}`
	const unsignedThinkingRequest = `{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"q1"},{"role":"assistant","content":[{"type":"thinking","thinking":"unsigned"},{"type":"text","text":"a1"}]},{"role":"user","content":"q2"}]}`
	const thinkingOnlyAssistantRequest = `{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"q1"},{"role":"assistant","content":[{"type":"thinking","thinking":"only","signature":"sig-1"}]},{"role":"user","content":"q2"}]}`

	const blockBindingMsg = `messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block. The block is bound to a different conversation. Remove the block, or set ` + "`thinking.block_binding.prefix_mismatch_behavior`" + ` to \"drop_block\". (request id: synthetic-request-A001)`

	for _, tc := range []struct {
		name, body, request, format, mapping                    string
		status, channelType                                     int
		keepalivePing, written, canceled, twice, transportError bool
		pass, globalPass                                        bool
		globalHealOff                                           bool
		channelHealMode                                         dto.CapabilityMode
		want, wantAfterKeepalive                                bool
	}{
		{
			name:  "direct_anthropic_400",
			body:  `{"type":"error","error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:  true,
			twice: true,
		},
		{
			name: "relay_request_id_and_wrapped_type",
			body: `{"error":{"type":"new_api_error","code":"unknown_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block (request id: synthetic-request-A001)"}}`,
			want: true,
		},
		{
			name: "relay_upstream_error_masked_index",
			body: `{"error":{"type":"upstream_error","message":"***.***.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block (request id: synthetic-request-A001)"}}`,
			want: true,
		},
		{
			name: "legacy_escaped_nil_type",
			body: `{"type":"error","error":{"type":"\u003cnil\u003e","message":"***.***.content.0: Invalid ` + "`signature` in `thinking` block" + ` (request id: hop-1)"}}`,
			want: true,
		},
		{
			name: "explicit_400_prefix",
			body: `{"type":"error","error":{"type":"invalid_request","message":"status_code=400, ***.***.content.0: Invalid ` + "`signature` in `thinking` block" + ` (request id: hop-1) (request id: hop-2)"}}`,
			want: true,
		},
		{
			name: "conflicting_prefix",
			body: `{"error":{"type":"invalid_request_error","message":"status_code=500, ***.***.content.0: Invalid ` + "`signature` in `thinking` block" + `"}}`,
		},
		{
			name: "placeholder_does_not_override_auth",
			body: `{"error":{"type":"<nil>","code":"invalid_api_key","message":"***.***.content.0: Invalid ` + "`signature` in `thinking` block" + `"}}`,
		},
		{
			name:   "wrapped_native_invalid_request",
			status: http.StatusInternalServerError,
			body:   `{"type":"error","error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature` in `thinking` block" + `"}}`,
			want:   true,
		},
		{
			name:    "wrapped_explicit_mapping",
			status:  http.StatusInternalServerError,
			mapping: `{"500":"502"}`,
			body:    `{"type":"error","error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature` in `thinking` block" + `"}}`,
		},
		{
			name:   "wrapped_server_error_is_not_a_request_rejection",
			status: http.StatusInternalServerError,
			body:   `{"type":"error","error":{"type":"api_error","message":"messages.1.content.0: Invalid ` + "`signature` in `thinking` block" + `"}}`,
		},
		{
			name:   "wrapped_invalid_request_with_conflicting_code",
			status: http.StatusInternalServerError,
			body:   `{"type":"error","error":{"type":"invalid_request_error","code":"rate_limit_error","message":"messages.1.content.0: Invalid ` + "`signature` in `thinking` block" + `"}}`,
		},
		{
			name:   "wrapped_request_with_output",
			status: http.StatusInternalServerError,
			body:   `{"type":"error","error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature` in `thinking` block" + `"},"usage":{"output_tokens":1}}`,
		},
		{
			name:   "wrapped_not_native",
			status: http.StatusInternalServerError,
			format: string(types.RelayFormatOpenAI),
			body:   `{"type":"error","error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature` in `thinking` block" + `"}}`,
		},
		{
			name: "anthropic_block_binding_hint",
			body: `{"error":{"type":"invalid_request_error","message":"` + blockBindingMsg + `"}}`,
			want: true,
		},
		{
			name:    "relay_shifted_message_index_with_signed_history",
			request: shiftedIndexRequest,
			body:    `{"error":{"type":"new_api_error","code":"unknown_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block (request id: synthetic-request-B002)"}}`,
			want:    true,
		},
		{
			name:               "after_pure_claude_keepalive_ping",
			body:               `{"error":{"type":"new_api_error","code":"unknown_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block (request id: synthetic-request-A001)"}}`,
			keepalivePing:      true,
			want:               true,
			wantAfterKeepalive: true,
		},
		{
			name:          "rejects_keepalive_on_non_claude_format",
			format:        string(types.RelayFormatOpenAI),
			body:          `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			keepalivePing: true,
			want:          false,
		},
		{
			name:    "rejects_output_already_written",
			body:    `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			written: true,
			want:    false,
		},
		{
			name: "rejects_authentication_error_type",
			body: `{"error":{"type":"authentication_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want: false,
		},
		{
			name: "rejects_invalid_api_key_code",
			body: `{"error":{"type":"api_error","code":"invalid_api_key","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want: false,
		},
		{
			name: "rejects_unrelated_message_index",
			body: "{\"error\":{\"type\":\"invalid_request_error\",\"message\":\"messages.2.content.0: Invalid `signature` in `thinking` block\"}}",
		},
		{
			name: "rejects_out_of_range_message_index",
			body: "{\"error\":{\"type\":\"upstream_error\",\"message\":\"messages.99.content.0: Invalid `signature` in `thinking` block\"}}",
		},
		{
			name:    "rejects_non_string_signature",
			request: strings.Replace(defaultRequest, `"sig-from-other-channel"`, "123", 1),
			body:    "{\"error\":{\"type\":\"upstream_error\",\"message\":\"***.***.content.0: Invalid `signature` in `thinking` block\"}}",
		},
		{
			name:    "rejects_unsigned_thinking_history",
			request: unsignedThinkingRequest,
			body:    `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:    false,
		},
		{
			name:    "rejects_thinking_only_assistant_message",
			request: thinkingOnlyAssistantRequest,
			body:    `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:    false,
		},
		{
			name:   "rejects_http_500",
			status: http.StatusInternalServerError,
			body:   `{"error":{"type":"api_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:   false,
		},
		{
			name:        "rejects_non_anthropic_channel",
			channelType: constant.ChannelTypeOpenAI,
			body:        `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:        false,
		},
		{
			name: "rejects_channel_passthrough",
			pass: true,
			body: `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want: false,
		},
		{
			name:       "rejects_global_passthrough",
			globalPass: true,
			body:       `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:       false,
		},
		{
			name:          "rejects_when_global_heal_disabled_and_channel_inherits",
			globalHealOff: true,
			body:          `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:          false,
		},
		{
			name:            "heals_when_global_disabled_but_channel_forces_enabled",
			globalHealOff:   true,
			channelHealMode: dto.CapabilityModeEnabled,
			body:            `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:            true,
		},
		{
			name:            "rejects_when_global_enabled_but_channel_forces_disabled",
			channelHealMode: dto.CapabilityModeDisabled,
			body:            `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:            false,
		},
		{
			name:            "passthrough_beats_channel_force_enabled",
			pass:            true,
			channelHealMode: dto.CapabilityModeEnabled,
			body:            `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:            false,
		},
		{
			name:            "global_passthrough_beats_channel_force_enabled",
			globalPass:      true,
			channelHealMode: dto.CapabilityModeEnabled,
			body:            `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:            false,
		},
		{
			name:     "rejects_canceled_context",
			canceled: true,
			body:     `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:     false,
		},
		{
			name:           "preserves_original_400_on_transport_error",
			transportError: true,
			body:           `{"error":{"type":"invalid_request_error","message":"messages.1.content.0: Invalid ` + "`signature`" + ` in ` + "`thinking`" + ` block"}}`,
			want:           false,
			twice:          true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil).WithContext(ctx)
			c.Set("status_code_mapping", tc.mapping)
			if tc.canceled {
				cancel()
			}
			var format types.RelayFormat = types.RelayFormatClaude
			if tc.format != "" {
				format = types.RelayFormat(tc.format)
			}
			if tc.keepalivePing {
				stop := helper.StartStreamKeepAlive(c, time.Hour, format)
				defer stop()
				require.NoError(t, helper.StreamPing(c, format))
				require.True(t, c.Writer.Written())
			}
			if tc.written {
				c.Writer.WriteHeaderNow()
			}
			status := tc.status
			if status == 0 {
				status = http.StatusBadRequest
			}
			chType := tc.channelType
			if chType == 0 {
				chType = constant.ChannelTypeAnthropic
			}
			reqJSON := []byte(defaultRequest)
			if tc.request != "" {
				reqJSON = []byte(tc.request)
			}

			body := &healTrackedBody{Reader: strings.NewReader(tc.body)}
			original := &http.Response{StatusCode: status, Body: body, Header: make(http.Header)}
			original.Header.Set("X-Oneapi-Request-Id", "upstream-sig-reject-1")
			final := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}
			adaptor := &claudeThinkingHealTestAdaptor{response: final}
			if tc.transportError {
				adaptor.err = fmt.Errorf("fixture network error")
				adaptor.response = nil
			}
			info := &relaycommon.RelayInfo{
				RelayFormat: format,
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelType:       chType,
					ApiType:           constant.APITypeAnthropic,
					ChannelId:         90102,
					UpstreamModelName: "claude-sonnet-5-5",
				},
			}
			info.ChannelSetting.PassThroughBodyEnabled = tc.pass
			info.ChannelSetting.ClaudeThinkingSignatureHealMode = tc.channelHealMode
			model_setting.GetGlobalSettings().PassThroughRequestEnabled = tc.globalPass
			model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled = !tc.globalHealOff
			t.Cleanup(func() {
				model_setting.GetGlobalSettings().PassThroughRequestEnabled = false
				model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled = true
			})

			got, healed := tryHealClaudeInvalidThinkingSignature(c, info, adaptor, reqJSON, original)
			require.Equal(t, tc.want, healed)
			if tc.want {
				require.Same(t, final, got)
				require.True(t, body.closed)
				require.Len(t, adaptor.requests, 1)
				require.NotContains(t, adaptor.requests[0], `"type":"thinking"`)
				require.Contains(t, adaptor.requests[0], `"type":"text"`)
				value, exists := c.Get("request_failure_attempts")
				require.True(t, exists)
				attempts := value.([]map[string]interface{})
				require.Len(t, attempts, 1)
				require.Equal(t, claudeThinkingSignatureAdjustment, attempts[0]["adjustment"])
				if tc.wantAfterKeepalive {
					require.Equal(t, true, attempts[0]["after_keepalive"])
					require.Equal(t, true, attempts[0]["adjustment_header_not_delivered"])
					require.Empty(t, rec.Header().Get("X-Request-Adjusted"))
				} else {
					require.Nil(t, attempts[0]["after_keepalive"])
					require.Equal(t, claudeThinkingSignatureAdjustment, rec.Header().Get("X-Request-Adjusted"))
				}
			} else {
				require.Same(t, original, got)
				require.False(t, body.closed)
				restored, err := io.ReadAll(got.Body)
				require.NoError(t, err)
				require.Equal(t, tc.body, string(restored))
				require.NoError(t, got.Body.Close())
				require.True(t, body.closed)
				if !tc.transportError {
					require.Empty(t, adaptor.requests)
				}
			}
			if tc.twice {
				next := &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(strings.NewReader(tc.body))}
				_, healedAgain := tryHealClaudeInvalidThinkingSignature(c, info, adaptor, reqJSON, next)
				require.False(t, healedAgain)
				require.Len(t, adaptor.requests, 1)
			}
		})
	}
}

func TestClaudeHealConcurrentConfigReload(t *testing.T) {
	const key = "claude.thinking_signature_heal_enabled"
	before := config.GlobalConfig.ExportAllConfigs()[key]
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{key: before})) })
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 10000; i++ {
			isClaudeThinkingSignatureHealEnabled(info)
		}
	}()
	for _, value := range []string{"true", "false"} {
		require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{key: value}))
		require.Equal(t, value == "true", isClaudeThinkingSignatureHealEnabled(info))
	}
	<-done
}
