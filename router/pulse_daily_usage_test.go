package router

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func signPulseRouterRequest(t *testing.T, method, target, userID, role, key, nonce, body string) *http.Request {
	t.Helper()
	ts := time.Now().Unix()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	bodyHash := sha256.Sum256([]byte(body))
	canonical := strings.Join([]string{
		method, req.URL.EscapedPath(), userID, role,
		strconv.FormatInt(ts, 10), nonce, hex.EncodeToString(bodyHash[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(key))
	_, err := mac.Write([]byte(canonical))
	require.NoError(t, err)
	req.Header.Set("X-Pulse-User-Id", userID)
	req.Header.Set("X-Pulse-Role", role)
	req.Header.Set("X-Pulse-Timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("X-Pulse-Nonce", nonce)
	req.Header.Set("X-Pulse-Signature", hex.EncodeToString(mac.Sum(nil)))
	return req
}

func TestPulseDailyUsageRouteEndToEnd(t *testing.T) {
	oldGlobalRL := common.GlobalApiRateLimitEnable
	oldPulseRL := common.PulseBenefitRateLimitEnable
	oldRedis := common.RedisEnabled
	oldLogConsume := common.LogConsumeEnabled
	oldOverrides := common.GetPulseConfigOverrides()
	common.GlobalApiRateLimitEnable = false
	common.PulseBenefitRateLimitEnable = false
	common.RedisEnabled = false
	common.LogConsumeEnabled = true
	t.Cleanup(func() {
		common.GlobalApiRateLimitEnable = oldGlobalRL
		common.PulseBenefitRateLimitEnable = oldPulseRL
		common.RedisEnabled = oldRedis
		common.LogConsumeEnabled = oldLogConsume
		common.ReplacePulseConfig(oldOverrides)
	})

	const root = "0123456789abcdef0123456789abcdef"
	const derivedKey = "8fec39829e502445230624c42244098b5a90e25e9ece66f48f3639d088381de3"
	t.Setenv("PULSE_ENV", "test")
	t.Setenv("PULSE_SERVICE_HMAC_SECRET", root)
	t.Setenv("PULSE_SERVICE_HMAC_SECRET_PREVIOUS", "")
	t.Setenv("PULSE_USAGE_HMAC_SECRET", "")
	common.ReplacePulseConfig(nil)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	prevLogDB := model.LOG_DB
	model.LOG_DB = db
	t.Cleanup(func() { model.LOG_DB = prevLogDB })
	require.NoError(t, db.AutoMigrate(&model.Log{}))
	require.NoError(t, model.PurgePulseDailyUsageCache())
	t.Cleanup(func() { _ = model.PurgePulseDailyUsageCache() })

	loc := time.FixedZone("UTC+8", 8*3600)
	now := time.Now().In(loc)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	yesterdayStart := todayStart.AddDate(0, 0, -1)
	yesterdayStr := yesterdayStart.Format("2006-01-02")
	todayStr := todayStart.Format("2006-01-02")

	require.NoError(t, db.Create(&[]model.Log{
		{UserId: 42, Type: model.LogTypeConsume, CreatedAt: yesterdayStart.Unix() + 60, ModelName: "claude-sonnet", Quota: 600, PromptTokens: 100, CompletionTokens: 40},
		{UserId: 42, Type: model.LogTypeConsume, CreatedAt: yesterdayStart.Unix() + 120, ModelName: "gpt-4o", Quota: 400, PromptTokens: 50, CompletionTokens: 25},
		{UserId: 42, Type: model.LogTypeRefund, CreatedAt: yesterdayStart.Unix() + 180, ModelName: "claude-sonnet", Quota: 200},
		{UserId: 42, Type: model.LogTypeConsume, CreatedAt: todayStart.Unix() + 10, ModelName: "gemini-2.5", Quota: 150, PromptTokens: 20, CompletionTokens: 10},
		{UserId: 99, Type: model.LogTypeConsume, CreatedAt: yesterdayStart.Unix() + 60, ModelName: "gpt-4o", Quota: 9999},
	}).Error)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	SetApiRouter(r)

	// 1. Query yesterday via existing GET route.
	wYesterday := httptest.NewRecorder()
	r.ServeHTTP(wYesterday, signPulseRouterRequest(t, http.MethodGet, "/api/internal/pulse/usage/yesterday", "42", "pulse-usage", derivedKey, "router-yesterday-1", ""))
	require.Equal(t, http.StatusOK, wYesterday.Code)
	var yResp struct {
		Date                 string `json:"date"`
		RecordedConsumeQuota *int64 `json:"recorded_consume_quota"`
		Completeness         string `json:"completeness"`
	}
	require.NoError(t, common.Unmarshal(wYesterday.Body.Bytes(), &yResp))
	require.Equal(t, yesterdayStr, yResp.Date)
	require.NotNil(t, yResp.RecordedConsumeQuota)
	require.Equal(t, int64(1000), *yResp.RecordedConsumeQuota)

	// 2. Query yesterday..today via new POST route and confirm exact parity for yesterday.
	dailyBody := `{"start_date":"` + yesterdayStr + `","end_date":"` + todayStr + `"}`
	wDaily := httptest.NewRecorder()
	r.ServeHTTP(wDaily, signPulseRouterRequest(t, http.MethodPost, "/api/internal/pulse/usage/daily", "42", "pulse-usage", derivedKey, "router-daily-1", dailyBody))
	require.Equal(t, http.StatusOK, wDaily.Code)
	require.Equal(t, "no-store", wDaily.Header().Get("Cache-Control"))

	var dResp model.PulseDailyUsageReport
	require.NoError(t, common.Unmarshal(wDaily.Body.Bytes(), &dResp))
	require.Equal(t, yesterdayStr, dResp.StartDate)
	require.Equal(t, todayStr, dResp.EndDate)
	require.Equal(t, "UTC+8", dResp.Timezone)
	require.Equal(t, "unknown", dResp.Completeness)
	require.NotNil(t, dResp.RecordedConsumeQuota)
	require.Equal(t, int64(1150), *dResp.RecordedConsumeQuota)
	require.Len(t, dResp.Days, 2)
	require.Equal(t, *yResp.RecordedConsumeQuota, *dResp.Days[0].RecordedConsumeQuota)
	require.Equal(t, []model.PulseDailyUsageModel{
		{ModelName: "claude-sonnet", RecordedConsumeQuota: 600, RecordCount: 1, PromptTokens: 100, CompletionTokens: 40},
		{ModelName: "gpt-4o", RecordedConsumeQuota: 400, RecordCount: 1, PromptTokens: 50, CompletionTokens: 25},
	}, dResp.Days[0].Models)
	require.False(t, dResp.Days[1].IsFinal)
	require.Equal(t, int64(150), *dResp.Days[1].RecordedConsumeQuota)

	// 3. Reject unsigned query override, unknown user_id field, and wrong role.
	wQuery := httptest.NewRecorder()
	r.ServeHTTP(wQuery, signPulseRouterRequest(t, http.MethodPost, "/api/internal/pulse/usage/daily?user_id=99", "42", "pulse-usage", derivedKey, "router-daily-query", dailyBody))
	require.Equal(t, http.StatusBadRequest, wQuery.Code)

	wUnknown := httptest.NewRecorder()
	r.ServeHTTP(wUnknown, signPulseRouterRequest(t, http.MethodPost, "/api/internal/pulse/usage/daily", "42", "pulse-usage", derivedKey, "router-daily-unknown", `{"start_date":"`+yesterdayStr+`","end_date":"`+todayStr+`","user_id":99}`))
	require.Equal(t, http.StatusBadRequest, wUnknown.Code)

	wWrongRole := httptest.NewRecorder()
	r.ServeHTTP(wWrongRole, signPulseRouterRequest(t, http.MethodPost, "/api/internal/pulse/usage/daily", "42", "pulse-settlement", root, "router-daily-wrong-role", dailyBody))
	require.Equal(t, http.StatusUnauthorized, wWrongRole.Code)
}
