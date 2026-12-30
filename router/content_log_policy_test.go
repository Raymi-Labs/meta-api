package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestContentLogExportScope(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, h.db.AutoMigrate(&model.RequestContentLog{}))
	t.Cleanup(model.SetContentLogDBForTest(h.db))
	require.NoError(t, model.MigrateAdminRBAC(h.db))
	root := h.createUser("rootcheck", common.RoleRootUser)
	customer := h.createUser("customercheck", common.RoleCommonUser)
	now := time.Now().Unix()
	for _, sample := range []struct {
		id    string
		group string
		kind  int
	}{{"req-accepted", "openai·primary", model.LogTypeConsume}, {"req-rejected", "claude·primary", model.LogTypeError}} {
		require.NoError(t, h.db.Create(&model.Log{UserId: customer.Id, Username: customer.Username, CreatedAt: now - 10, Type: sample.kind, ModelName: "model", Group: sample.group, RequestId: sample.id}).Error)
		require.NoError(t, model.CreateRequestContentLog(context.Background(), &model.RequestContentLog{RequestId: sample.id, UserId: customer.Id, Username: customer.Username, GroupName: sample.group, ModelName: "model", IsSuccess: sample.kind == model.LogTypeConsume, CreatedAt: now - 10}))
	}
	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Test-User", strconv.Itoa(root.Id))
		req.Header.Set("X-Test-Role", strconv.Itoa(common.RoleRootUser))
		req.Header.Set("New-Api-User", strconv.Itoa(root.Id))
		w := httptest.NewRecorder()
		h.engine.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code)
		return w
	}
	for _, q := range []string{"group_vendor=openai", "type=5", "type=1", "group=openai%C2%B7primary", "request_id=req-rejected"} {
		qs := fmt.Sprintf("?start_timestamp=%d&end_timestamp=%d&%s", now-3600, now+60, q)
		list := get("/api/log/" + qs)
		require.Contains(t, list.Body.String(), `"success":true`)
		file := get("/api/log/content/export" + qs)
		require.Contains(t, file.Header().Get("Content-Type"), "application/x-ndjson")
		var a, b []string
		for _, id := range []string{"req-accepted", "req-rejected"} {
			if strings.Contains(list.Body.String(), id) {
				a = append(a, id)
			}
			if strings.Contains(file.Body.String(), id) {
				b = append(b, id)
			}
		}
		require.Equal(t, a, b, q)
	}
}

func TestContentLogPartialOptions(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, model.MigrateAdminRBAC(h.db))
	root := h.createUser("rootcheck", common.RoleRootUser)
	oldOptions := common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() { common.OptionMap = oldOptions })
	t.Cleanup(operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{Enabled: false, SampleRate: 100, IncludeReasoning: true}))
	put := func(key, value string) rbacResp {
		return h.call(root.Id, common.RoleRootUser, http.MethodPut, "/api/option/", map[string]any{"key": "content_log_setting." + key, "value": value})
	}
	require.False(t, put("enabled", "true").Success)
	require.False(t, put("include_users", "42").Success)
	fields := make(map[string]string)
	for name, v := range operation_setting.ContentLogDefaults() {
		fields["content_log_setting."+name] = v
	}
	save := func() rbacResp {
		payload, err := common.Marshal(fields)
		require.NoError(t, err)
		return put("bundle", string(payload))
	}
	fields["content_log_setting.enabled"] = "true"
	fields["content_log_setting.include_users"] = strings.Repeat("test-user,", 450)
	require.False(t, save().Success)
	require.False(t, operation_setting.GetContentLogSetting().Enabled)
	delete(fields, "content_log_setting.include_users")
	require.False(t, save().Success)
	require.False(t, operation_setting.GetContentLogSetting().Enabled)
	fields["content_log_setting.include_users"] = "42"
	fields["content_log_setting.max_request_chars"] = "0"
	fields["content_log_setting.max_response_chars"] = "65536"
	result := save()
	require.True(t, result.Success, result.Message)
	require.Zero(t, operation_setting.GetContentLogSetting().MaxRequestChars)
	require.Equal(t, 65536, operation_setting.GetContentLogSetting().MaxResponseChars)
	fields["content_log_setting.max_response_chars"] = "0"
	require.True(t, save().Success)
	require.Zero(t, operation_setting.GetContentLogSetting().MaxResponseChars)
	require.True(t, operation_setting.GetContentLogSetting().Enabled)
	require.True(t, operation_setting.GetContentLogSetting().MatchesUser(42, "alice"))
	fields["content_log_setting.include_users"] = ""
	fields["content_log_setting.sample_rate"] = "0"
	require.False(t, save().Success)
	require.Zero(t, operation_setting.GetContentLogSetting().MaxResponseChars)
	require.False(t, operation_setting.GetContentLogSetting().MatchesUser(7, "bob"))
	var row model.Option
	require.NoError(t, h.db.Where(&model.Option{Key: "content_log_setting.include_users"}).First(&row).Error)
	require.Equal(t, "42", row.Value)
}

func TestContentLogThinkingPolicy(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, h.db.AutoMigrate(&model.RequestContentLog{}))
	t.Cleanup(model.SetContentLogDBForTest(h.db))
	t.Cleanup(operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{Enabled: true, SampleRate: 100, IncludeReasoning: false}))
	service.ResetContentLogWriterForTest()
	t.Cleanup(service.ResetContentLogWriterForTest)
	for _, convert := range []bool{false, true} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"test","messages":[{"role":"user","content":"Hello"}],"stream":true}`))
		defer common.CleanupBodyStorage(c)
		w := service.MaybeStartContentLogCapture(c, types.RelayFormatOpenAI, 1, "alice", "vip", "test", true)
		require.NotNil(t, w)
		c.Writer = w
		helper.SetEventStreamHeaders(c)
		info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-5"}, RelayFormat: types.RelayFormatOpenAI, IsStream: true}
		info.ThinkingContentInfo.IsFirstThinkingContent = true
		for _, d := range []string{`{"choices":[{"index":0,"delta":{"reasoning_content":"fixture_plan"}}]}`, `{"choices":[{"index":0,"delta":{"content":"final reply"}}]}`} {
			require.NoError(t, openai.HandleStreamFormat(c, info, d, false, convert))
		}
		require.Contains(t, rec.Body.String(), "fixture_plan")
		require.Contains(t, rec.Body.String(), "final reply")
		w.FinalizeAndEnqueue(c, service.ContentLogCaptureMeta{RequestID: fmt.Sprintf("think-%v", convert), UserID: 1, GroupName: "vip"}, true, "")
	}
	require.NoError(t, service.FlushContentLogWriter(context.Background()))
	for _, convert := range []bool{false, true} {
		row, err := model.GetRequestContentLogByRequestID(context.Background(), fmt.Sprintf("think-%v", convert))
		require.NoError(t, err)
		require.Contains(t, row.ResponseContent, "final reply")
		require.NotContains(t, row.ResponseContent, "fixture_plan")
		require.NotContains(t, row.ResponsePreview, "fixture_plan")
	}
}
