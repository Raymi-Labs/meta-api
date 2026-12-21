package openai

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
)

func TestAccountPoolErrorChatStream(t *testing.T) {
	for _, format := range []types.RelayFormat{types.RelayFormatOpenAI, types.RelayFormatClaude} {
		c, rec := newResponsesStreamTestContext()
		c.Set(common.RequestIdKey, "local-id")
		info := chatDeliveryInfo()
		info.RelayFormat = format
		frames := []string{`data: {"choices":[{"delta":{"content":"visible"}}]}`, `data: {"error":{"type":"rate_limit_error","message":"No available accounts for this request.","code":"account_pool_exhausted"},"debug":"private-extension"}`}
		_, err := OaiStreamHandler(c, info, newResponsesStreamHTTPResponse(strings.Join(frames, "\n\n")+"\n\n"))
		require.Error(t, err)
		require.Contains(t, err.Error(), "No available accounts")
		require.Contains(t, rec.Body.String(), "visible")
		require.Contains(t, rec.Body.String(), types.ModelBusyMessage)
		require.Contains(t, rec.Body.String(), "local-id")
		require.NotContains(t, rec.Body.String(), "private-extension")
		require.NotContains(t, rec.Body.String(), "account_pool")
		require.NotContains(t, rec.Body.String(), "No available accounts")
		require.NotContains(t, rec.Body.String(), "[DONE]")
	}
}

func TestAccountPoolErrorResponsesStream(t *testing.T) {
	for _, frame := range []string{`{"type":"response.failed","response":{"id":"resp_1","status":"failed","error":{"message":"No available accounts","code":"upstream_error"}},"debug":"private-extension"}`, `{"type":"error","message":"No available accounts","code":"unknown_error","debug":"private-extension"}`, `{"type":"error","error":{"message":"internal","code":"account_pool_exhausted"},"debug":"private-extension"}`} {
		c, rec := newResponsesStreamTestContext()
		c.Set(common.RequestIdKey, "local-id")
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "test"}}
		opts, _ := newResponsesStreamCooldownCounter()
		_, err := OaiResponsesStreamHandlerWithOptions(c, info, newResponsesStreamHTTPResponse("data: "+frame+"\n\n"), opts)
		require.Error(t, err)
		require.True(t, err.IsAccountPoolUnavailable())
		require.Contains(t, rec.Body.String(), types.ModelBusyMessage)
		require.Contains(t, rec.Body.String(), "local-id")
		require.NotContains(t, rec.Body.String(), "private-extension")
		require.NotContains(t, rec.Body.String(), "account_pool")
		require.NotContains(t, rec.Body.String(), "No available accounts")
		require.NotContains(t, rec.Body.String(), "response.completed")
	}
}

// A normal 429 mentioning the caller's account must still reach the client,
// including provider fields. Model-generated text must never be scanned.
func TestAccountPoolErrorLeavesOtherChatFramesIntact(t *testing.T) {
	for _, model := range []string{"kimi-k3", "gpt-4o"} {
		t.Run(model, func(t *testing.T) {
			c, rec := newResponsesStreamTestContext()
			info := chatDeliveryInfo()
			info.UpstreamModelName = model
			const text = `{"choices":[{"delta":{"content":"No available accounts"}}]}`
			const limited = `{"error":{"type":"rate_limit_error","message":"Rate limit exceeded for account","code":"rate_limit_exceeded"},"provider_detail":"retry in 10s"}`
			_, apiErr := OaiStreamHandler(c, info, newResponsesStreamHTTPResponse("data: "+text+"\n\ndata: "+limited+"\n\n"))
			require.Error(t, apiErr)
			require.Contains(t, rec.Body.String(), `"content":"No available accounts"`)
			if model == "kimi-k3" {
				require.Contains(t, rec.Body.String(), types.RateLimitMessage)
				require.NotContains(t, rec.Body.String(), "provider_detail")
				require.NotContains(t, rec.Body.String(), "Rate limit exceeded for account")
			} else {
				require.Contains(t, rec.Body.String(), limited)
			}
			require.NotContains(t, rec.Body.String(), types.ModelBusyMessage)
		})
	}
}

func TestRouteErrorDirectStreamFrames(t *testing.T) {
	const text = `{"choices":[{"delta":{"content":"No available channels"}}]}`
	const failure = `{"error":{"code":"model_not_found","message":"分组 private-group 下模型 demo 无可用渠道（distributor） (request id: vendor-id)"},"debug":"private-ext"}`
	for _, name := range []string{"chat", "responses-flat", "responses-nested"} {
		t.Run(name, func(t *testing.T) {
			c, rec := newResponsesStreamTestContext()
			c.Set(common.RequestIdKey, "our-id")
			info := chatDeliveryInfo()
			var err *types.NewAPIError
			if name == "chat" {
				_, err = OaiStreamHandler(c, info, newResponsesStreamHTTPResponse("data: "+text+"\n\ndata: "+failure+"\n\n"))
				require.Contains(t, rec.Body.String(), "No available channels")
			} else {
				frame := `{"type":"error","code":"model_not_found","message":"No available channel for model demo under group private-group (distributor) (request id: vendor-id)","debug":"private-ext"}`
				if name == "responses-nested" {
					frame = `{"type":"response.failed","response":{"id":"resp_fixture","status":"failed",` + failure[1:] + `}`
				}
				opts, _ := newResponsesStreamCooldownCounter()
				_, err = OaiResponsesStreamHandlerWithOptions(c, info, newResponsesStreamHTTPResponse("data: "+frame+"\n\n"), opts)
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), "private-group")
			wire := rec.Body.String()
			require.Contains(t, wire, types.ModelUnavailableMessage)
			require.Contains(t, wire, "our-id")
			for _, s := range []string{"private-group", "distributor", "vendor-id", "private-ext", "[DONE]", "response.completed"} {
				require.NotContains(t, wire, s)
			}
		})
	}
}

func TestRouteErrorConvertedTerminals(t *testing.T) {
	const raw = `No available channel for model demo under group private-group (distributor)`
	for _, wireType := range []string{"response.completed", "response.failed"} {
		for _, dest := range []string{"aggregate", "chat", "claude"} {
			t.Run(wireType+"_"+dest, func(t *testing.T) {
				c, rec := newResponsesStreamTestContext()
				info := chatDeliveryInfo()
				data := `data: {"type":"` + wireType + `","response":{"status":"failed","error":{"message":"` + raw + `","code":"model_not_found"}}}`
				resp := newResponsesStreamHTTPResponse(data + "\n\n")
				var err *types.NewAPIError
				switch dest {
				case "aggregate":
					_, err = OaiResponsesAggregateHandler(c, info, resp)
				case "chat":
					_, err = OaiResponsesToChatStreamHandler(c, info, resp)
				case "claude":
					info.RelayFormat = types.RelayFormatClaude
					_, err = OaiResponsesToClaudeStreamHandler(c, info, resp)
				}
				require.Error(t, err)
				require.Contains(t, err.Error(), raw)
				require.Contains(t, err.ForClient("our-id").Error(), types.ModelUnavailableMessage)
				require.Empty(t, rec.Body.String(), "no output was committed; let relay send the error")
			})
		}
	}
}
