package openai

import (
	"bufio"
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
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func chatDeliveryInfo() *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "kimi-k3"},
		RelayMode:   relayconstant.RelayModeChatCompletions, RelayFormat: types.RelayFormatOpenAI,
		IsStream: true, ShouldIncludeUsage: true,
	}
}

func TestChatStreamDeliversFirstEventBeforeNextUpstreamChunk(t *testing.T) {
	newResponsesStreamTestContext()
	for _, delta := range []string{`{"content":"first"}`, `{"reasoning_content":"first"}`, `{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"lookup","arguments":""}}]}`} {
		t.Run(delta, func(t *testing.T) {
			release := make(chan struct{})
			finished := make(chan struct{})
			first := `{"model":"kimi-k3","choices":[{"index":0,"delta":` + delta + `}]}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reader, writer := io.Pipe()
				defer reader.Close()
				go func() {
					defer writer.Close()
					_, _ = io.WriteString(writer, "data: "+first+"\n\n")
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
					_, _ = io.WriteString(writer, "data: {\"model\":\"kimi-k3\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":1,\"total_tokens\":11}}\n\ndata: [DONE]\n\n")
				}()
				c, _ := gin.CreateTestContext(w)
				c.Request = r
				info := chatDeliveryInfo()
				// The K3 usage collector must not buffer text/thinking/tool
				// output while waiting for a later accounting snapshot.
				info.ChannelType = constant.ChannelTypeMoonshot
				_, _ = OaiStreamHandler(c, info, &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: reader})
				close(finished)
			}))
			defer server.Close()
			defer close(release)
			client := &http.Client{Timeout: 3 * time.Second}
			resp, err := client.Get(server.URL)
			require.NoError(t, err, "first event must be flushed while upstream waits for the client")
			defer resp.Body.Close()
			line, err := bufio.NewReader(resp.Body).ReadString('\n')
			require.NoError(t, err)
			require.Equal(t, "data: "+first+"\n", line)
			// Closing the response cancels the deliberately paused upstream; the
			// normal terminal/usage cases are exercised separately below.
			resp.Body.Close()
			select {
			case <-finished:
			case <-time.After(3 * time.Second):
				t.Fatal("stream handler did not stop after client disconnect")
			}
		})
	}
}

func TestChatStreamUsageAndFinishAreDeliveredExactlyOnce(t *testing.T) {
	for _, include := range []bool{false, true} {
		c, recorder := newResponsesStreamTestContext()
		info := chatDeliveryInfo()
		info.ShouldIncludeUsage = include
		body := "data: " + `{"model":"kimi-k3","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}` + "\n\n" +
			"data: " + `{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":2,"total_tokens":12}}` + "\n\n" +
			"data: " + `{"choices":[],"metadata":"trailer"}` + "\n\ndata: [DONE]\n\n"
		usage, err := OaiStreamHandler(c, info, newResponsesStreamHTTPResponse(body))
		require.Nil(t, err)
		require.Equal(t, 10, usage.PromptTokens)
		require.Equal(t, 2, usage.CompletionTokens)
		out := recorder.Body.String()
		require.Equal(t, 1, strings.Count(out, `"finish_reason":"tool_calls"`))
		require.Equal(t, 1, strings.Count(out, `"id":"call_1"`))
		require.Equal(t, 1, strings.Count(out, "data: [DONE]"))
		require.Equal(t, include, strings.Contains(out, `"usage"`))
		require.Contains(t, out, `"metadata":"trailer"`)
	}
}

func TestChatStructuredStreamKeepsReasoningOutOfJSON(t *testing.T) {
	for _, format := range []string{"json_object", "json_schema", "text"} {
		c, recorder := newResponsesStreamTestContext()
		info := chatDeliveryInfo()
		info.ChannelSetting.ThinkingToContent = true
		info.ThinkingContentInfo.IsFirstThinkingContent = true
		info.Request = &dto.GeneralOpenAIRequest{ResponseFormat: &dto.ResponseFormat{Type: format}}
		body := "data: " + `{"choices":[{"delta":{"reasoning_content":"plan"}}]}` + "\n\n" +
			"data: " + `{"choices":[{"delta":{"content":"{\"ok\":true}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":5,"total_tokens":6}}` + "\n\ndata: [DONE]\n\n"
		_, err := OaiStreamHandler(c, info, newResponsesStreamHTTPResponse(body))
		require.Nil(t, err)
		var content strings.Builder
		for _, line := range strings.Split(recorder.Body.String(), "\n") {
			if !strings.HasPrefix(line, "data: {") {
				continue
			}
			var chunk dto.ChatCompletionsStreamResponse
			require.NoError(t, common.UnmarshalJsonStr(strings.TrimPrefix(line, "data: "), &chunk))
			for _, choice := range chunk.Choices {
				content.WriteString(choice.Delta.GetContentString())
			}
		}
		if format == "text" {
			require.Contains(t, content.String(), "<think>")
		} else {
			require.JSONEq(t, `{"ok":true}`, content.String())
			require.Contains(t, recorder.Body.String(), `"reasoning_content":"plan"`)
		}
	}
}

func TestChatStreamErrorDoesNotReplayDeliveredOutput(t *testing.T) {
	for _, model := range []string{"kimi-k3", "gpt-4o"} {
		t.Run(model, func(t *testing.T) {
			c, recorder := newResponsesStreamTestContext()
			info := chatDeliveryInfo()
			info.UpstreamModelName = model
			body := "data: " + `{"choices":[{"delta":{"content":"partial"}}]}` + "\n\n" +
				"data: " + `{"error":{"type":"server_error","code":"upstream_error","message":"unavailable"}}` + "\n\n"
			_, err := OaiStreamHandler(c, info, newResponsesStreamHTTPResponse(body))
			require.NotNil(t, err)
			require.True(t, types.IsSkipRetryError(err))
			require.Equal(t, 1, strings.Count(recorder.Body.String(), `"content":"partial"`))
			if model == "kimi-k3" {
				require.Equal(t, 1, strings.Count(recorder.Body.String(), `"code":"api_error"`))
				require.NotContains(t, recorder.Body.String(), "upstream_error")
			} else {
				require.Equal(t, 1, strings.Count(recorder.Body.String(), `"code":"upstream_error"`))
			}
			require.NotContains(t, recorder.Body.String(), "[DONE]")
		})
	}
}

func TestChatStreamOverloadRetryBoundary(t *testing.T) {
	const overload = `data: {"error":{"message":"Our servers are currently overloaded. Please try again later.","type":"server_error","code":null}}` + "\n\n"
	const content = `data: {"choices":[{"index":0,"delta":{"content":"first"}}]}` + "\n\n"
	for _, scenario := range []struct {
		name      string
		ping      bool
		prefix    string
		wantRetry bool
	}{
		{name: "before first write", wantRetry: true},
		{name: "untracked heartbeat", ping: true},
		{name: "partial output", prefix: content},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx, recorder := newResponsesStreamTestContext()
			ctx.Request.URL.Path = "/v1/chat/completions"
			info := chatDeliveryInfo()
			info.UpstreamModelName = "gpt-6.3-astra"
			if scenario.ping {
				require.NoError(t, helper.PingData(ctx))
			}
			_, apiErr := OaiStreamHandler(ctx, info, newResponsesStreamHTTPResponse(scenario.prefix+overload))
			require.NotNil(t, apiErr)
			require.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
			require.Equal(t, types.ErrorCode("unknown_error"), apiErr.GetErrorCode())
			require.Equal(t, !scenario.wantRetry, types.IsSkipRetryError(apiErr))
			require.Equal(t, scenario.wantRetry, service.ShouldRetryChannelError(ctx, apiErr, 5))
			output := recorder.Body.String()
			if scenario.wantRetry {
				require.False(t, ctx.Writer.Written())
				require.Empty(t, output)
				return
			}
			require.Equal(t, http.StatusOK, recorder.Code)
			require.Equal(t, scenario.ping, strings.HasPrefix(output, ": PING\n\n"))
			require.Equal(t, strings.Count(scenario.prefix, `"content":"first"`), strings.Count(output, `"content":"first"`))
			require.Equal(t, 1, strings.Count(output, `"error":`))
			require.NotContains(t, output, "[DONE]")
		})
	}
}

func TestChatStreamOverloadAfterTrackedPing(t *testing.T) {
	const overload = `data: {"error":{"message":"Our servers are currently overloaded. Please try again later.","type":"server_error","code":null}}` + "\n\n"
	const ping = ": PING\n\n"
	for _, tc := range []struct {
		name, prefix, failure string
		deferError            bool
	}{
		{name: "overload", deferError: true},
		{name: "explicit code", failure: `{"code":"server_is_overloaded","type":"server_error","message":"Busy"}`, deferError: true},
		{name: "generic unavailable", failure: `{"type":"service_unavailable_error","message":"Maintenance"}`},
		{name: "ordinary failure", failure: `{"type":"server_error","message":"Unavailable"}`},
		{name: "quoted overload", failure: `{"type":"server_error","message":"Expected field: servers are currently overloaded"}`},
		{name: "role", prefix: `{"choices":[{"delta":{"role":"assistant"}}]}`},
		{name: "empty", prefix: `{"choices":[{"delta":{}}]}`},
		{name: "usage", prefix: `{"choices":[],"usage":{"prompt_tokens":1,"total_tokens":1}}`},
		{name: "text", prefix: `{"choices":[{"delta":{"content":"hello"}}]}`},
		{name: "tool", prefix: `{"choices":[{"delta":{"tool_calls":[{"index":0}]}}]}`},
		{name: "untracked write"},
		{name: "other endpoint"},
		{name: "converted request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, recorder := newResponsesStreamTestContext()
			c.Request.URL.Path = "/v1/chat/completions"
			info := chatDeliveryInfo()
			info.Request = &dto.GeneralOpenAIRequest{Stream: true}
			stop := helper.StartStreamKeepAlive(c, time.Hour, info.RelayFormat)
			stop()
			require.NoError(t, helper.StreamPing(c, info.RelayFormat))
			switch tc.name {
			case "untracked write":
				require.NoError(t, helper.PingData(c))
			case "other endpoint":
				c.Request.URL.Path = "/pg/chat/completions"
			case "converted request":
				info.FinalRequestRelayFormat = types.RelayFormatOpenAIResponses
			}
			body := overload
			if tc.failure != "" {
				body = `data: {"error":` + tc.failure + "}\n\n"
			}
			if tc.prefix != "" {
				body = "data: " + tc.prefix + "\n\n" + body
			}
			usage, err := OaiStreamHandler(c, info, newResponsesStreamHTTPResponse(body))
			require.Nil(t, usage)
			require.NotNil(t, err)
			require.False(t, info.StreamStatus.IsSuccessful())
			require.Equal(t, !tc.deferError, types.IsSkipRetryError(err))
			require.Equal(t, !tc.deferError, common.GetContextKeyBool(c, constant.ContextKeyResponsesStreamErrorWritten))
			if tc.deferError {
				require.True(t, info.StreamStatus.ChatErrorAfterWrite)
				require.Equal(t, http.StatusServiceUnavailable, err.StatusCode)
				require.True(t, service.ShouldRetryChannelError(c, err, 1))
				require.Equal(t, ping, recorder.Body.String())
			} else {
				require.Equal(t, 1, strings.Count(recorder.Body.String(), `"error":`))
				require.NotContains(t, recorder.Body.String(), "[DONE]")
			}
		})
	}
}

