package openai

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestStreamStallProgressFrames(t *testing.T) {
	for _, kind := range []string{"output_text", "reasoning_text", "reasoning_summary_text", "refusal", "function_call_arguments", "mcp_call_arguments", "custom_tool_call_input"} {
		require.True(t, hasEffectiveResponsesStreamData(fmt.Sprintf(`{"type":"response.%s.delta","delta":"x"}`, kind)))
		require.False(t, hasEffectiveResponsesStreamData(fmt.Sprintf(`{"type":"response.%s.delta","delta":""}`, kind)))
	}
	for _, frame := range []string{`{"type":"ping","delta":"noise"}`, `{"type":"response.in_progress","response":{"output":[{"type":"web_search_call"}]}}`, `{"type":"response.output_item.added","item":{"type":"reasoning","id":"rs1"}}`} {
		require.False(t, hasEffectiveResponsesStreamData(frame))
	}
	require.False(t, hasOpenAIStreamProgress(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"id","function":{"arguments":""}}]}}]}`))
	for _, envelope := range []string{`{"content":[{"type":"text","text":""}]}`, `{"audio":{"id":"audio"}}`, `{"annotations":[{"type":"url_citation"}]}`, `{"reasoning_details":[{"index":0,"type":"reasoning.text"}]}`} {
		require.False(t, hasOpenAIStreamProgress(`{"choices":[{"delta":`+envelope+`}]}`), envelope)
	}
	require.True(t, hasOpenAIStreamProgress(`{"choices":[{"delta":{"tool_calls":[{"function":{"arguments":"{"}}]}}]}`))
}

func TestStreamStallOpenAIHandlers(t *testing.T) {
	type handler func(*gin.Context, *relaycommon.RelayInfo, *http.Response) (*dto.Usage, *types.NewAPIError)
	responses := func(c *gin.Context, i *relaycommon.RelayInfo, r *http.Response) (*dto.Usage, *types.NewAPIError) {
		return OaiResponsesStreamHandlerWithOptions(c, i, r, &ResponsesStreamHandlerOptions{AutoContinue: func(ResponsesStreamAutoContinueContext) (*dto.Usage, bool) {
			t.Error("unexpected continuation on timeout")
			return nil, false
		}})
	}
	for _, tc := range []struct {
		name, path string
		format     types.RelayFormat
		handle     handler
	}{
		{"chat", "/v1/chat/completions", types.RelayFormatOpenAI, OaiStreamHandler},
		{"responses", "/v1/responses", types.RelayFormatOpenAIResponses, responses},
		{"aggregate", "/v1/responses", types.RelayFormatOpenAIResponses, OaiResponsesAggregateHandler},
		{"to_chat", "/v1/chat/completions", types.RelayFormatOpenAI, OaiResponsesToChatStreamHandler},
		{"to_messages", "/v1/messages", types.RelayFormatClaude, OaiResponsesToClaudeStreamHandler},
		{"chat_bridge_to_messages", "/v1/messages", types.RelayFormatClaude, OaiResponsesToChatStreamHandler},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequestWithContext(t.Context(), "POST", tc.path, nil)
				info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "fixture"}, RelayFormat: tc.format, DisablePing: true, IsStream: tc.name != "aggregate"}
				if tc.format == types.RelayFormatClaude {
					info.ClaudeConvertInfo = &relaycommon.ClaudeConvertInfo{}
				}
				r, upstream := io.Pipe()
				resp := &http.Response{Body: r, Header: make(http.Header), StatusCode: 200}
				progress := time.Duration(operation_setting.GetRouteRoutingSetting().StreamStallTimeoutSeconds) * time.Second
				finished := make(chan struct{})
				go func() {
					defer close(finished)
					defer upstream.Close()
					data := []string{`{"type":"response.created","response":{"id":"r","usage":{"input_tokens":3,"output_tokens":4,"total_tokens":7}}}`, `{"type":"response.output_text.delta","delta":"text"}`}
					ping := `{"type":"response.in_progress"}`
					if tc.name == "chat" {
						data = []string{`{"choices":[{"delta":{"content":"text"}}]}`, `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`}
						ping = `{"choices":[]}`
					}
					// Status frames keep the line active but cannot start the
					// shorter inter-output deadline, including across bridges.
					for range 4 {
						if _, err := fmt.Fprintf(upstream, "data: %s\n\n", ping); err != nil {
							return
						}
						time.Sleep(time.Minute)
					}
					for _, d := range data {
						if _, err := fmt.Fprintf(upstream, "data: %s\n\n", d); err != nil {
							return
						}
					}
					for range 15 {
						time.Sleep(progress / 10)
						if _, err := fmt.Fprintf(upstream, ": keepalive\n\nevent: ping\ndata: %s\n\n", ping); err != nil {
							return
						}
					}
				}()
				defer func() { <-finished }()
				start := time.Now()
				usage, apiErr := tc.handle(c, info, resp)
				require.NotNil(t, apiErr)
				require.Nil(t, usage)
				require.Equal(t, http.StatusGatewayTimeout, apiErr.StatusCode)
				require.True(t, types.IsSkipRetryError(apiErr))
				require.Zero(t, apiErr.UpstreamStatusCode)
				require.Equal(t, 4*time.Minute+progress, time.Since(start))
				require.Equal(t, relaycommon.StreamEndReasonTimeout, info.StreamStatus.EndReason)
				require.False(t, info.StreamStatus.IsSuccessful())
				snapshot := c.GetStringMap("request_unbilled_usage")
				require.Equal(t, false, snapshot["charged"])
				require.EqualValues(t, 7, snapshot["total_tokens"])
				body := w.Body.String()
				require.NotContains(t, body, "[DONE]")
				require.NotContains(t, body, "message_stop")
				require.NotContains(t, body, "response.completed")
				if tc.name == "aggregate" {
					require.Empty(t, body)
				}
			})
		})
	}
}

func TestChatStreamCompletionSurvivesTimeout(t *testing.T) {
	oldStreamingTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 1
	t.Cleanup(func() { constant.StreamingTimeout = oldStreamingTimeout })

	for _, tc := range []struct {
		name    string
		timeout time.Duration
	}{
		{name: "effective_output_stall", timeout: 60 * time.Millisecond},
		{name: "streaming_idle_with_stall_disabled", timeout: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				ctx := helper.WithStreamStallTimeoutForTesting(t.Context(), tc.timeout)
				c.Request = httptest.NewRequestWithContext(ctx, "POST", "/v1/chat/completions", nil)
				info := &relaycommon.RelayInfo{
					ChannelMeta:        &relaycommon.ChannelMeta{UpstreamModelName: "fixture"},
					RelayFormat:        types.RelayFormatOpenAI,
					DisablePing:        true,
					IsStream:           true,
					ShouldIncludeUsage: true,
				}
				reader, upstream := io.Pipe()
				resp := &http.Response{Body: reader, Header: make(http.Header), StatusCode: http.StatusOK}
				finished := make(chan struct{})
				go func() {
					defer close(finished)
					defer upstream.Close()
					frames := []string{
						`{"choices":[{"index":0,"delta":{"content":"answer"}}]}`,
						`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`,
					}
					for _, frame := range frames {
						if _, err := fmt.Fprintf(upstream, "data: %s\n\n", frame); err != nil {
							return
						}
					}
					time.Sleep(2 * time.Second)
				}()
				defer func() { <-finished }()

				usage, apiErr := OaiStreamHandler(c, info, resp)
				require.Nil(t, apiErr, "stream status: %s", info.StreamStatus.Summary())
				require.NotNil(t, usage)
				require.Equal(t, 3, usage.PromptTokens)
				require.Equal(t, 4, usage.CompletionTokens)
				require.Equal(t, 7, usage.TotalTokens)
				require.False(t, usage.InterruptedOutput)
				require.Equal(t, relaycommon.StreamEndReasonTimeout, info.StreamStatus.EndReason)
				require.True(t, info.StreamStatus.IsSuccessful())
				require.NotContains(t, w.Body.String(), `"error"`)
				require.Contains(t, w.Body.String(), `"finish_reason":"stop"`)
				require.Contains(t, w.Body.String(), `"usage"`)
				require.Contains(t, w.Body.String(), "data: [DONE]")
				_, hasUnbilledUsage := c.Get("request_unbilled_usage")
				require.False(t, hasUnbilledUsage)
			})
		})
	}
}

func TestStreamStallDuringResponsesContinuation(t *testing.T) {
	c, writer := newResponsesStreamTestContext()
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "fixture"}, DisablePing: true}
	first := newResponsesStreamHTTPResponse("data: {\"type\":\"response.output_text.delta\",\"delta\":\"some text\"}\n")
	var called int
	usage, e := OaiResponsesStreamHandlerWithOptions(c, info, first, &ResponsesStreamHandlerOptions{scheduleCooldown: func(string) {}, AutoContinue: func(ResponsesStreamAutoContinueContext) (*dto.Usage, bool) {
		called++
		info.StreamStatus = relaycommon.NewStreamStatus()
		info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonTimeout, nil)
		return &dto.Usage{PromptTokens: 2, CompletionTokens: 3, TotalTokens: 5}, false
	}})
	require.Equal(t, 1, called)
	require.NotNil(t, e)
	require.Equal(t, 504, e.StatusCode)
	require.True(t, types.IsSkipRetryError(e))
	require.Nil(t, usage)
	require.Greater(t, c.GetStringMap("request_unbilled_usage")["total_tokens"].(int), 5)
	require.NotContains(t, writer.Body.String(), "response.completed")
	require.NotContains(t, writer.Body.String(), "[DONE]")
}

func TestStreamStallChatLineIdleTimeoutWithoutCompletion(t *testing.T) {
	oldStreamingTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 1
	t.Cleanup(func() { constant.StreamingTimeout = oldStreamingTimeout })

	synctest.Test(t, func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		ctx := helper.WithStreamStallTimeoutForTesting(t.Context(), 0)
		c.Request = httptest.NewRequestWithContext(ctx, "POST", "/v1/chat/completions", nil)
		info := &relaycommon.RelayInfo{
			ChannelMeta:        &relaycommon.ChannelMeta{UpstreamModelName: "fixture"},
			RelayFormat:        types.RelayFormatOpenAI,
			DisablePing:        true,
			IsStream:           true,
			ShouldIncludeUsage: true,
		}
		reader, upstream := io.Pipe()
		resp := &http.Response{Body: reader, Header: make(http.Header), StatusCode: http.StatusOK}
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			defer upstream.Close()
			_, _ = fmt.Fprintf(upstream, "data: %s\n\n", `{"choices":[{"index":0,"delta":{"content":"answer"},"finish_reason":null}]}`)
			time.Sleep(2 * time.Second)
		}()
		defer func() { <-finished }()

		start := time.Now()
		usage, apiErr := OaiStreamHandler(c, info, resp)
		require.Equal(t, time.Second, time.Since(start))
		require.Nil(t, usage)
		require.NotNil(t, apiErr)
		require.Equal(t, http.StatusGatewayTimeout, apiErr.StatusCode)
		require.True(t, types.IsSkipRetryError(apiErr))
		require.Zero(t, apiErr.UpstreamStatusCode)
		require.Equal(t, relaycommon.StreamEndReasonTimeout, info.StreamStatus.EndReason)
		require.False(t, info.StreamStatus.IsSuccessful())
		require.True(t, info.StreamStatus.HasErrors())
		require.Contains(t, w.Body.String(), `"content":"answer"`)
		require.NotContains(t, w.Body.String(), "data: [DONE]")
		require.NotContains(t, w.Body.String(), `"finish_reason":"stop"`)
	})
}
