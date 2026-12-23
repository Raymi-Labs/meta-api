package router

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
)

func TestGrokImageChatRejectedBeforeRelayAndBilling(t *testing.T) {
	api := setupEnterpriseAPI(t, false)
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	const name = "grok-imagine-image"
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Updates(map[string]any{"type": constant.ChannelTypeXai, "models": name}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: 1, Enabled: true}).Error)
	u := api.user("mock-chat-user")
	require.NoError(t, model.DB.Model(u).Update("quota", 100000).Error)
	token := api.token(u, "probe-chat", model.TokenPayerPersonal, map[string]any{"unlimited_quota": false, "remain_quota": 100000})
	before := api.personalQuota(u)
	for _, stream := range []string{"false", "true"} {
		w := api.relayCall(token, "POST", "/v1/chat/completions", `{"model":"grok-imagine-image","stream":`+stream+`,"messages":[{"role":"user","content":"hello"}]}`)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), `"code":"unsupported_endpoint"`)
		require.Contains(t, w.Body.String(), "/v1/images/generations")
		require.Contains(t, w.Body.String(), "/v1/images/edits")
		require.NotContains(t, w.Body.String(), "local-test-channel")
	}
	require.Zero(t, calls.Load())
	require.Equal(t, before, api.personalQuota(u))
	var fresh model.Token
	require.NoError(t, model.DB.First(&fresh, token.Id).Error)
	require.Equal(t, token.RemainQuota, fresh.RemainQuota)
	var consumed int64
	require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("user_id = ? AND type = ?", u.Id, model.LogTypeConsume).Count(&consumed).Error)
	require.Zero(t, consumed)
	var ch model.Channel
	require.NoError(t, model.DB.First(&ch, 1).Error)
	require.Equal(t, common.ChannelStatusEnabled, ch.Status)
	require.False(t, service.IsChannelModelCircuitOpen(&ch, name))
}

func TestGrokImagePublicResponsePreservesSettlement(t *testing.T) {
	for _, scenario := range []string{"success", "meta", "stream", "typed", "429"} {
		t.Run(scenario, func(t *testing.T) {
			api := setupEnterpriseAPI(t, false)
			require.NoError(t, model.DB.AutoMigrate(&model.PulseWalletReservation{}, &model.PulseFundingLedger{}))
			calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Debug-Trace", "AUDIT_HEADER")
				w.Header().Set("Set-Cookie", "internal=AUDIT_HEADER")
				w.Header().Set("Content-Type", "application/json")
				switch scenario {
				case "typed":
					io.WriteString(w, `{"error":{"message":"上游 AUDIT_PRIVATE","type":"invalid_request_error","code":"bad_request"}}`)
				case "meta":
					io.WriteString(w, `{"error":{"metadata":{"vendor":"AUDIT_PRIVATE"}}}`)
				case "stream":
					w.Header().Set("Content-Type", "text/event-stream")
					io.WriteString(w, "data: "+`{"type":"error","error":{"message":"上游 AUDIT_PRIVATE"}}`+"\n\ndata: [DONE]\n\n")
				case "429":
					w.Header().Set("Retry-After", "7")
					w.WriteHeader(429)
					io.WriteString(w, `{"error":{"message":"Too many requests for team AUDIT_PRIVATE and model grok-imagine-image. 0/0","type":"rate_limit_error"}}`)
				case "success":
					io.WriteString(w, `{"created":100,"data":[{"url":"https://example.invalid/mock.png"}]}`)
				}
			})
			oldPrices := ratio_setting.ModelPrice2JSONString()
			t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrices)) })
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"grok-imagine-image":0.01}`))
			const name = "grok-imagine-image"
			require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Updates(map[string]any{"type": constant.ChannelTypeXai, "models": name}).Error)
			require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: 1, Enabled: true}).Error)
			u := api.user("mock-image-user")
			require.NoError(t, model.DB.Model(u).Update("quota", 100000).Error)
			token := api.token(u, "probe-image", model.TokenPayerPersonal, map[string]any{"unlimited_quota": false, "remain_quota": 100000})
			before := api.personalQuota(u)
			w := api.relayCall(token, "POST", "/v1/images/generations", `{"model":"grok-imagine-image","prompt":"local mock","n":1}`)
			// Wait for asynchronous refunds before releasing the isolated test DB.
			if scenario == "typed" || scenario == "429" {
				require.Eventually(t, func() bool {
					var updated model.Token
					return model.DB.First(&updated, token.Id).Error == nil && updated.RemainQuota == token.RemainQuota && api.personalQuota(u) == before
				}, 3*time.Second, 20*time.Millisecond)
			}
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ? AND type = ?", u.Id, model.LogTypeConsume).Find(&logs).Error)
			after := api.personalQuota(u)
			var fresh model.Token
			require.NoError(t, model.DB.First(&fresh, token.Id).Error)
			out := w.Body.String()
			require.Equal(t, int32(1), calls.Load())
			if scenario == "429" {
				require.Equal(t, 429, w.Code)
				require.Equal(t, "7", w.Header().Get("Retry-After"))
				require.Contains(t, out, types.RateLimitMessage)
			}
			if scenario == "success" {
				require.Contains(t, out, "mock.png")
			}
			want := int(0.01 * float64(common.QuotaPerUnit))
			if scenario == "typed" || scenario == "429" {
				want = 0
				require.Empty(t, logs)
			} else {
				require.Len(t, logs, 1)
				require.Equal(t, want, logs[0].Quota)
			}
			require.Equal(t, want, before-after)
			require.Equal(t, want, token.RemainQuota-fresh.RemainQuota)
			require.NotContains(t, out, "AUDIT_PRIVATE")
			require.Empty(t, w.Header().Get("X-Debug-Trace"))
			require.Empty(t, w.Header().Get("Set-Cookie"))
			if scenario == "meta" || scenario == "stream" {
				require.Contains(t, out, `"error"`)
			}
		})
	}
}