type failedChatPingWriter struct {
	gin.ResponseWriter
	failure string
}

func (writer failedChatPingWriter) Write(data []byte) (int, error) {
	switch writer.failure {
	case "write":
		return 0, io.ErrClosedPipe
	case "short":
		return len(data) - 1, nil
	}
	return writer.ResponseWriter.Write(data)
}

func (failedChatPingWriter) FlushError() error { return io.ErrClosedPipe }

func TestChatStreamOverloadAfterFailedPing(t *testing.T) {
	const overload = `data: {"error":{"code":"server_is_overloaded","type":"server_error","message":"Busy"}}` + "\n\n"
	for _, failure := range []string{"write", "short", "flush"} {
		t.Run(failure, func(t *testing.T) {
			c, _ := newResponsesStreamTestContext()
			c.Request.URL.Path = "/v1/chat/completions"
			info := chatDeliveryInfo()
			c.Writer = failedChatPingWriter{c.Writer, failure}
			stop := helper.StartStreamKeepAlive(c, time.Hour, info.RelayFormat)
			stop()
			require.Error(t, helper.StreamPing(c, info.RelayFormat))
			require.Equal(t, failure == "flush", c.Writer.Written())
			stop = helper.StartStreamKeepAlive(c, time.Hour, info.RelayFormat)
			defer stop()
			_, err := OaiStreamHandler(c, info, newResponsesStreamHTTPResponse(overload))
			require.NotNil(t, err)
			require.Equal(t, http.StatusServiceUnavailable, err.StatusCode)
			require.True(t, types.IsSkipRetryError(err))
			require.False(t, service.ShouldRetryChannelError(c, err, 1))
		})
	}
}
