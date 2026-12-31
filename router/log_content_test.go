package router

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRequestContentLogRBACAndEndpoints(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, h.db.AutoMigrate(&model.RequestContentLog{}))
	restoreContentDB := model.SetContentLogDBForTest(h.db)
	t.Cleanup(restoreContentDB)
	require.NoError(t, model.MigrateAdminRBAC(h.db))

	root := h.createUser("content_root", common.RoleRootUser)
	legacyStaff := h.createUser("content_legacy", common.RoleAdminUser)
	authorizedStaff := h.createUser("content_reader", common.RoleCommonUser)
	customer := h.createUser("content_customer", common.RoleCommonUser)

	// Bind legacyStaff to legacy_admin.
	var legacyRole model.AdminRole
	require.NoError(t, h.db.Where("code = ?", constant.AdminRoleCodeLegacyAdmin).First(&legacyRole).Error)
	_, _, err := model.SetUserAdminRoles(legacyStaff.Id, []int{legacyRole.Id}, root.Id, root.Username)
	require.NoError(t, err)

	// Create a custom role explicitly granted PermLogContentRead.
	customRole, err := model.CreateAdminRole(
		"内容打标分析员",
		"content_analyst",
		"仅用于查看和导出请求内容",
		[]string{constant.PermLogContentRead},
		true,
	)
	require.NoError(t, err)
	_, _, err = model.SetUserAdminRoles(authorizedStaff.Id, []int{customRole.Id}, root.Id, root.Username)
	require.NoError(t, err)

	now := time.Now().Unix()
	const billingNote = "时间倍率 1.5"
	const replyMarker = "private-response-body"
	longReply := replyMarker + strings.Repeat("测试", 140000) + "end"
	replyJSON, err := common.Marshal(service.ExtractedResponseContent{Text: longReply, FinishReason: "end_turn"})
	require.NoError(t, err)
	require.NoError(t, h.db.Create(&model.Log{
		UserId:    customer.Id,
		Username:  customer.Username,
		CreatedAt: now - 10,
		Type:      model.LogTypeConsume,
		ModelName: "claude-sonnet-4-6",
		Group:     "default",
		RequestId: "req-content-001",
		Content:   billingNote,
	}).Error)
	require.NoError(t, model.CreateRequestContentLog(context.Background(), &model.RequestContentLog{
		RequestId:        "req-content-001",
		UserId:           customer.Id,
		Username:         customer.Username,
		GroupName:        "default",
		ModelName:        "claude-sonnet-4-6",
		Protocol:         service.ContentLogProtocolClaudeMessages,
		Endpoint:         "/v1/messages",
		IsStream:         true,
		StatusCode:       200,
		IsSuccess:        true,
		PromptTokens:     50,
		CompletionTokens: 25,
		MessageCount:     1,
		RequestPreview:   "Write a Go parser",
		ResponsePreview:  "Here is a Go parser",
		RequestContent:   `{"messages":[{"role":"user","content":"Write a Go parser"}]}`,
		ResponseContent:  model.ContentLogJSON(replyJSON),
		CreatedAt:        now - 10,
	}))

	doRaw := func(userID, role int, method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("X-Test-User", fmt.Sprintf("%d", userID))
		req.Header.Set("X-Test-Role", fmt.Sprintf("%d", role))
		req.Header.Set("New-Api-User", fmt.Sprintf("%d", userID))
		rec := httptest.NewRecorder()
		h.engine.ServeHTTP(rec, req)
		return rec
	}

	exportURL := fmt.Sprintf("/api/log/content/export?start_timestamp=%d&end_timestamp=%d", now-3600, now+60)

	// 1. Regular user is denied every /api/log/content/* route and /api/log/self omits has_content.
	require.False(t, h.call(customer.Id, common.RoleCommonUser, http.MethodGet, "/api/log/content/status", nil).Success)
	require.Equal(t, http.StatusForbidden, doRaw(customer.Id, common.RoleCommonUser, http.MethodGet, "/api/log/content/req-content-001").Code)
	require.Equal(t, http.StatusForbidden, doRaw(customer.Id, common.RoleCommonUser, http.MethodGet, exportURL).Code)
	require.False(t, h.call(customer.Id, common.RoleCommonUser, http.MethodDelete, fmt.Sprintf("/api/log/content/?target_timestamp=%d", now), nil).Success)

	selfLogs := doRaw(customer.Id, common.RoleCommonUser, http.MethodGet, "/api/log/self")
	require.Equal(t, http.StatusOK, selfLogs.Code)
	require.NotContains(t, selfLogs.Body.String(), `"has_content"`)

	// 2. legacy_admin does NOT automatically receive PermLogContentRead.
	require.False(t, h.call(legacyStaff.Id, common.RoleAdminUser, http.MethodGet, "/api/log/content/status", nil).Success)
	require.Equal(t, http.StatusForbidden, doRaw(legacyStaff.Id, common.RoleAdminUser, http.MethodGet, "/api/log/content/req-content-001").Code)
	require.Equal(t, http.StatusForbidden, doRaw(legacyStaff.Id, common.RoleAdminUser, http.MethodGet, exportURL).Code)
	legacyList := doRaw(legacyStaff.Id, common.RoleAdminUser, http.MethodGet, "/api/log/")
	require.Equal(t, http.StatusOK, legacyList.Code)
	require.NotContains(t, legacyList.Body.String(), `"has_content":true`)

	// 3. Explicitly authorized custom role CAN read detail, export JSONL, and see has_content=true,
	//    but still cannot call Root-only status or cleanup.
	authList := doRaw(authorizedStaff.Id, common.RoleAdminUser, http.MethodGet, "/api/log/")
	require.Equal(t, http.StatusOK, authList.Code)
	require.Contains(t, authList.Body.String(), `"has_content":true`)

	// Even a content reader only gets billing details through the usage log UI.
	rootList := doRaw(root.Id, common.RoleRootUser, http.MethodGet, "/api/log/")
	window := fmt.Sprintf("?start_timestamp=%d&end_timestamp=%d", now-3600, now+60)
	rootCSV := doRaw(root.Id, common.RoleRootUser, http.MethodGet, "/api/log/export"+window)
	selfCSV := doRaw(customer.Id, common.RoleCommonUser, http.MethodGet, "/api/log/self/export"+window)
	require.Contains(t, rootCSV.Header().Get("Content-Type"), "text/csv")
	require.Contains(t, selfCSV.Header().Get("Content-Type"), "text/csv")
	for _, rec := range []*httptest.ResponseRecorder{selfLogs, legacyList, authList, rootList, rootCSV, selfCSV} {
		require.Equal(t, http.StatusOK, rec.Code)
		body := rec.Body.String()
		require.Contains(t, body, "req-content-001")
		require.Contains(t, body, billingNote)
		require.NotContains(t, body, "Write a Go parser")
		require.NotContains(t, body, "Here is a Go parser")
		require.NotContains(t, body, replyMarker)
	}

	authDetail := h.call(authorizedStaff.Id, common.RoleAdminUser, http.MethodGet, "/api/log/content/req-content-001", nil)
	require.True(t, authDetail.Success, authDetail.Message)
	detailBytes, err := common.Marshal(authDetail.Data)
	require.NoError(t, err)
	var detail struct {
		RequestId string `json:"request_id"`
		Request   struct {
			Messages []service.ExtractedMessage `json:"messages"`
		} `json:"request"`
		Response service.ExtractedResponseContent `json:"response"`
	}
	require.NoError(t, common.Unmarshal(detailBytes, &detail))
	require.Equal(t, "req-content-001", detail.RequestId)
	require.Len(t, detail.Request.Messages, 1)
	require.Equal(t, "Write a Go parser", detail.Request.Messages[0].Content)
	require.Equal(t, longReply, detail.Response.Text)

	authExport := doRaw(authorizedStaff.Id, common.RoleAdminUser, http.MethodGet, exportURL)
	require.Equal(t, http.StatusOK, authExport.Code)
	require.Contains(t, authExport.Header().Get("Content-Type"), "application/x-ndjson")
	scanner := bufio.NewScanner(bytes.NewReader(authExport.Body.Bytes()))
	scanner.Buffer(nil, 2<<20)
	var exportedLines []map[string]any
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var obj map[string]any
		require.NoError(t, common.Unmarshal([]byte(line), &obj))
		exportedLines = append(exportedLines, obj)
	}
	require.NoError(t, scanner.Err())
	require.Len(t, exportedLines, 1)
	require.Equal(t, "req-content-001", exportedLines[0]["request_id"])
	require.Equal(t, longReply, exportedLines[0]["response"].(map[string]any)["text"])

	require.False(t, h.call(authorizedStaff.Id, common.RoleAdminUser, http.MethodGet, "/api/log/content/status", nil).Success)
	require.False(t, h.call(authorizedStaff.Id, common.RoleAdminUser, http.MethodDelete, fmt.Sprintf("/api/log/content/?target_timestamp=%d", now), nil).Success)

	// 4. Root can read status, update option, and clean history.
	rootStatus := h.call(root.Id, common.RoleRootUser, http.MethodGet, "/api/log/content/status", nil)
	require.True(t, rootStatus.Success, rootStatus.Message)

	rootDelete := h.call(root.Id, common.RoleRootUser, http.MethodDelete, fmt.Sprintf("/api/log/content/?target_timestamp=%d", now+10), nil)
	require.True(t, rootDelete.Success, rootDelete.Message)
	require.EqualValues(t, 1, rootDelete.Data)
}

