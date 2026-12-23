package controller

import (
	"io"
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
	grouphealth "github.com/QuantumNous/new-api/pkg/group_health"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRouteBadRequestKeepsFailureLogAndExcludesHealth(t *testing.T) {
	if runRelayMatrixInSubprocess(t) {
		return
	}
	db := useRelayMatrixProcessDB(t)
	require.NoError(t, db.AutoMigrate(&model.RouteAttemptMetric{}, &model.RouteShadowMetric{}, &model.RouteShadowMinuteMetric{}))
	common.RedisEnabled, common.RetryTimes, constant.CountToken, constant.ErrorLogEnabled = false, 0, false, true
	const name = "claude-sonnet-5-5"
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"claude-sonnet-5-5":0}`))
	user := &model.User{Id: 110, Username: "route-test", Status: common.UserStatusEnabled, Quota: 1000000}
	channel := &model.Channel{Id: 111, Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "fixture"}
	require.NoError(t, db.Create(user).Error)
	require.NoError(t, db.Create(channel).Error)
	service.InitHttpClient()
	calls := 0
	service.GetHttpClient().Transport = healthTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		body := `{"type":"error","error":{"type":"invalid_request_error","message":"messages.1.output_config: Extra inputs are not permitted"}}`
		return &http.Response{StatusCode: 400, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})
	r := gin.New()
	r.Use(middleware.RequestId(), middleware.RequestFailureLog(), middleware.RouteTag("relay"))
	r.POST("/v1/messages", func(c *gin.Context) {
		defer common.CleanupBodyStorage(c)
		common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
		require.Nil(t, middleware.SetupContextForSelectedChannel(c, channel, name))
		Relay(c, types.RelayFormatClaude)
	})
	for range 3 {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"claude-sonnet-5-5","max_tokens":32,"messages":[{"role":"user","content":"test"}]}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(rec, req)
		require.Equal(t, 400, rec.Code, rec.Body.String())
	}
	require.Equal(t, 3, calls)
	var logs []model.Log
	require.NoError(t, db.Find(&logs).Error)
	require.Len(t, logs, 3)
	for _, log := range logs {
		require.Equal(t, model.LogTypeError, log.Type)
		require.Zero(t, log.Quota)
		require.EqualValues(t, 400, gjson.Get(log.Other, "status_code").Int())
		require.Equal(t, "unknown", gjson.Get(log.Other, "failure_class").String())
		require.EqualValues(t, channel.Id, gjson.Get(log.Other, "admin_info.attempts.0.channel_id").Int())
	}
	ctx := t.Context()
	require.NoError(t, grouphealth.Flush(ctx))
	require.NoError(t, routeinsight.Flush(ctx))
	now := time.Now()
	channels, err := routeinsight.ChannelReports(ctx, now, 60, name)
	require.NoError(t, err)
	require.Empty(t, channels)
	shadow, err := routeinsight.ShadowReports(ctx, now, 24, name)
	require.NoError(t, err)
	require.Empty(t, shadow)
	admin, err := grouphealth.AdminGroupTotals(ctx, now, 24)
	require.NoError(t, err)
	require.Len(t, admin.Groups, 1)
	require.EqualValues(t, 3, admin.Groups[0].ExcludedCount)
	require.Zero(t, admin.Groups[0].RequestCount)
	require.Nil(t, admin.Groups[0].SuccessRate)
	public, err := grouphealth.Query(ctx, []string{"default"}, name, common.RoleCommonUser, now)
	require.NoError(t, err)
	require.Len(t, public.Groups, 1)
	require.Equal(t, admin.Groups[0].Metrics, public.Groups[0].Metrics)
}

func TestRouteShadowCountsOnlyEligibleAttempts(t *testing.T) {
	if runRelayMatrixInSubprocess(t) {
		return
	}
	db := useRelayMatrixProcessDB(t)
	require.NoError(t, db.AutoMigrate(&model.RouteAttemptMetric{}, &model.RouteShadowMetric{}, &model.RouteShadowMinuteMetric{}))
	const name = "mixed-retries"
	info := &relaycommon.RelayInfo{UsingGroup: "group"}
	bad := types.WithClaudeError(types.ClaudeError{Type: "invalid_request_error"}, 400)
	failed := types.WithOpenAIError(types.OpenAIError{}, 502)
	for _, attempts := range [][]*types.NewAPIError{{bad}, {bad, nil}, {failed, bad}, {failed, bad, nil}} {
		tracker := newRouteAttemptTracker(name)
		tracker.shadow = &routeinsight.Decision{ChannelID: 1, Group: "group", Tier: []int{1}}
		tracker.actual = &routeinsight.Candidate{ChannelID: 2, Group: "group"}
		for _, err := range attempts {
			tracker.start = time.Now()
			tracker.finishAttempt(info, err, err == nil, false, false)
		}
		tracker.finishRequest(attempts[len(attempts)-1] == nil)
	}
	require.NoError(t, routeinsight.Flush(t.Context()))
	reports, err := routeinsight.ShadowReports(t.Context(), time.Now(), 24, name)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	total := reports[0].Total
	require.EqualValues(t, 3, total.RequestCount)
	require.EqualValues(t, 2, total.DeliveredCount)
	require.EqualValues(t, 1, total.RetriedCount)
	require.EqualValues(t, 4, total.TotalAttemptCount)
	require.EqualValues(t, 4, total.DecisionCount)
	require.EqualValues(t, 2, total.DisagreeFailureCount)
	require.EqualValues(t, 2, total.DisagreeSuccessCount)
	require.Len(t, routeinsight.RecentDisagreements(name), 4)
}
