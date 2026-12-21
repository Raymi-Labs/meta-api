package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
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
	const oversizedPage = `{"url":"https://example.com/large"}`
	requests := make(chan upstreamRequest, 5)
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		requests <- upstreamRequest{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), string(body)}
		if string(body) == oversizedPage {
			// The upstream can declare an oversized page without allocating it in this test.
			w.Header().Set("Content-Length", "1073741824")
			w.WriteHeader(http.StatusOK)
			return
		}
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
		Status: common.ChannelStatusEnabled, Key: "web-tool-provider-key", BaseURL: common.GetPointer(other.GetBaseURL() + "/v1/"),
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
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"deepseek-web-search":0.000000001}`))
	w = api.relayCall(token, http.MethodPost, constant.DeepSeekSearchPath, searchPayload)
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Body.String(), "one quota unit")
	require.Zero(t, calls.Load())
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(configuredPrices))

	require.NoError(t, model.DB.Model(&model.Ability{}).Where("channel_id = ?", deepseek.Id).Update("enabled", false).Error)
	w = api.relayCall(token, http.MethodPost, constant.DeepSeekSearchPath, searchPayload)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "unsupported_tool")
	require.NotContains(t, w.Body.String(), "deepseek_tool_channel_required")
	require.Zero(t, calls.Load())
	require.NoError(t, model.DB.Model(&model.Ability{}).Where("channel_id = ?", deepseek.Id).Update("enabled", true).Error)

	for _, tc := range []struct {
		name, path, payload, response string
		status                        int
		price                         float64
	}{
		{"search success", constant.DeepSeekSearchPath, searchPayload, ` { "results": [{"title":"first","content":""},{"title":"second"}] } `, 200, 0.00075},
		{"fetch success", constant.DeepSeekFetchPath, fetchPayload, `{"title":"","content":"# Article","other":9007199254740993}`, 200, 0.001},
		{"nested extension", constant.DeepSeekSearchPath, searchPayload, `{"results":[{"error":{"message":"上游 fixture-private"},"title":"fixture-private"}]}`, 200, 0.00075},
		{"nested failure", constant.DeepSeekSearchPath, searchPayload, `{"results":[{"error":{"message":"上游 fixture-private"}}]}`, 200, 0},
		{"empty with diagnostic", constant.DeepSeekSearchPath, searchPayload, `{"results":[],"message":"上游 fixture-private","code":"vendor-code"}`, 200, 0},
		{"mixed hits", constant.DeepSeekSearchPath, searchPayload, `{"results":[{"error":{"message":"fixture-private"}},{"url":"https://example.invalid","title":"上游文章"}]}`, 200, 0.00075},
		{"search empty", constant.DeepSeekSearchPath, searchPayload, `{"results":[]}`, 200, 0},
		{"search placeholders", constant.DeepSeekSearchPath, searchPayload, `{"results":[null,{}]}`, 200, 0},
		{"invalid JSON", constant.DeepSeekFetchPath, fetchPayload, `{"content":"incomplete"`, 200, 0},
		{"page content is not a provider error", constant.DeepSeekFetchPath, fetchPayload, `{"content":"no available accounts in group fixture"}`, 200, 0.001},
		{"fetch empty", constant.DeepSeekFetchPath, fetchPayload, `{"title":"Only title","content":" \n "}`, 200, 0},
		{"embedded failure", constant.DeepSeekSearchPath, searchPayload, `{"error":{"message":"upstream fixture-private","code":"vendor-code"},"results":[]}`, 200, 0},
		{"plain failure", constant.DeepSeekFetchPath, fetchPayload, "upstream fixture-private", 404, 0},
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
			if tc.name == "mixed hits" {
				require.Contains(t, w.Body.String(), "上游文章")
				require.NotContains(t, w.Body.String(), "fixture-private")
			} else if tc.name == "nested extension" || tc.name == "nested failure" || tc.name == "empty with diagnostic" || tc.status != 200 || tc.name == "embedded failure" || tc.name == "invalid JSON" {
				require.Contains(t, w.Body.String(), `"error":`)
				require.NotContains(t, w.Body.String(), tc.response)
				require.NotContains(t, w.Body.String(), "fixture-private")
				require.NotContains(t, w.Body.String(), "vendor-code")
			} else {
				require.Equal(t, tc.response, w.Body.String())
			}
			require.Contains(t, w.Header().Get("Content-Type"), "application/json")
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
				assert.Equal(collect, tokenBefore.UsedQuota+charged, storedToken.UsedQuota)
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
	// A rejected or empty call must leave *all* payer counters unchanged, not just the wallet.
	assertRefunded := func(t *testing.T, before model.Token, wallet int) {
		t.Helper()
		require.EventuallyWithT(t, func(a *assert.CollectT) {
			var after model.Token
			assert.NoError(a, model.DB.First(&after, before.Id).Error)
			assert.Equal(a, before.RemainQuota, after.RemainQuota)
			assert.Equal(a, before.UsedQuota, after.UsedQuota)
			assert.Equal(a, wallet, api.personalQuota(user))
		}, time.Second, time.Millisecond*10)
	}
	for _, tc := range []upstreamResponse{{200, `{"results":[]}`}, {429, `{"error":{"message":"slow down"}}`}} {
		t.Run("unlimited refund "+http.StatusText(tc.status), func(t *testing.T) {
			var before model.Token
			require.NoError(t, model.DB.First(&before, searchOnly.Id).Error)
			wallet := api.personalQuota(user)
			responses <- tc
			w := api.relayCall(searchOnly, http.MethodPost, constant.DeepSeekSearchPath, searchPayload)
			require.Equal(t, tc.status, w.Code)
			<-requests
			assertRefunded(t, before, wallet)
		})
	}
	t.Run("private diagnostic only in admin log", func(t *testing.T) {
		old := constant.ErrorLogEnabled
		constant.ErrorLogEnabled = true
		t.Cleanup(func() { constant.ErrorLogEnabled = old })
		for _, status := range []int{429, 200} {
			var before model.Token
			require.NoError(t, model.DB.First(&before, token.Id).Error)
			wallet := api.personalQuota(user)
			responses <- upstreamResponse{status, `{"error":{"code":"no_available_accounts","message":"fixture-private-detail"}}`}
			w := api.relayCall(token, http.MethodPost, constant.DeepSeekSearchPath, searchPayload)
			<-requests
			require.Equal(t, status, w.Code)
			require.Contains(t, w.Body.String(), types.ModelBusyMessage)
			require.NotContains(t, w.Body.String(), "fixture-private-detail")
			if status == 429 {
				require.Equal(t, "7", w.Header().Get("Retry-After"))
			}
			var log model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ? AND type = ?", user.Id, model.LogTypeError).Order("id desc").First(&log).Error)
			require.Contains(t, log.Other, "fixture-private-detail")
			require.NotContains(t, log.Content, "fixture-private-detail")
			assertRefunded(t, before, wallet)
		}
	})
	t.Run("oversized page costs nothing", func(t *testing.T) {
		var before model.Token
		require.NoError(t, model.DB.First(&before, token.Id).Error)
		wallet := api.personalQuota(user)
		attempts := calls.Load()
		w := api.relayCall(token, http.MethodPost, constant.DeepSeekFetchPath, oversizedPage)
		require.Equal(t, http.StatusBadGateway, w.Code)
		require.Contains(t, w.Body.String(), "请求处理失败")
		require.NotContains(t, w.Body.String(), "DeepSeek")
		require.Equal(t, attempts+1, calls.Load())
		<-requests
		assertRefunded(t, before, wallet)
	})
	t.Run("channel admission before upstream", func(t *testing.T) {
		settings := operation_setting.GetChannelConcurrencySetting()
		old := *settings
		t.Cleanup(func() { *settings = old })
		settings.Enabled = true
		settings.WaitTimeoutMs = 15
		settings.DefaultMaxConcurrency = 1
		var before model.Token
		require.NoError(t, model.DB.First(&before, token.Id).Error)
		wallet := api.personalQuota(user)
		held := middleware.AcquireChannelCapacityForChannel(&deepseek, "fixture-held")
		require.True(t, held.Acquired)
		defer held.Release()
		attempts := calls.Load()
		w := api.relayCall(token, http.MethodPost, constant.DeepSeekSearchPath, searchPayload)
		require.Equal(t, http.StatusServiceUnavailable, w.Code)
		require.NotEmpty(t, w.Header().Get("Retry-After"))
		require.Equal(t, attempts, calls.Load())
		assertRefunded(t, before, wallet)
		held.Release()
		usage, err := middleware.QueryChannelCapacityUsages([]int{deepseek.Id}, time.Minute)
		require.NoError(t, err)
		settings.DefaultRpmLimit = int(usage[deepseek.Id].RpmUsed) + 1
		responses <- upstreamResponse{200, `{"results":[]}`}
		w = api.relayCall(token, http.MethodPost, constant.DeepSeekSearchPath, searchPayload)
		require.Equal(t, 200, w.Code)
		<-requests
		assertRefunded(t, before, wallet)
		var otherBefore model.Token
		require.NoError(t, model.DB.First(&otherBefore, searchOnly.Id).Error)
		w = api.relayCall(searchOnly, http.MethodPost, constant.DeepSeekSearchPath, searchPayload)
		require.Equal(t, 429, w.Code)
		require.NotEmpty(t, w.Header().Get("Retry-After"))
		require.Equal(t, attempts+1, calls.Load())
		assertRefunded(t, otherBefore, wallet)
		active, err := middleware.QueryChannelConcurrency(deepseek.Id)
		require.NoError(t, err)
		require.Zero(t, active)
	})
}

func TestDeepSeekToolChannelTestPermissions(t *testing.T) {
	t.Setenv("DEEPSEEK_WEB_SEARCH_MODEL", "")
	t.Setenv("DEEPSEEK_WEB_FETCH_MODEL", "")
	api := setupEnterpriseAPI(t, false)
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, constant.DeepSeekSearchPath, r.URL.Path)
		assert.Equal(t, "Bearer local-test-upstream-key", r.Header.Get("Authorization"))
		_, _ = io.WriteString(w, `{"results":[{"url":"https://example.com"}]}`)
	})
	const name = "deepseek-web-search"
	const path = "/api/channel/test/1?model=" + name
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Updates(map[string]any{"type": constant.ChannelTypeDeepSeek, "models": name}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: 1, Enabled: true}).Error)
	user := api.user("tool-user")
	admin := api.user("tool-root")
	api.denied(0, 0, http.MethodPost, path, nil, nil)
	api.denied(user.Id, common.RoleCommonUser, http.MethodPost, path, nil, nil)
	check := api.call(admin.Id, common.RoleRootUser, http.MethodGet, path, nil)
	require.False(t, check.Success)
	require.Contains(t, check.Message, "单独测试")
	token := api.token(user, "owned", model.TokenPayerPersonal, nil)
	owned := api.call(user.Id, common.RoleCommonUser, http.MethodPost, "/api/token/test/"+strconv.Itoa(token.Id), map[string]string{"model": name})
	require.False(t, owned.Success)
	require.Contains(t, owned.Message, constant.DeepSeekSearchPath)
	require.Zero(t, calls.Load())

	settings := operation_setting.GetChannelConcurrencySetting()
	old := *settings
	t.Cleanup(func() { *settings = old })
	settings.Enabled, settings.WaitTimeoutMs, settings.DefaultMaxConcurrency = true, 15, 1
	channel, err := model.GetChannelById(1, true)
	require.NoError(t, err)
	held := middleware.AcquireChannelCapacityForChannel(channel, "probe-held")
	require.True(t, held.Acquired)
	defer held.Release()
	api.denied(admin.Id, common.RoleRootUser, http.MethodPost, path, nil, nil)
	require.Zero(t, calls.Load())
	held.Release()
	api.ok(admin.Id, common.RoleRootUser, http.MethodPost, path, nil)
	require.EqualValues(t, 1, calls.Load())
	active, err := middleware.QueryChannelConcurrency(channel.Id)
	require.NoError(t, err)
	require.Zero(t, active)
}
