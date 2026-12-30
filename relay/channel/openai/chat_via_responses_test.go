package openai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Tests changing the process-wide stream timeout or Gin mode cannot run in parallel.
func setResponsesStreamTestTimeout(t *testing.T) {
	t.Helper()
	original := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() {
		constant.StreamingTimeout = original
	})
}

func TestOaiResponsesToChatStreamHandler_CountsWebSearchCalls(t *testing.T) {
	setResponsesStreamTestTimeout(t)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-4.1","created_at":1700000000}}`,
		`data: {"type":"response.output_item.done","item":{"type":"web_search_call","id":"ws_1","status":"completed"}}`,
		`data: {"type":"response.output_text.delta","delta":"Found it."}`,
		`data: {"type":"response.completed","response":{"id":"resp_1","model":"gpt-4.1","created_at":1700000000,"tool_choice":{"type":"function","name":"lookup"},"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15},"output":[{"type":"web_search_call","id":"ws_1"},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Found it."}]}]}}`,
		`data: [DONE]`,
	}, "\n")

	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type": []string{"text/event-stream"},
		},
		Body: io.NopCloser(strings.NewReader(body)),
	}

	usage, err := OaiResponsesToChatStreamHandler(c, &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-4.1",
		},
	}, resp)
	require.Nil(t, err)
	require.NotNil(t, usage)
	require.Equal(t, 1, usage.WebSearchRequests)
	require.Equal(t, 10, usage.PromptTokens)
	require.Equal(t, 5, usage.CompletionTokens)
	require.NotContains(t, recorder.Body.String(), `"input_tokens"`)
	require.NotContains(t, recorder.Body.String(), `"output_tokens"`)
	require.NotContains(t, recorder.Body.String(), `"claude_cache_creation_`)
}

func TestOaiResponsesToChatStreamHandler_PreservesTextBeforeModernToolCall(t *testing.T) {
	setResponsesStreamTestTimeout(t)

	recorder, usage, relayErr := runTextThenToolCallStream(t, dto.ChatToolProtocolModern)
	require.Nil(t, relayErr)
	require.NotNil(t, usage)
	responseBody := recorder.Body.String()
	require.Contains(t, responseBody, `"content":"I will check it."`)
	require.Contains(t, responseBody, `"tool_calls":[{"index":0,"id":"call_lookup"`)
	require.Contains(t, responseBody, `"name":"lookup"`)
	require.Contains(t, responseBody, `"arguments":"{\"q\":\"status\"}"`)
	require.Equal(t, 1, strings.Count(responseBody, `"arguments":"{\"q\":\"status\"}"`))
	require.Contains(t, responseBody, `"finish_reason":"tool_calls"`)
	require.NotContains(t, responseBody, `"finish_reason":"stop"`)
}

func TestOaiResponsesToChatStreamHandler_ProjectsTextBeforeLegacyFunctionCall(t *testing.T) {
	setResponsesStreamTestTimeout(t)

	recorder, usage, relayErr := runTextThenToolCallStream(t, dto.ChatToolProtocolLegacy)
	require.Nil(t, relayErr)
	require.NotNil(t, usage)
	responseBody := recorder.Body.String()
	require.Contains(t, responseBody, `"content":"I will check it."`)
	require.Contains(t, responseBody, `"function_call":{"name":"lookup","arguments":""}`)
	require.Contains(t, responseBody, `"function_call":{"arguments":"{\"q\":\"status\"}"}`)
	require.Equal(t, 1, strings.Count(responseBody, `"arguments":"{\"q\":\"status\"}"`))
	require.Contains(t, responseBody, `"finish_reason":"function_call"`)
	require.NotContains(t, responseBody, `"tool_calls"`)
}

func TestOaiResponsesToChatStreamHandler_EmitsFunctionCallFoundOnlyAtCompletion(t *testing.T) {
	setResponsesStreamTestTimeout(t)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_terminal_tool","model":"gpt-5","created_at":1700000000}}`,
		`data: {"type":"response.completed","response":{"id":"resp_terminal_tool","model":"gpt-5","created_at":1700000000,"status":"completed","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15},"output":[{"type":"function_call","id":"fc_terminal","call_id":"call_terminal","name":"lookup","arguments":"{\"q\":\"status\"}"}]}}`,
		`data: [DONE]`,
	}, "\n")
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}

	usage, relayErr := OaiResponsesToChatStreamHandler(c, &relaycommon.RelayInfo{
		RelayFormat:      types.RelayFormatOpenAI,
		ChatToolProtocol: dto.ChatToolProtocolModern,
		ChannelMeta:      &relaycommon.ChannelMeta{UpstreamModelName: "gpt-5"},
	}, resp)
	require.Nil(t, relayErr)
	require.NotNil(t, usage)
	responseBody := recorder.Body.String()
	require.Contains(t, responseBody, `"id":"call_terminal"`)
	require.Contains(t, responseBody, `"name":"lookup"`)
	require.Contains(t, responseBody, `"arguments":"{\"q\":\"status\"}"`)
	require.Contains(t, responseBody, `"finish_reason":"tool_calls"`)
}

