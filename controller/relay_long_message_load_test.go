package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRelayLongMessageLoad(t *testing.T) {
	t.Setenv("ROUTE_INSIGHT_ENABLED", "true")
	if runRelayMatrixInSubprocess(t) {
		return
	}
	const name = "claude-opus-5-5"
	const id = 998611
	db := useRelayMatrixProcessDB(t)
	require.NoError(t, db.AutoMigrate(&model.ModelPermission{}))
	t.Setenv("CHANNEL_CONCURRENCY_ENABLED", "")
	enableControllerCapacityForTest(t)
	cfg := config.GlobalConfig.Get("route_routing_setting").(*operation_setting.RouteRoutingSetting)
	cfg.HealthRoutingEnabled, cfg.ProbePercent = true, 0
	t.Cleanup(routeinsight.SetHealthForTesting())
	common.UsingSQLite, common.BatchUpdateEnabled, common.RetryTimes = true, false, 0
	constant.CountToken = false
	operation_setting.GetGeneralSetting().PingIntervalEnabled = false
	operation_setting.GetQuotaSetting().EnableFreeModelPreConsume = false
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"`+name+`":0}`))
	service.InitTokenEncoders()
	service.InitHttpClient()

	// Hold the real HTTP request before response headers until the test has
	// observed the selected channel. No polling or timing-based selection.
	started := make(chan chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request dto.ClaudeRequest
		if err := common.DecodeJson(r.Body, &request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		release := make(chan struct{})
		select {
		case started <- release:
		case <-r.Context().Done():
			return
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		if request.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"type":"message_start","message":{"id":"msg_fixture","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":1}}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"OK"}}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

data: {"type":"message_stop"}

`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"msg_fixture","type":"message","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":2}}`)
	}))
	t.Cleanup(upstream.Close)
	user := &model.User{Id: 998612, Username: "long-message", Group: "default", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 1000000}
	token := &model.Token{Id: 998613, UserId: user.Id, Key: "long-message", Group: user.Group, Status: common.TokenStatusEnabled, RemainQuota: user.Quota}
	channel := &model.Channel{Id: id, Group: user.Group, Models: name, Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "fixture", BaseURL: &upstream.URL, Weight: common.GetPointer(uint(1))}
	for _, row := range []any{user, token, channel, &model.Ability{Group: user.Group, Model: name, ChannelId: id, Enabled: true, Weight: 1}} {
		require.NoError(t, db.Create(row).Error)
	}
	common.MemoryCacheEnabled = true
	model.InitChannelCache()
	router := gin.New()
	router.POST("/v1/messages", middleware.RequestId(), middleware.RouteTag("relay"), func(c *gin.Context) {
		defer common.CleanupBodyStorage(c)
		common.SetContextKey(c, constant.ContextKeyUserGroup, user.Group)
		common.SetContextKey(c, constant.ContextKeyUserRole, user.Role)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, user.Group)
		if err := middleware.SetupContextForToken(c, token); err != nil {
			c.AbortWithError(http.StatusForbidden, err)
			return
		}
		c.Next()
	}, middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatClaude) })

	for _, tc := range []struct {
		label          string
		budget         int
		stream, cancel bool
		want           int
	}{
		{label: "long", budget: 128000, want: 1},
		{label: "short", budget: 1024},
		{label: "below_threshold", budget: 65535},
		{label: "threshold", budget: 65536, want: 1},
		{label: "stream", budget: 128000, stream: true},
		{label: "client_cancel", budget: 128000, cancel: true, want: 1},
	} {
		t.Run(tc.label, func(t *testing.T) {
			before := routeinsight.LongMessageLoad(id, name).Outcomes
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"Hello"}],"max_tokens":%d,"stream":%t}`, name, tc.budget, tc.stream)
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/messages", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			done := make(chan struct{})
			go func() {
				defer close(done)
				router.ServeHTTP(w, req)
			}()
			select {
			case release := <-started:
				usage, err := middleware.QueryChannelCapacityUsages([]int{id}, time.Minute)
				require.NoError(t, err)
				require.EqualValues(t, 1, usage[id].Inflight)
				require.EqualValues(t, tc.want, routeinsight.LongMessageLoad(id, name).Inflight)
				require.Zero(t, routeinsight.LongMessageLoad(id, "claude-other").Inflight)
				if tc.cancel {
					cancel()
				} else {
					close(release)
				}
			case <-done:
				t.Fatalf("relay ended before upstream request: %d %s", w.Code, w.Body.String())
			case <-ctx.Done():
				t.Fatal("upstream did not receive request")
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("relay did not finish")
			}
			require.Zero(t, routeinsight.LongMessageLoad(id, name).Inflight)
			if tc.cancel {
				require.Equal(t, types.StatusClientClosedRequest, w.Code, w.Body.String())
				require.Equal(t, before, routeinsight.LongMessageLoad(id, name).Outcomes)
			} else {
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				require.Contains(t, w.Body.String(), "OK")
				require.Equal(t, before+tc.want, routeinsight.LongMessageLoad(id, name).Outcomes)
			}
		})
	}
}

func TestLongMessageTimeoutEvidence(t *testing.T) {
	info := &relaycommon.RelayInfo{}
	tracker := &routeAttemptTracker{model: fmt.Sprintf("claude-timeout-%d", time.Now().UnixNano()), actual: &routeinsight.Candidate{ChannelID: 9222}, start: time.Now()}
	read := func() routeinsight.MessageLoad { return routeinsight.LongMessageLoad(9222, tracker.model) }
	before := read()
	for _, err := range []*types.NewAPIError{nil, relaycommon.RetryBudgetError(), types.NewClientCanceledError(), types.WithClaudeError(types.ClaudeError{Type: "invalid_request_error"}, 400), {StatusCode: 504}} {
		tracker.observeLongMessage(info, err, false)
	}
	require.Equal(t, before, read())
	for _, err := range []*types.NewAPIError{
		{ResponseHeaderTimeout: true, StatusCode: 504}, {UpstreamStatusCode: 504, StatusCode: 500},
		types.WithClaudeError(types.ClaudeError{Type: "timeout_error"}, 500),
	} {
		tracker.observeLongMessage(info, err, false)
	}
	require.Equal(t, before.Timeouts+3, read().Timeouts)
}
