package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeepSeekWebToolsRelayAndBilling(t *testing.T) {
	const searchModel = "deepseek-web-search"
	const fetchModel = "fixture-web-fetch"
	t.Setenv("DEEPSEEK_WEB_SEARCH_MODEL", "")
	t.Setenv("DEEPSEEK_WEB_FETCH_MODEL", fetchModel)

	api := setupEnterpriseAPI(t, false)
	require.NoError(t, model.DB.AutoMigrate(&model.PulseWalletReservation{}, &model.PulseFundingLedger{}))
	type upstreamResponse struct {
		status int
		body   string
	}
	type upstreamRequest struct {
		method, path, auth, contentType, body string
	}
	responses := make(chan upstreamResponse, 1)
	requests := make(chan upstreamRequest, 5)
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		requests <- upstreamRequest{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), string(body)}
		select {
		case response := <-responses:
			w.Header().Set("Content-Type", "application/json")
			if response.status == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "7")
			}
			w.WriteHeader(response.status)
			_, _ = io.WriteString(w, response.body)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	})

	oldPrices := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(oldPrices)) })
	const configuredPrices = `{"deepseek-web-search":0.00075,"fixture-web-fetch":0.001}`
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(configuredPrices))
	var other model.Channel
	require.NoError(t, model.DB.First(&other, 1).Error)
	deepseek := model.Channel{
		Id: 2, Name: "DeepSeek web fixture", Type: constant.ChannelTypeDeepSeek,
		Status: common.ChannelStatusEnabled, Key: "web-tool-provider-key", BaseURL: common.GetPointer(other.GetBaseURL() + "/"),
		Group: "default", Models: searchModel + "," + fetchModel,
	}
	require.NoError(t, model.DB.Create(&deepseek).Error)
	for _, name := range []string{searchModel, fetchModel} {
		require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: deepseek.Id, Enabled: true}).Error)
		require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: other.Id, Enabled: true, Priority: common.GetPointer(int64(100))}).Error)
	}
	user := api.user("web-tool-user")
	const initial = 100_000
	require.NoError(t, model.DB.Model(user).Update("quota", initial).Error)
	token := api.token(user, "web", model.TokenPayerPersonal, map[string]any{
		"unlimited_quota": false, "remain_quota": initial,
		"model_limits_enabled": true, "model_limits": searchModel + "," + fetchModel,
	})
	searchOnly := api.token(user, "search-only", model.TokenPayerPersonal, map[string]any{
		"model_limits_enabled": true, "model_limits": searchModel,
	})

	searchPayload := ` { "query": "中文查询", "count": 2, "ori_question": null, "need_content": false, "localization": "", "extra":9007199254740993 } `
	fetchPayload := ` {"url":"https://example.com/a?b=1","model":"cannot-override-route"} `
	for _, path := range []string{constant.DeepSeekSearchPath, constant.DeepSeekFetchPath} {
		w := httptest.NewRecorder()
		api.engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))
		require.Equal(t, http.StatusUnauthorized, w.Code)
	}
	w := api.relayCall(searchOnly, http.MethodPost, constant.DeepSeekFetchPath, strings.ReplaceAll(fetchPayload, "cannot-override-route", searchModel))
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())

	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{}`))
	w = api.relayCall(token, http.MethodPost, constant.DeepSeekSearchPath, searchPayload)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "per-call price")
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(configuredPrices))

	require.NoError(t, model.DB.Model(&model.Ability{}).Where("channel_id = ?", deepseek.Id).Update("enabled", false).Error)
	w = api.relayCall(token, http.MethodPost, constant.DeepSeekSearchPath, searchPayload)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "deepseek_tool_channel_required")
	require.Zero(t, calls.Load())
	require.NoError(t, model.DB.Model(&model.Ability{}).Where("channel_id = ?", deepseek.Id).Update("enabled", true).Error)

	for _, tc := range []struct {
		name, path, payload, response string
		status                        int
		price                         float64
	}{
		{"search success", constant.DeepSeekSearchPath, searchPayload, ` { "results": [{"title":"first","content":""},{"title":"second"}] } `, 200, 0.00075},
		{"fetch success", constant.DeepSeekFetchPath, fetchPayload, `{"title":"","content":"# Article","other":9007199254740993}`, 200, 0.001},
		{"search empty", constant.DeepSeekSearchPath, searchPayload, `{"results":[]}`, 200, 0},
		{"fetch empty", constant.DeepSeekFetchPath, fetchPayload, `{"title":"Only title","content":" \n "}`, 200, 0},
		{"fetch failure", constant.DeepSeekFetchPath, fetchPayload, `{"error":{"param":null,"message":"not found"}}`, 404, 0},
		{"search server error", constant.DeepSeekSearchPath, searchPayload, `{"results":[{"title":"ignore on error"}]}`, 500, 0},
		{"search rate limited", constant.DeepSeekSearchPath, searchPayload, `{ "error":{"message":"slow down","param":null} }`, 429, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := api.personalQuota(user)
			var tokenBefore model.Token
			require.NoError(t, model.DB.First(&tokenBefore, token.Id).Error)
			var countBefore int64
			logs := model.LOG_DB.Model(&model.Log{}).Where("user_id = ? AND type = ?", user.Id, model.LogTypeConsume)
			require.NoError(t, logs.Count(&countBefore).Error)
			attemptsBefore := calls.Load()
			responses <- upstreamResponse{tc.status, tc.response}

			w := api.relayCall(token, http.MethodPost, tc.path, tc.payload)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			require.Equal(t, tc.response, w.Body.String())
			require.Equal(t, "application/json", w.Header().Get("Content-Type"))
			if tc.status == 429 {
				require.Equal(t, "7", w.Header().Get("Retry-After"))
			}
			require.Equal(t, attemptsBefore+1, calls.Load())
			require.Equal(t, upstreamRequest{"POST", tc.path, "Bearer web-tool-provider-key", "application/json", tc.payload}, <-requests)

			charged := int(tc.price * common.QuotaPerUnit)
			require.EventuallyWithT(t, func(collect *assert.CollectT) {
				var storedUser model.User
				var storedToken model.Token
				assert.NoError(collect, model.DB.First(&storedUser, user.Id).Error)
				assert.NoError(collect, model.DB.First(&storedToken, token.Id).Error)
				assert.Equal(collect, before-charged, storedUser.Quota)
				assert.Equal(collect, tokenBefore.RemainQuota-charged, storedToken.RemainQuota)
			}, time.Second, 10*time.Millisecond)
			var countAfter int64
			require.NoError(t, logs.Count(&countAfter).Error)
			if charged == 0 {
				require.Equal(t, countBefore, countAfter)
				return
			}
			require.Equal(t, countBefore+1, countAfter)
			var log model.Log
			require.NoError(t, logs.Order("id desc").First(&log).Error)
			tool := strings.TrimPrefix(tc.path, "/v1/tools/")
			wantModel := searchModel
			if tool == "fetch" {
				wantModel = fetchModel
			}
			require.Equal(t, wantModel, log.ModelName)
			require.Equal(t, charged, log.Quota)
			require.Equal(t, deepseek.Id, log.ChannelId)
			require.Contains(t, log.Other, `"billing_unit":"request"`)
			require.Contains(t, log.Other, `"deepseek_tool":"`+tool+`"`)
		})
	}
}
