package controller

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRelayVerifiedOutputLimitBeforeBilling(t *testing.T) {
	const name = "gpt-6.2-sol"
	db := useControllerCapacityTestDB(t)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Model{}, &model.ModelPermission{}, &model.Ability{}, &model.Log{}, &model.ContentSafetyViolation{}, &model.PulseWalletReservation{}, &model.PulseFundingLedger{}, &model.QuotaNoticeSignal{}, &model.QuotaNotice{}, &model.UserSubscription{}, &model.GroupHealthMetric{}, &model.GroupHealthHalfHourMetric{}))
	oldRedis, oldSQLite, oldLog, oldConsume := common.RedisEnabled, common.UsingSQLite, constant.ErrorLogEnabled, common.LogConsumeEnabled
	common.RedisEnabled, common.UsingSQLite, constant.ErrorLogEnabled, common.LogConsumeEnabled = false, true, true, true
	t.Cleanup(func() {
		common.RedisEnabled, common.UsingSQLite, constant.ErrorLogEnabled, common.LogConsumeEnabled = oldRedis, oldSQLite, oldLog, oldConsume
	})
	oldRatio := ratio_setting.ModelRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gpt-6.2-sol":1}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio)) })
	service.InitTokenEncoders()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	client := service.GetHttpClient()
	previous := client.Transport
	t.Cleanup(func() { client.Transport = previous })
	calls := 0
	client.Transport = healthTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		payload, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		reply := `{"id":"chat","model":"gpt-6.2-sol","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
		field := "max_completion_tokens"
		if strings.HasSuffix(r.URL.Path, "/responses") {
			field = "max_output_tokens"
			reply = `{"id":"resp","object":"response","model":"gpt-6.2-sol","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`
		}
		require.EqualValues(t, 128000, gjson.GetBytes(payload, field).Int())
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	const balance = 72516814
	user := model.User{Id: 949801, Username: "output-guard", AffCode: "output-guard", Status: common.UserStatusEnabled, Group: "default", Quota: balance, Setting: `{"billing_preference":"wallet_only","quota_blocked_notify_enabled":true}`}
	token := model.Token{Id: 949802, UserId: user.Id, Key: "syntheticoutputlimit", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}
	channel := model.Channel{Id: 949803, Type: constant.ChannelTypeOpenAI, Name: "fixture", Key: "synthetic", Status: common.ChannelStatusEnabled}
	for _, row := range []any{&user, &token, &channel} {
		require.NoError(t, db.Create(row).Error)
	}
	type endpoint struct {
		path, field, input string
		format             types.RelayFormat
	}
	endpoints := []endpoint{{"/v1/chat/completions", "max_completion_tokens", `"messages":[{"role":"user","content":"private fixture"}]`, types.RelayFormatOpenAI}, {"/v1/responses", "max_output_tokens", `"input":"private fixture"`, types.RelayFormatOpenAIResponses}}
	router := gin.New()
	model.InvalidateModelPermissionCache()
	t.Cleanup(model.InvalidateModelPermissionCache)
	router.Use(middleware.RequestId(), middleware.RequestFailureLog(), middleware.RouteTag("relay"), middleware.TokenAuth(), middleware.BodyStorageCleanup(), middleware.Distribute())
	for _, api := range endpoints {
		router.POST(api.path, func(c *gin.Context) {
			Relay(c, api.format)
		})
	}
	submit := func(api endpoint, requested int, stream bool) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"model":"%s",%s,"%s":%d,"stream":%t}`, name, api.input, api.field, requested, stream)
		req := httptest.NewRequest(http.MethodPost, api.path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer sk-"+token.Key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	seen := map[string]bool{}
	for i := 0; i < 6; i++ {
		api := endpoints[i%2]
		stream := (i/2)%2 == 0
		w := submit(api, 899905181, stream)
		require.Equal(t, 400, w.Code, w.Body.String())
		require.Contains(t, w.Header().Get("Content-Type"), "application/json")
		id := w.Header().Get(common.RequestIdKey)
		require.NotEmpty(t, id)
		require.False(t, seen[id])
		seen[id] = true
		body := w.Body.String()
		require.Equal(t, "invalid_request_error", gjson.Get(body, "error.type").Str)
		require.Equal(t, "max_tokens_exceeded", gjson.Get(body, "error.code").Str)
		require.Equal(t, api.field, gjson.Get(body, "error.param").Str)
		for _, s := range []string{"128000", "899905181", id} {
			require.Contains(t, body, s)
		}
		var row model.Log
		require.NoError(t, db.Where("user_id = ? AND request_id = ?", user.Id, id).First(&row).Error)
		require.Equal(t, model.LogTypeError, row.Type)
		require.Equal(t, name, row.ModelName)
		require.Equal(t, stream, row.IsStream)
		for _, s := range []string{"128000", "899905181", api.field} {
			require.Contains(t, row.Content, s)
		}
		require.NotContains(t, row.Other, "private fixture")
		require.Equal(t, "user_request", gjson.Get(row.Other, "failure_class").Str)
		require.Equal(t, "invalid_request", gjson.Get(row.Other, "failure_category").Str)
		require.False(t, gjson.Get(row.Other, "admin_info.preconsume").Exists())
	}
	require.Zero(t, calls)
	var current model.User
	require.NoError(t, db.First(&current, user.Id).Error)
	require.Equal(t, balance, current.Quota)
	var key model.Token
	require.NoError(t, db.First(&key, token.Id).Error)
	require.Zero(t, key.UsedQuota)
	require.Zero(t, key.QuotaFailureCount)
	require.Equal(t, common.TokenStatusEnabled, key.Status)
	for _, table := range []any{&model.PulseWalletReservation{}, &model.PulseFundingLedger{}, &model.QuotaNoticeSignal{}, &model.QuotaNotice{}} {
		var count int64
		require.NoError(t, db.Model(table).Count(&count).Error)
		require.Zero(t, count)
	}
	var paid int64
	require.NoError(t, db.Model(&model.Log{}).Where("type = ?", model.LogTypeConsume).Count(&paid).Error)
	require.Zero(t, paid)
	// The six failures were caught even before any channel was made available.
	require.NoError(t, db.Create(&model.Ability{Group: "default", Model: name, ChannelId: channel.Id, Enabled: true}).Error)
	for _, api := range endpoints {
		w := submit(api, 128000, false)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "ok")
	}
	require.Equal(t, 2, calls)
	require.NoError(t, db.Model(&model.Log{}).Where("type = ?", model.LogTypeConsume).Count(&paid).Error)
	require.EqualValues(t, 2, paid)

	// A feasible request with an insufficient wallet still takes the billing path.
	require.NoError(t, db.Model(&user).Update("quota", 1).Error)
	w := submit(endpoints[0], 128000, false)
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	require.Equal(t, string(types.ErrorCodeInsufficientUserQuota), gjson.Get(w.Body.String(), "error.code").Str)
	require.Equal(t, 2, calls)
}
