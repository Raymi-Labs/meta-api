package controller

import (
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
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRelayChatCompletionSurvivesStreamTimeoutAndBills(t *testing.T) {
	if runRelayMatrixInSubprocess(t) {
		return
	}
	db := useRelayMatrixProcessDB(t)
	require.NoError(t, db.AutoMigrate(&model.RouteAttemptMetric{}, &model.RouteShadowMetric{}, &model.RouteShadowMinuteMetric{}))
	service.InitTokenEncoders()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	affinity := operation_setting.GetChannelAffinitySetting()
	oldAffinity := *affinity
	affinity.Enabled = true
	affinity.Rules = []operation_setting.ChannelAffinityRule{{
		Name: "terminal-timeout", ModelRegex: []string{"^terminal-timeout-fixture-"}, IncludeRuleName: true,
		KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "context_string", Key: "fixture_session"}},
	}}
	t.Cleanup(func() { *affinity = oldAffinity })

	for _, tc := range []struct {
		name         string
		stallTimeout time.Duration
		keepAlive    bool
	}{
		{name: "effective_output_stall", stallTimeout: 120 * time.Millisecond, keepAlive: true},
		{name: "streaming_idle_with_stall_disabled", keepAlive: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetRelayMatrixFixture(t, db)
			modelName := "terminal-timeout-fixture-" + tc.name

			oldRedis, oldCount, oldRetry, oldBatch, oldConsume, oldSQLite, oldStreamTimeout := common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, constant.StreamingTimeout
			common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, constant.StreamingTimeout = false, false, 0, false, true, true, 1
			t.Cleanup(func() {
				common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, constant.StreamingTimeout = oldRedis, oldCount, oldRetry, oldBatch, oldConsume, oldSQLite, oldStreamTimeout
			})

			oldRatio := ratio_setting.ModelRatio2JSONString()
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(fmt.Sprintf(`{%q:1}`, modelName)))
			t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio)) })
			general := operation_setting.GetGeneralSetting()
			oldPingEnabled, oldPingSeconds := general.PingIntervalEnabled, general.PingIntervalSeconds
			general.PingIntervalEnabled = false
			t.Cleanup(func() { general.PingIntervalEnabled, general.PingIntervalSeconds = oldPingEnabled, oldPingSeconds })

			const initial = 1_000_000
			user := &model.User{Id: 998811, Username: "terminal-timeout-fixture", Quota: initial, Status: common.UserStatusEnabled}
			token := &model.Token{Id: 998812, UserId: user.Id, Key: "terminal-timeout-fixture", RemainQuota: initial, Status: common.TokenStatusEnabled}
			require.NoError(t, db.Create(user).Error)
			require.NoError(t, db.Create(token).Error)

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				frames := []string{
					fmt.Sprintf(`{"id":"chat_fixture","model":%q,"choices":[{"index":0,"delta":{"role":"assistant","content":"answer"},"finish_reason":null}]}`, modelName),
					fmt.Sprintf(`{"id":"chat_fixture","model":%q,"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`, modelName),
				}
				for _, frame := range frames {
					if _, err := fmt.Fprintf(w, "data: %s\n\n", frame); err != nil {
						return
					}
					w.(http.Flusher).Flush()
				}
				if !tc.keepAlive {
					<-r.Context().Done()
					return
				}
				ticker := time.NewTicker(10 * time.Millisecond)
				defer ticker.Stop()
				for {
					select {
					case <-r.Context().Done():
						return
					case <-ticker.C:
						if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
							return
						}
						w.(http.Flusher).Flush()
					}
				}
			}))
			t.Cleanup(server.Close)
			channel := &model.Channel{Id: 998813, Name: modelName, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "terminal-timeout-key", BaseURL: &server.URL, AutoBan: common.GetPointer(0)}
			channel.SetSetting(dto.ChannelSettings{ChatCompletionsToResponsesMode: dto.ChatCompletionsToResponsesModeDisabled})
			require.NoError(t, db.Create(channel).Error)

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			requestContext := helper.WithStreamStallTimeoutForTesting(t.Context(), tc.stallTimeout)
			body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"say answer"}],"stream":true,"stream_options":{"include_usage":true}}`, modelName)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)).WithContext(requestContext)
			c.Request.Header.Set("Content-Type", "application/json")
			requestID := "terminal-timeout-" + tc.name
			c.Set(common.RequestIdKey, requestID)
			common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
			common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
			common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
			common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, channel, modelName))

			preferredChannel := func(ctx *gin.Context) int {
				ctx.Set("fixture_session", tc.name)
				id, _ := service.GetPreferredChannelByAffinity(ctx, modelName, "default")
				return id
			}
			require.Zero(t, preferredChannel(c))
			service.RecordChannelAffinity(c, channel.Id)
			t.Cleanup(func() { service.ReleaseChannelAffinityOnFailure(c, channel.Id) })
			require.Equal(t, channel.Id, preferredChannel(c))

			// Call Relay directly: Distribute would rebind after success and hide an eviction.
			Relay(c, types.RelayFormatOpenAI)
			common.CleanupBodyStorage(c)
			next, _ := gin.CreateTestContext(httptest.NewRecorder())
			next.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			require.Equal(t, channel.Id, preferredChannel(next), "the next request in this session must still hit the original channel")
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), `"finish_reason":"stop"`)
			require.Contains(t, w.Body.String(), `"usage"`)
			require.Contains(t, w.Body.String(), "data: [DONE]")
			require.NotContains(t, w.Body.String(), `"error"`)

			var logs []model.Log
			require.Eventually(t, func() bool {
				return db.Where("request_id = ?", requestID).Find(&logs).Error == nil && len(logs) == 1
			}, 2*time.Second, 10*time.Millisecond)
			require.Equal(t, model.LogTypeConsume, logs[0].Type)
			require.Positive(t, logs[0].Quota)
			var persistedUser model.User
			var persistedToken model.Token
			require.NoError(t, db.First(&persistedUser, user.Id).Error)
			require.NoError(t, db.First(&persistedToken, token.Id).Error)
			require.Equal(t, initial-logs[0].Quota, persistedUser.Quota)
			require.Equal(t, initial-logs[0].Quota, persistedToken.RemainQuota)

			require.NoError(t, routeinsight.Flush(t.Context()))
			var rows []model.RouteAttemptMetric
			require.NoError(t, db.WithContext(t.Context()).Where("model_name = ?", modelName).Find(&rows).Error)
			require.Len(t, rows, 1)
			require.Equal(t, channel.Id, rows[0].ChannelID)
			require.EqualValues(t, 1, rows[0].AttemptCount)
			require.EqualValues(t, 1, rows[0].SuccessCount)
			require.Zero(t, rows[0].ServiceFailureCount)
		})
	}
}
