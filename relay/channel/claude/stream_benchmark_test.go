package claude

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

func BenchmarkClaudeNativeStream256(b *testing.B) {
	gin.SetMode(gin.TestMode)
	model := "claude-sonnet-5-6"
	const start = "event: message_start\ndata: " + usageStart + "\n\n" +
		"event: content_block_start\ndata: " + `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n"
	const delta = "event: content_block_delta\ndata: " + `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello world"}}` + "\n\n"
	const stop = "event: content_block_stop\ndata: " + `{"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_delta\ndata: " + `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":512}}` + "\n\n" +
		"event: message_stop\ndata: " + usageStop + "\n\n"
	body := start + strings.Repeat(delta, 256) + stop
	b.ReportAllocs()
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		obs := common.NewStreamDeliveryObservation(time.Now())
		c.Set(common.StreamDeliveryObservationKey, obs)
		info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, IsStream: true, DisablePing: true,
			StreamRouteModel: model, StreamRouteGroup: "example", ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 1, ChannelType: constant.ChannelTypeAnthropic, UpstreamModelName: model}}
		resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}
		usage, err := ClaudeStreamHandler(c, resp, info)
		if err != nil || !info.StreamStatus.IsSuccessful() || usage.CompletionTokens != 512 || obs.Freeze(time.Now()).EffectiveFrames != 256 {
			b.Fatalf("stream incomplete: %v", err)
		}
	}
}
