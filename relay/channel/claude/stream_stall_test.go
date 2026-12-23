package claude

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestStreamStallClaudeMessages(t *testing.T) {
	for frame, want := range map[string]bool{
		`{"type":"ping","delta":{"text":"ignore"}}`:                      false,
		`{"type":"message_start"}`:                                       false,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`:    false,
		`{"type":"content_block_delta","delta":{"text":""}}`:             false,
		`{"type":"content_block_delta","delta":{"text":"word"}}`:         true,
		`{"type":"content_block_start","content_block":{"text":"word"}}`: true,
		`{"type":"content_block_delta","delta":{"thinking":"think"}}`:    true,
		`{"type":"content_block_delta","delta":{"partial_json":"{"}}`:    true,
	} {
		require.Equal(t, want, decodeClaudeStreamFrame(frame).effective())
	}
	synctest.Test(t, func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), "POST", "/v1/messages", nil)
		info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "fixture"}, DisablePing: true, IsStream: true}
		r, upstream := io.Pipe()
		resp := &http.Response{Body: r, Header: make(http.Header), StatusCode: 200}
		timeout := time.Duration(operation_setting.GetRouteRoutingSetting().StreamStallTimeoutSeconds) * time.Second
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			defer upstream.Close()
			_, _ = fmt.Fprintln(upstream, `data: {"type":"message_start","message":{"id":"msg_test","model":"fixture","usage":{"input_tokens":3,"output_tokens":4}}}`)
			for range 15 {
				time.Sleep(timeout / 10)
				if _, err := fmt.Fprintln(upstream, `data: {"type":"ping"}`); err != nil {
					return
				}
			}
		}()
		defer func() { <-finished }()
		start := time.Now()
		usage, e := ClaudeStreamHandler(c, resp, info)
		require.Equal(t, timeout, time.Since(start))
		require.Nil(t, usage)
		require.NotNil(t, e)
		require.Equal(t, 504, e.StatusCode)
		require.True(t, types.IsSkipRetryError(e))
		require.Equal(t, relaycommon.StreamEndReasonTimeout, info.StreamStatus.EndReason)
		require.Equal(t, false, c.GetStringMap("request_unbilled_usage")["charged"])
		require.NotContains(t, w.Body.String(), "message_stop")
	})
}

func TestClaudeFrameDecodeWithAndWithoutStallDetection(t *testing.T) {
	const signature = `{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"s+/="},"future":9007199254740993}`
	for _, timeout := range []time.Duration{0, time.Minute} {
		for _, malformed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/malformed=%t", timeout, malformed), func(t *testing.T) {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				ctx := helper.WithStreamStallTimeoutForTesting(t.Context(), timeout)
				c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/messages", nil)
				common.SetContextKey(c, constant.ContextKeyClaudeRefusalRetryAllowed, true)
				info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, IsStream: true,
					DisablePing: true, ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeAnthropic}}
				frames := []string{usageStart, signature, usageText, `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":23}}`, usageStop}
				if malformed {
					frames[3] = `{"type":"message_delta",`
				}
				body := "data: " + strings.Join(frames, "\n\ndata: ") + "\n\n"
				u, err := ClaudeStreamHandler(c, &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, info)
				require.Contains(t, w.Body.String(), "event: message_start\ndata: "+usageStart+"\n\nevent: content_block_delta\ndata: "+signature+"\n\nevent: content_block_delta\ndata: "+usageText)
				if malformed {
					require.NotNil(t, err)
					require.Equal(t, types.ErrorCodeBadResponseBody, err.GetErrorCode())
					require.NotContains(t, w.Body.String(), "message_stop")
					return
				}
				require.Nil(t, err)
				require.True(t, info.StreamStatus.IsSuccessful())
				require.Equal(t, 23, u.CompletionTokens)
				require.Equal(t, 1, strings.Count(w.Body.String(), "event: message_stop"))
			})
		}
	}
}
