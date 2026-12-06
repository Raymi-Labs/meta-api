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
	c, rec := newResponsesStreamTestContext()
	info := chatDeliveryInfo()
	const text = `{"choices":[{"delta":{"content":"No available accounts"}}]}`
	const limited = `{"error":{"type":"rate_limit_error","message":"Rate limit exceeded for account","code":"rate_limit_exceeded"},"provider_detail":"retry in 10s"}`
	_, apiErr := OaiStreamHandler(c, info, newResponsesStreamHTTPResponse("data: "+text+"\n\ndata: "+limited+"\n\n"))
	require.Error(t, apiErr)
	require.Contains(t, rec.Body.String(), `"content":"No available accounts"`)
	require.Contains(t, rec.Body.String(), limited)
	require.NotContains(t, rec.Body.String(), types.ModelBusyMessage)
}
