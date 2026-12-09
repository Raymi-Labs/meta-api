package claude

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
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
		require.Equal(t, want, isEffectiveClaudeStreamData(frame))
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