func runTextThenToolCallStream(t *testing.T, protocol dto.ChatToolProtocol) (*httptest.ResponseRecorder, *dto.Usage, *types.NewAPIError) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_tool","model":"gpt-5","created_at":1700000000}}`,
		`data: {"type":"response.output_text.delta","delta":"I will check it."}`,
		`data: {"type":"response.output_item.added","item":{"type":"function_call","id":"fc_lookup","call_id":"call_lookup","name":"lookup","arguments":""}}`,
		`data: {"type":"response.function_call_arguments.delta","item_id":"fc_lookup","delta":"{\"q\":\"status\"}"}`,
		`data: {"type":"response.output_item.done","item":{"type":"function_call","id":"fc_lookup","call_id":"call_lookup","name":"lookup","arguments":"{\"q\":\"status\"}"}}`,
		`data: {"type":"response.completed","response":{"id":"resp_tool","model":"gpt-5","created_at":1700000000,"status":"completed","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"I will check it."}]},{"type":"function_call","id":"fc_lookup","call_id":"call_lookup","name":"lookup","arguments":"{\"q\":\"status\"}"}]}}`,
		`data: [DONE]`,
	}, "\n")

	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type": []string{"text/event-stream"},
		},
		Body: io.NopCloser(strings.NewReader(body)),
	}
	usage, relayErr := OaiResponsesToChatStreamHandler(c, &relaycommon.RelayInfo{
		RelayFormat:      types.RelayFormatOpenAI,
		ChatToolProtocol: protocol,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-5",
		},
	}, resp)
	return recorder, usage, relayErr
}

func TestOaiResponsesToChatHandler_AcceptsObjectToolChoiceAndProjectsUsage(t *testing.T) {

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	body := `{
		"id":"resp_tool",
		"object":"response",
		"created_at":1700000000,
		"status":"completed",
		"model":"gpt-5",
		"tool_choice":{"type":"function","name":"lookup","future_field":{"enabled":true}},
		"usage":{
			"input_tokens":10,
			"output_tokens":5,
			"total_tokens":15,
			"input_tokens_details":{"cached_tokens":4},
			"claude_cache_creation_5_m_tokens":2,
			"claude_cache_creation_1_h_tokens":3
		},
		"output":[{
			"type":"function_call",
			"id":"fc_1",
			"call_id":"call_lookup",
			"name":"lookup",
			"arguments":"{\"query\":\"weather\"}"
		}]
	}`
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type": []string{"application/json"},
		},
		Body: io.NopCloser(strings.NewReader(body)),
	}

	usage, relayErr := OaiResponsesToChatHandler(c, &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-5",
		},
	}, resp)
	require.Nil(t, relayErr)
	require.NotNil(t, usage)
	require.Equal(t, 10, usage.PromptTokens)
	require.Equal(t, 5, usage.CompletionTokens)

	responseBody := recorder.Body.Bytes()
	var decoded map[string]any
	require.NoError(t, common.Unmarshal(responseBody, &decoded))
	require.NotContains(t, string(responseBody), `"input_tokens"`)
	require.NotContains(t, string(responseBody), `"output_tokens"`)
	require.NotContains(t, string(responseBody), `"claude_cache_creation_`)
	require.Contains(t, string(responseBody), `"finish_reason":"tool_calls"`)
	require.Contains(t, string(responseBody), `"id":"call_lookup"`)

	usageObject, ok := decoded["usage"].(map[string]any)
	require.True(t, ok)
	require.ElementsMatch(t,
		[]string{"prompt_tokens", "completion_tokens", "total_tokens", "prompt_tokens_details", "completion_tokens_details"},
		mapKeys(usageObject),
	)
}

func mapKeys(value map[string]any) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	return keys
}

func TestOaiResponsesToChatStreamHandler_ClaudeWebSearchEmitsAnthropicBlocks(t *testing.T) {
	setResponsesStreamTestTimeout(t)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-4.1","created_at":1700000000}}`,
		`data: {"type":"response.completed","response":{"id":"resp_1","model":"gpt-4.1","created_at":1700000000,"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15},"output":[{"type":"web_search_call","id":"ws_1","action":{"query":"latest OpenAI news","sources":[{"url":"https://example.com/openai","title":"OpenAI source","snippet":"Alpha summary"}]}},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Alpha summary with context","annotations":[{"type":"url_citation","url":"https://example.com/openai","title":"OpenAI source","start_index":0,"end_index":5}]}]}]}}`,
		`data: [DONE]`,
	}, "\n")

	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type": []string{"text/event-stream"},
		},
		Body: io.NopCloser(strings.NewReader(body)),
	}

	usage, err := OaiResponsesToChatStreamHandler(c, &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-4.1",
		},
	}, resp)
	require.Nil(t, err)
	require.NotNil(t, usage)
	require.Equal(t, 1, usage.WebSearchRequests)

	responseBody := recorder.Body.String()
	require.Contains(t, responseBody, "event: message_start")
	require.Contains(t, responseBody, `"type":"server_tool_use"`)
	require.Contains(t, responseBody, `"type":"web_search_tool_result"`)
	require.Contains(t, responseBody, `"type":"web_search_result_location"`)
	require.Contains(t, responseBody, `"web_search_requests":1`)
}