func TestRelayEndToEndContentLogCapture(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service.InitHttpClient()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		if strings.Contains(string(bodyBytes), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-5\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Streamed \"}}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"model\":\"gpt-5\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"answer.\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"chatcmpl-2","object":"chat.completion","model":"gpt-5","choices":[{"index":0,"message":{"role":"assistant","content":"Non-stream answer."},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":6,"total_tokens":18}}`))
	}))
	defer upstream.Close()

	t.Setenv("ROUTE_INSIGHT_ENABLED", "false")
	t.Cleanup(routeinsight.SetHealthForTesting())
	oldRatio := ratio_setting.ModelRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gpt-5":1}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio)) })

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Channel{}, &model.Ability{}, &model.Log{}, &model.RequestContentLog{}, &model.UserSubscription{}, &model.SubscriptionPreConsumeRecord{}, &model.ContentSafetyViolation{}, &model.PulseWalletReservation{}, &model.PulseFundingLedger{}, &model.RouteAttemptMetric{}, &model.RouteShadowMetric{}, &model.RouteShadowMinuteMetric{}))

	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldRedis, oldMemory, oldBatch, oldConsume, oldSQLite, oldCount, oldRetry := common.RedisEnabled, common.MemoryCacheEnabled, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, constant.CountToken, common.RetryTimes
	model.DB, model.LOG_DB = db, db
	common.RedisEnabled, common.MemoryCacheEnabled, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, constant.CountToken, common.RetryTimes = false, false, false, true, true, false, 0
	restoreContentDB := model.SetContentLogDBForTest(db)
	service.ResetContentLogWriterForTest()
	restoreSetting := operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{
		Enabled:                 true,
		SampleRate:              100,
		MaxRecordsPerUserPerDay: 10,
		MaxRequestChars:         8192,
		MaxResponseChars:        8192,
		RecordOnlySuccess:       true,
		IncludeSystemPrompt:     true,
		IncludeReasoning:        true,
	})
	t.Cleanup(func() {
		service.ResetContentLogWriterForTest()
		restoreSetting()
		restoreContentDB()
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.RedisEnabled, common.MemoryCacheEnabled, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, constant.CountToken, common.RetryTimes = oldRedis, oldMemory, oldBatch, oldConsume, oldSQLite, oldCount, oldRetry
		_ = sqlDB.Close()
	})

	u := &model.User{Username: "relay_tag_user", Password: "password1234", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", Quota: 1000000, AffCode: "taguser01"}
	require.NoError(t, db.Create(u).Error)
	tok := &model.Token{UserId: u.Id, Key: "tok-content-relay", Name: "my-key", Status: common.TokenStatusEnabled, UnlimitedQuota: true, Group: "default"}
	require.NoError(t, db.Create(tok).Error)
	baseURL := upstream.URL
	ch := &model.Channel{Name: "test-openai", Type: constant.ChannelTypeOpenAI, Key: "sk-upstream", Status: common.ChannelStatusEnabled, BaseURL: &baseURL, Models: "gpt-5", Group: "default"}
	require.NoError(t, db.Create(ch).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "default", Model: "gpt-5", ChannelId: ch.Id, Enabled: true}).Error)

	invokeRelay := func(reqID string, modelName string, stream bool, userPrompt string, expectStatus int) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		payload := fmt.Sprintf(`{"model":"%s","stream":%t,"messages":[{"role":"system","content":"Tagging sys"},{"role":"user","content":"%s"}]}`, modelName, stream, userPrompt)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(payload))
		c.Request.Header.Set("Content-Type", "application/json")
		if stream {
			c.Request.Header.Set("X-Test-Stream", "1")
		}
		c.Set(common.RequestIdKey, reqID)
		c.Set("id", u.Id)
		c.Set("username", u.Username)
		c.Set("token_id", tok.Id)
		c.Set("token_name", tok.Name)
		c.Set("group", "default")
		c.Set("token_group", "default")
		c.Set("original_model", modelName)
		middleware.SetupContextForSelectedChannel(c, ch, modelName)
		c.Set("user_quota", u.Quota)
		c.Set("token_unlimited_quota", true)
		common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUserQuota, u.Quota)
		common.SetContextKey(c, constant.ContextKeyTokenUnlimited, true)
		t.Cleanup(func() { common.CleanupBodyStorage(c) })

		controller.Relay(c, types.RelayFormatOpenAI)
		require.Equal(t, expectStatus, rec.Code, rec.Body.String())
	}

	invokeRelay("relay-e2e-nonstream", "gpt-5", false, "Help me refactor SQL", http.StatusOK)
	invokeRelay("relay-e2e-stream", "gpt-5", true, "Write unit tests", http.StatusOK)

	// Pre-channel failure with RecordOnlySuccess=false must not panic when ChannelMeta is nil.
	operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{
		Enabled:                 true,
		SampleRate:              100,
		MaxRecordsPerUserPerDay: 10,
		MaxRequestChars:         8192,
		MaxResponseChars:        8192,
		RecordOnlySuccess:       false,
		IncludeSystemPrompt:     true,
		IncludeReasoning:        true,
	})
	invokeRelay("relay-e2e-prechannel-fail", "unpriced-model", false, "Trigger pricing failure", http.StatusInternalServerError)

	// Disable and verify no row is captured.
	operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{Enabled: false})
	invokeRelay("relay-e2e-disabled", "gpt-5", false, "Should not be stored", http.StatusOK)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, service.FlushContentLogWriter(ctx))
	_ = routeinsight.Flush(ctx)

	nonStreamRow, err := model.GetRequestContentLogByRequestID(context.Background(), "relay-e2e-nonstream")
	require.NoError(t, err)
	require.Equal(t, "Help me refactor SQL", nonStreamRow.RequestPreview)
	require.Equal(t, "Non-stream answer.", nonStreamRow.ResponsePreview)
	require.False(t, nonStreamRow.IsStream)
	require.True(t, nonStreamRow.IsSuccess)

	streamRow, err := model.GetRequestContentLogByRequestID(context.Background(), "relay-e2e-stream")
	require.NoError(t, err)
	require.Equal(t, "Write unit tests", streamRow.RequestPreview)
	require.Equal(t, "Streamed answer.", streamRow.ResponsePreview)
	require.True(t, streamRow.IsStream)
	require.True(t, streamRow.IsSuccess)

	failRow, err := model.GetRequestContentLogByRequestID(context.Background(), "relay-e2e-prechannel-fail")
	require.NoError(t, err)
	require.False(t, failRow.IsSuccess)
	require.Equal(t, http.StatusInternalServerError, failRow.StatusCode)
	require.Equal(t, "Trigger pricing failure", failRow.RequestPreview)
	require.Contains(t, failRow.ResponseContent, "unpriced-model")

	_, err = model.GetRequestContentLogByRequestID(context.Background(), "relay-e2e-disabled")
	require.Error(t, err)
}
