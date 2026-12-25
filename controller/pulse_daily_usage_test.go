package controller

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPulseYesterdayRejectsOverridesAndDisabledLogs(t *testing.T) {
	old := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() { common.LogConsumeEnabled = old })
	for _, tc := range []struct {
		url    string
		id     uint64
		status int
	}{{"/", 0, 401}, {"/?user_id=2", 1, 400}, {"/", 1, 503}} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, tc.url, nil)
		c.Set("pulse_service_user_id", tc.id)
		PulseYesterdayUsage(c)
		require.Equal(t, tc.status, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}
}

func TestPulseDailyUsageValidationAndErrorResponses(t *testing.T) {
	oldNow := pulseUsageNow
	fixedNow := time.Date(2026, 12, 25, 12, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	pulseUsageNow = func() time.Time { return fixedNow }
	t.Cleanup(func() { pulseUsageNow = oldNow })

	oldEnabled := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = oldEnabled })

	require.NoError(t, model.PurgePulseDailyUsageCache())
	t.Cleanup(func() { _ = model.PurgePulseDailyUsageCache() })

	call := func(url string, id uint64, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, url, strings.NewReader(body))
		c.Set("pulse_service_user_id", id)
		PulseDailyUsage(c)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}

	// Auth checks
	require.Equal(t, http.StatusUnauthorized, call("/", 0, `{"start_date":"2026-12-24","end_date":"2026-12-24"}`).Code)
	require.Equal(t, http.StatusUnauthorized, call("/", math.MaxUint64, `{"start_date":"2026-12-24","end_date":"2026-12-24"}`).Code)

	// Invalid request shapes (query override, malformed JSON, unknown user_id field, trailing JSON, oversized body)
	for _, tc := range []struct {
		name string
		url  string
		body string
	}{
		{"query-override", "/?user_id=2", `{"start_date":"2026-12-24","end_date":"2026-12-24"}`},
		{"empty-body", "/", ``},
		{"malformed-json", "/", `{`},
		{"unknown-user-id", "/", `{"start_date":"2026-12-24","end_date":"2026-12-24","user_id":2}`},
		{"trailing-json", "/", `{"start_date":"2026-12-24","end_date":"2026-12-24"}{}`},
		{"wrong-type", "/", `{"start_date":20261224,"end_date":"2026-12-24"}`},
		{"oversized-body", "/", `{"start_date":"2026-12-24","end_date":"2026-12-24"}` + strings.Repeat(" ", pulseDailyUsageMaxBodyBytes+10)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := call(tc.url, 1, tc.body)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.Contains(t, w.Body.String(), `"invalid_request"`)
		})
	}

	// Invalid date ranges
	for _, body := range []string{
		`{}`,
		`{"start_date":"2026-12-24"}`,
		`{"start_date":"2026-12-25","end_date":"2026-12-24"}`,
		`{"start_date":"2026-12-25","end_date":"2026-12-26"}`,
		`{"start_date":"2026-11-24","end_date":"2026-12-25"}`,
		`{"start_date":"2025-12-24","end_date":"2025-12-25"}`,
		`{"start_date":"2026-2-24","end_date":"2026-12-24"}`,
	} {
		w := call("/", 1, body)
		require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", body)
		require.Contains(t, w.Body.String(), `"invalid_date_range"`)
	}

	// Disabled consume logs -> 503 for valid range, still 400 for invalid range
	common.LogConsumeEnabled = false
	w := call("/", 1, `{"start_date":"2026-12-24","end_date":"2026-12-24"}`)
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.Contains(t, w.Body.String(), `"usage_logs_disabled"`)
	w = call("/", 1, `{"start_date":"2026-12-26","end_date":"2026-12-26"}`)
	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Body.String(), `"invalid_date_range"`)

	// Database unavailable -> 503 usage_unavailable
	common.LogConsumeEnabled = true
	prevLogDB := model.LOG_DB
	model.LOG_DB = nil
	t.Cleanup(func() { model.LOG_DB = prevLogDB })
	w = call("/", 1, `{"start_date":"2026-12-24","end_date":"2026-12-24"}`)
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.Contains(t, w.Body.String(), `"usage_unavailable"`)
}

func TestPulseDailyUsageSuccessResponse(t *testing.T) {
	db := useControllerCapacityTestDB(t)
	prevLogDB := model.LOG_DB
	model.LOG_DB = db
	t.Cleanup(func() { model.LOG_DB = prevLogDB })
	require.NoError(t, db.AutoMigrate(&model.Log{}))
	require.NoError(t, model.PurgePulseDailyUsageCache())
	t.Cleanup(func() { _ = model.PurgePulseDailyUsageCache() })

	oldEnabled := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = oldEnabled })

	loc := time.FixedZone("UTC+8", 8*3600)
	fixedNow := time.Date(2026, 12, 25, 12, 0, 0, 0, loc)
	oldNow := pulseUsageNow
	pulseUsageNow = func() time.Time { return fixedNow }
	t.Cleanup(func() { pulseUsageNow = oldNow })

	require.NoError(t, db.Create(&[]model.Log{
		{UserId: 9, Type: model.LogTypeConsume, CreatedAt: time.Date(2026, 12, 24, 10, 0, 0, 0, loc).Unix(), ModelName: "claude-sonnet", Quota: 1500, PromptTokens: 300, CompletionTokens: 120},
		{UserId: 9, Type: model.LogTypeRefund, CreatedAt: time.Date(2026, 12, 24, 11, 0, 0, 0, loc).Unix(), ModelName: "claude-sonnet", Quota: 500},
		{UserId: 10, Type: model.LogTypeConsume, CreatedAt: time.Date(2026, 12, 24, 10, 0, 0, 0, loc).Unix(), ModelName: "gpt-4o", Quota: 9999},
	}).Error)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"start_date":"2026-12-23","end_date":"2026-12-25"}`))
	c.Set("pulse_service_user_id", uint64(9))
	PulseDailyUsage(c)

	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	// Ensure empty days serialize recorded_consume_quota as null and models as [].
	require.Contains(t, w.Body.String(), `"recorded_consume_quota":null,"models":[]`)

	var resp model.PulseDailyUsageReport
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
	require.Equal(t, "2026-12-23", resp.StartDate)
	require.Equal(t, "2026-12-25", resp.EndDate)
	require.Equal(t, "UTC+8", resp.Timezone)
	require.Equal(t, "unknown", resp.Completeness)
	require.NotNil(t, resp.RecordedConsumeQuota)
	require.Equal(t, int64(1500), *resp.RecordedConsumeQuota)
	require.Len(t, resp.Days, 3)
	require.Nil(t, resp.Days[0].RecordedConsumeQuota)
	require.True(t, resp.Days[0].IsFinal)
	require.NotNil(t, resp.Days[1].RecordedConsumeQuota)
	require.Equal(t, int64(1500), *resp.Days[1].RecordedConsumeQuota)
	require.True(t, resp.Days[1].IsFinal)
	require.Equal(t, []model.PulseDailyUsageModel{
		{ModelName: "claude-sonnet", RecordedConsumeQuota: 1500, RecordCount: 1, PromptTokens: 300, CompletionTokens: 120},
	}, resp.Days[1].Models)
	require.Nil(t, resp.Days[2].RecordedConsumeQuota)
	require.False(t, resp.Days[2].IsFinal)
}