func TestOaiResponsesToChatStreamHandler_ClaudeSanitizesShutdownApproval(t *testing.T) {
	setResponsesStreamTestTimeout(t)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	arguments := `{"type":"shutdown_response","approve":true,"reason":"done","message":{"type":"shutdown_response","approve":true,"reason":"done"}}`
	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_shutdown","model":"gpt-5.6-sol","created_at":1700000000}}`,
		`data: {"type":"response.output_item.added","item":{"type":"function_call","id":"fc_shutdown","call_id":"call_shutdown","name":"SendMessage"}}`,
		`data: {"type":"response.function_call_arguments.delta","item_id":"fc_shutdown","delta":"{\"type\":\"shutdown_response\",\"approve\":true,"}`,
		`data: {"type":"response.function_call_arguments.delta","item_id":"fc_shutdown","delta":"\"reason\":\"done\"}"}`,
		`data: {"type":"response.output_item.done","item":{"type":"function_call","id":"fc_shutdown","call_id":"call_shutdown","arguments":` + mustJSONQuote(t, arguments) + `}}`,
		`data: {"type":"response.completed","response":{"id":"resp_shutdown","model":"gpt-5.6-sol","status":"completed","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}`,
		`data: [DONE]`,
	}, "\n")

	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type": []string{"text/event-stream"},
		},
		Body: io.NopCloser(strings.NewReader(body)),
	}

	usage, relayErr := OaiResponsesToChatStreamHandler(c, &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-5.6-sol",
		},
	}, resp)
	require.Nil(t, relayErr)
	require.NotNil(t, usage)

	var streamedArguments strings.Builder
	for _, line := range strings.Split(recorder.Body.String(), "\n") {
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if !strings.HasPrefix(strings.TrimSpace(line), "data:") || data == "" {
			continue
		}
		var event map[string]any
		if common.Unmarshal([]byte(data), &event) != nil {
			continue
		}
		delta, _ := event["delta"].(map[string]any)
		partialJSON, _ := delta["partial_json"].(string)
		streamedArguments.WriteString(partialJSON)
	}

	var decoded map[string]any
	require.NoError(t, common.Unmarshal([]byte(streamedArguments.String()), &decoded), recorder.Body.String())
	require.NotContains(t, decoded, "reason")
	message, ok := decoded["message"].(map[string]any)
	require.True(t, ok)
	require.NotContains(t, message, "reason")
	require.Contains(t, recorder.Body.String(), `"stop_reason":"tool_use"`)
}

func mustJSONQuote(t *testing.T, value string) string {
	t.Helper()
	encoded, err := common.Marshal(value)
	require.NoError(t, err)
	return string(encoded)
}

func TestOaiResponsesToChatStreamHandler_ReturnsIncompleteError(t *testing.T) {
	setResponsesStreamTestTimeout(t)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5","created_at":1700000000}}`,
		`data: {"type":"response.incomplete","response":{"id":"resp_1","model":"gpt-5","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`,
		`data: [DONE]`,
	}, "\n")

	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type": []string{"text/event-stream"},
		},
		Body: io.NopCloser(strings.NewReader(body)),
	}

	usage, err := OaiResponsesToChatStreamHandler(c, &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-5",
		},
	}, resp)
	require.Nil(t, usage)
	require.Error(t, err)
	require.Contains(t, err.Error(), "responses stream incomplete")
	require.Contains(t, err.Error(), "max_output_tokens")
}

func TestOaiResponsesToChatStreamHandler_HandlesTopLevelErrorEvent(t *testing.T) {
	setResponsesStreamTestTimeout(t)

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

	body := strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_1","model":"gpt-5","created_at":1700000000}}`,
		`data: {"type":"error","error":{"message":"upstream boom","type":"server_error","code":"server_error"}}`,
		`data: [DONE]`,
	}, "\n")

	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header: http.Header{
			"Content-Type": []string{"text/event-stream"},
		},
		Body: io.NopCloser(strings.NewReader(body)),
	}

	usage, err := OaiResponsesToChatStreamHandler(c, &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatOpenAI,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "gpt-5",
		},
	}, resp)
	require.Nil(t, usage)
	require.Error(t, err)
	require.Contains(t, err.Error(), "upstream boom")
}
