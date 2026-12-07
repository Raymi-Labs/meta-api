package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPrivateAvailabilityMessagesEndpoint(t *testing.T) {
	user, token := setupPrivacyMessages(t)
	for _, tc := range []struct {
		name              string
		status            int
		raw, code, public string
		stream            bool
	}{
		{"account400", 400, "No available accounts for this request.", "api_error", types.ModelBusyMessage, false},
		{"account429", 429, "No available accounts for this request.", "api_error", types.ModelBusyMessage, false},
		{"account503", 503, "No available accounts for this request.", "api_error", types.ModelBusyMessage, false},
		{"account_sse", 200, "No available accounts for this request.", "api_error", types.ModelBusyMessage, true},
		{"route_json", 503, "分组 private-group 下模型 claude-opus-4-5 无可用渠道（distributor）", "model_not_found", types.ModelUnavailableMessage, false},
		{"route_stream_before_output", 503, "分组 private-group 下模型 claude-opus-4-5 无可用渠道（distributor）", "model_not_found", types.ModelUnavailableMessage, true},
		{"route_stream_after_output", 200, "分组 private-group 下模型 claude-opus-4-5 无可用渠道（distributor）", "model_not_found", types.ModelUnavailableMessage, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := tc.status
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				errBody := fmt.Sprintf(`{"type":"error","error":{"type":%q,"code":%q,"message":%q}}`, tc.code, tc.code, tc.raw+" (request id: supplier-id)")
				w.Header().Set(common.RequestIdKey, "supplier-id")
				if status == 200 {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_demo\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":1}}}\n\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"visible\"}}\n\ndata: "+errBody+"\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "3")
				w.WriteHeader(status)
				fmt.Fprint(w, errBody)
			}))
			t.Cleanup(server.Close)
			ch := model.Channel{Id: 992480, Name: "privacy", Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "fixture", BaseURL: common.GetPointer(server.URL)}
			ch.SetSetting(dto.ChannelSettings{PassThroughBodyEnabled: true})
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("POST", "/v1/messages", strings.NewReader(fmt.Sprintf(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"OK"}],"max_tokens":16,"stream":%t}`, tc.stream)))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set(common.RequestIdKey, "local-id")
			common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
			common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
			common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
			common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, &ch, "claude-opus-5-5"))
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			Relay(c, types.RelayFormatClaude)
			wire := rec.Body.String()
			require.Equal(t, status, rec.Code, wire)
			require.Contains(t, wire, tc.public)
			require.NotContains(t, wire, tc.raw)
			require.NotContains(t, wire, "distributor")
			require.NotContains(t, fmt.Sprint(rec.Header()), "supplier-id")
			require.Contains(t, wire, "local-id")
			require.NotContains(t, wire, "No available accounts")
			require.NotContains(t, wire, "supplier-id")
			if status == 200 {
				require.Contains(t, wire, "visible")
				require.Equal(t, 1, strings.Count(wire, "event: error"))
				require.NotContains(t, wire, "message_stop")
			} else {
				require.Equal(t, "3", rec.Header().Get("Retry-After"))
			}
		})
	}
}

func setupPrivacyMessages(t *testing.T) (model.User, model.Token) {
	t.Helper()
	db := useControllerCapacityTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Log{}, &model.ContentSafetyViolation{}, &model.PulseWalletReservation{}, &model.PulseFundingLedger{}))
	user := model.User{Id: 992481, Username: "privacy-fixture", Quota: 1000000, Status: common.UserStatusEnabled}
	token := model.Token{Id: 992482, UserId: user.Id, Key: "privacy-fixture", RemainQuota: 1000000, Status: common.TokenStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&token).Error)
	oldRatio := ratio_setting.ModelRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"claude-opus-5-5":0}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio)) })
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = oldRedis })
	oldRetry := common.RetryTimes
	common.RetryTimes = 0
	t.Cleanup(func() { common.RetryTimes = oldRetry })
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	service.InitTokenEncoders()
	return user, token
}
