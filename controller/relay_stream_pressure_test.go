package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/QuantumNous/new-api/relay/channel/claude"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Drive real Claude scanners and the relay tracker on a virtual clock. The
// upstream accepts immediately, then emits only SSE keepalives.
func TestRelayLiveStreamPressure(t *testing.T) {
	if runRelayMatrixInSubprocess(t) {
		return
	}
	common.MemoryCacheEnabled = false
	synctest.Test(t, func(t *testing.T) {
		const name = "claude-opus-5-5"
		const id = 998604
		defer routeinsight.SetHealthForTesting()()
		health := func() routeinsight.RouteHealth { return routeinsight.Health(id, name) }
		launch := func(selectedID int) (*io.PipeWriter, context.CancelFunc, <-chan *types.NewAPIError) {
			ctx, cancel := context.WithCancel(context.Background())
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequestWithContext(helper.WithStreamStallTimeoutForTesting(ctx, 80*time.Second), "POST", "/v1/messages", nil)
			tracker := newRouteAttemptTracker(name)
			info := &relaycommon.RelayInfo{
				RelayFormat: types.RelayFormatClaude, UsingGroup: "primary", DisablePing: true, IsStream: true,
				ChannelMeta: &relaycommon.ChannelMeta{ChannelId: id, UpstreamModelName: "mapped"},
			}
			tracker.begin(&service.RetryParam{Ctx: c, ModelName: name, TokenGroup: "primary"}, &model.Channel{Id: selectedID}, info)
			if selectedID != id {
				info.StreamRouteGroup = "continuation"
			}
			r, w := io.Pipe()
			done := make(chan *types.NewAPIError, 1)
			go func() {
				_, err := claude.ClaudeStreamHandler(c, &http.Response{Body: r, Header: make(http.Header), StatusCode: 200}, info)
				tracker.finishAttempt(info, err, false, false, false)
				done <- err
			}()
			_, err := fmt.Fprintln(w, `data: {"type":"message_start","message":{"id":"msg_fixture","model":"mapped","usage":{"input_tokens":3,"output_tokens":1}}}`)
			require.NoError(t, err)
			return w, cancel, done
		}
		first, cancelFirst, doneFirst := launch(id)
		defer cancelFirst()
		// Model a continuation that changed the active channel after preselection.
		_, cancelSecond, doneSecond := launch(id - 1)
		defer cancelSecond()
		_, cancelThird, doneThird := launch(id - 1)
		defer cancelThird()
		time.Sleep(29 * time.Second)
		_, err := fmt.Fprintln(first, "event: ping\ndata: {\"type\":\"ping\"}\n: keepalive")
		require.NoError(t, err)
		synctest.Wait()
		require.Equal(t, routeinsight.StatusUnknown, health().Status)
		time.Sleep(time.Second)
		synctest.Wait()
		require.Equal(t, routeinsight.ReasonStreamStallPressure, health().Reason)
		require.Equal(t, routeinsight.StatusUnknown, routeinsight.Health(id, "mapped").Status)
		require.Empty(t, doneFirst)
		_, err = fmt.Fprintln(first, `data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"progress"}}`)
		require.NoError(t, err)
		synctest.Wait()
		require.Equal(t, routeinsight.StatusUnknown, health().Status)
		time.Sleep(30 * time.Second)
		synctest.Wait()
		require.Equal(t, routeinsight.ReasonStreamStallPressure, health().Reason)
		cancelFirst()
		<-doneFirst
		require.Equal(t, routeinsight.StatusUnknown, health().Status)
		time.Sleep(19 * time.Second)
		require.Empty(t, doneSecond)
		time.Sleep(time.Second)
		for _, done := range []<-chan *types.NewAPIError{doneSecond, doneThird} {
			apiErr := <-done
			require.NotNil(t, apiErr)
			require.Equal(t, 504, apiErr.StatusCode)
			require.True(t, types.IsSkipRetryError(apiErr))
		}
		require.Equal(t, routeinsight.ReasonStreamTimeoutBurst, health().Reason)
		require.Equal(t, routeinsight.StatusUnknown, routeinsight.Health(id-1, name).Status)
	})
}
