package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel/gemini"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	rc "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestProviderOutputPrivacy(t *testing.T) {
	const failure = `{"error":{"code":429,"message":"上游 AUDIT_PRIVATE","status":"RESOURCE_EXHAUSTED"}}`
	const success = `{"id":"reply","choices":[{"message":{"content":"正文"}}],"custom":"preserved","usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`
	const meta = `{"error":{"metadata":{"debug":"AUDIT_PRIVATE"}}}`
	for _, tc := range []struct{ name, model, body string }{
		{"native", "gemini", failure}, {"native-stream", "gemini", failure}, {"embed", "gemini", failure},
		{"blocked", "gemini", `{"promptFeedback":{"blockReason":"AUDIT_PRIVATE"}}`},
		{"native-success", "gemini", `{"candidates":[{"content":{"parts":[{"text":"上游文章"}]}}]}`},
		{"tts-html", "qwen3-tts", "<html>AUDIT_PRIVATE</html>"}, {"tts", "qwen3-tts", failure}, {"stt", "qwen3-tts", failure}, {"tts-stream", "qwen3-tts", failure}, {"audio", "qwen3-tts", "sample audio"},
		{"responses", "deepseek-v4", meta}, {"chat", "deepseek-v4", meta},
		{"chat-stream", "deepseek-v4", `{"type":"error","message":"AUDIT_PRIVATE"}`},
		{"responses-stream", "deepseek-v4", `{"type":"response.completed","response":{"id":"resp-ok","status":"completed","error":{"metadata":{"detail":"AUDIT_PRIVATE"}},"usage":{"input_tokens":3,"output_tokens":1,"total_tokens":4},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}`},
		{"native-block", "gemini", `{"promptFeedback":{"blockReason":"OTHER","blockReasonMessage":"AUDIT_PRIVATE"}}`},
		{"codex-control", "deepseek-v4", success}, {"bridge-control", "gemini", success}, {"mapped-control", "grok", success},
		{"gpt-control", "gpt-5", success}, {"claude-control", "claude-sonnet", success},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("POST", "/v1/test", nil)
			info := &rc.RelayInfo{ChannelMeta: &rc.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, UpstreamModelName: tc.model}, OriginModelName: tc.model, RelayFormat: types.RelayFormatOpenAI}
			switch tc.name {
			case "codex-control":
				info.ChannelType = constant.ChannelTypeCodex
			case "bridge-control":
				info.FinalRequestRelayFormat = types.RelayFormatClaude
			case "mapped-control":
				info.UpstreamModelName = "gpt-5"
			}
			body := tc.body
			ct := "application/json"
			if tc.name == "tts-html" {
				ct = "text/html"
			}
			if tc.name == "audio" {
				ct = "audio/mpeg"
			}
			if strings.HasSuffix(tc.name, "-stream") {
				info.IsStream = true
				ct = "text/event-stream"
				body = "data: " + body + "\n\ndata: [DONE]\n\n"
			}
			resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}, "Server": {"AUDIT_HEADER"}, "Set-Cookie": {"internal=AUDIT_HEADER"}}, Body: io.NopCloser(strings.NewReader(body))}
			var e *types.NewAPIError
			switch tc.name {
			case "native", "native-block", "native-success":
				info.RelayFormat = types.RelayFormatGemini
				_, e = gemini.GeminiTextGenerationHandler(c, info, resp)
			case "embed":
				info.RelayFormat = types.RelayFormatGemini
				_, e = gemini.NativeGeminiEmbeddingHandler(c, resp, info)
			case "native-stream":
				info.RelayFormat = types.RelayFormatGemini
				_, e = gemini.GeminiTextGenerationStreamHandler(c, info, resp)
			case "blocked":
				_, e = gemini.GeminiChatHandler(c, info, resp)
			case "stt":
				e, _ = openai.OpenaiSTTHandler(c, resp, info, "json")
			case "tts-html", "tts", "tts-stream", "audio":
				openai.OpenaiTTSHandler(c, resp, info)
			case "chat-stream":
				_, e = openai.OaiStreamHandler(c, info, resp)
			case "responses-stream":
				info.RelayFormat = types.RelayFormatOpenAIResponses
				var usage *dto.Usage
				usage, e = openai.OaiResponsesStreamHandler(c, info, resp)
				require.Nil(t, e)
				require.Equal(t, 4, usage.TotalTokens)
			case "responses":
				info.RelayFormat = types.RelayFormatOpenAIResponses
				_, e = openai.OaiResponsesHandler(c, info, resp)
			default:
				_, e = openai.OpenaiHandler(c, info, resp)
			}
			require.Nil(t, e)
			// Header filtering applies to every relay, even when its response
			// body is outside the provider-specific output policy.
			require.Empty(t, w.Result().Header.Get("Server"))
			require.Empty(t, w.Result().Header.Get("Set-Cookie"))
			if strings.HasSuffix(tc.name, "-control") {
				require.Contains(t, w.Body.String(), "preserved")
				require.Equal(t, "application/json", w.Result().Header.Get("Content-Type"))
				return
			}
			require.NotContains(t, w.Body.String(), "AUDIT_PRIVATE")
			require.NotContains(t, w.Body.String(), "Gemini API")
			if tc.name == "chat-stream" {
				require.NotContains(t, w.Body.String(), "[DONE]")
			}
			if tc.name == "native-block" {
				require.Contains(t, w.Body.String(), "blockReason")
				return
			}
			if tc.name == "native-success" || tc.name == "audio" {
				require.Equal(t, tc.body, w.Body.String())
			} else {
				require.Contains(t, w.Body.String(), `"error"`)
			}
		})
	}
}
