package gemini

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGeminiChatFinishAfterPayloadPerChoice(t *testing.T) {
	frames := []string{
		`{"candidates":[{"index":0,"content":{"parts":[{"text":"prefix"}]}},{"index":1,"content":{"parts":[{"functionCall":{"name":"other","args":{}}}]},"finishReason":"MAX_TOKENS"}]}`,
		`{"candidates":[{"index":0,"content":{"parts":[{"functionCall":{"name":"lookup","args":{"k":"v"}}}]}}]}`,
		`{"candidates":[{"index":0,"finishReason":"STOP"},{"index":1,"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":2,"candidatesTokenCount":3,"totalTokenCount":5}}`,
	}
	body := "data: " + strings.Join(frames, "\n\ndata: ") + "\n\n"
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatOpenAI, ShouldIncludeUsage: true, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gemini-test"}}
	usage, err := GeminiChatStreamHandler(c, info, &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))})
	require.Nil(t, err)
	require.Equal(t, 5, usage.TotalTokens)
	ended := map[int]string{}
	tools := map[int]string{}
	var sawUsage bool
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		raw, ok := strings.CutPrefix(line, "data: ")
		if !ok || raw == "[DONE]" {
			continue
		}
		var chunk dto.ChatCompletionsStreamResponse
		require.NoError(t, common.UnmarshalJsonStr(raw, &chunk))
		for _, choice := range chunk.Choices {
			require.Empty(t, ended[choice.Index], "data after terminal: %s", raw)
			if len(choice.Delta.ToolCalls) > 0 {
				require.Nil(t, choice.Delta.Content)
				call := choice.Delta.ToolCalls[0]
				require.NotEmpty(t, call.ID)
				require.Equal(t, map[int]string{0: "lookup", 1: "other"}[choice.Index], call.Function.Name)
				tools[choice.Index] = call.Function.Arguments
			}
			if choice.FinishReason != nil {
				require.Equal(t, dto.ChatCompletionsStreamResponseChoiceDelta{}, choice.Delta)
				ended[choice.Index] = *choice.FinishReason
			}
		}
		if chunk.Usage != nil {
			sawUsage = true
			require.Len(t, ended, 2)
		}
	}
	require.Equal(t, map[int]string{0: "tool_calls", 1: "length"}, ended)
	require.Equal(t, map[int]string{0: `{"k":"v"}`, 1: "{}"}, tools)
	require.True(t, sawUsage)
}

func TestGeminiChatRequiresTerminalForEveryStartedChoice(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatOpenAI, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gemini-test"}}
	body := `data: {"candidates":[{"index":0,"finishReason":"STOP"},{"index":1,"content":{"parts":[{"text":"unfinished"}]}}]}` + "\n\n"
	_, err := GeminiChatStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))})
	require.NotNil(t, err)
	require.False(t, info.StreamStatus.IsSuccessful())
	require.Contains(t, rec.Body.String(), "unfinished")
	require.NotContains(t, rec.Body.String(), "[DONE]")
}
