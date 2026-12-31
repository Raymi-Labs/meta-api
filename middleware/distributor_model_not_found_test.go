package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestDistributeSeparatesUnknownModelFromUnavailableRoutes(t *testing.T) {
	require.NoError(t, i18n.Init())
	oldDB, oldMemory, oldRedis := model.DB, common.MemoryCacheEnabled, common.RedisEnabled
	oldGroups, oldAuto := setting.UserUsableGroups2JSONString(), setting.GetAutoGroups()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	model.DB, common.MemoryCacheEnabled, common.RedisEnabled = db, false, false
	model.InvalidateModelPermissionCache()
	t.Cleanup(func() {
		model.DB, common.MemoryCacheEnabled, common.RedisEnabled = oldDB, oldMemory, oldRedis
		model.InvalidateModelPermissionCache()
		_ = setting.UpdateUserUsableGroupsByJSONString(oldGroups)
		data, _ := common.Marshal(oldAuto)
		_ = setting.UpdateAutoGroupsByJsonString(string(data))
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.Ability{}, &model.Channel{}, &model.ModelPermission{}))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"public":"Public","backup":"Backup"}`))
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["public","backup","private"]`))
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "public", Model: "kimi-k3", ChannelId: 1, Enabled: false},
		{Group: "backup", Model: "backup-model", ChannelId: 2, Enabled: false},
		{Group: "private", Model: "private-model", ChannelId: 3, Enabled: false},
		{Group: "public", Model: "gpt-4-gizmo-*", ChannelId: 1, Enabled: false},
	}).Error)
	for _, tc := range []struct {
		name, model, group, code string
		allowed                  []int
		status                   int
	}{
		{"unknown", "typo", "public", "model_not_found", nil, 404},
		{"disabled", "kimi-k3", "public", "api_error", nil, 503},
		{"foreign_group", "private-model", "public", "model_not_found", nil, 404},
		{"normalized_alias", "gpt-4-gizmo-test", "public", "api_error", nil, 503},
		{"channel_restricted", "kimi-k3", "public", "model_not_found", []int{2}, 404},
		{"empty_channel_scope", "kimi-k3", "public", "model_not_found", []int{}, 404},
		{"auto_disabled", "backup-model", "auto", "api_error", nil, 503},
		{"auto_foreign", "private-model", "auto", "model_not_found", nil, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			body, err := common.Marshal(map[string]any{"model": tc.model, "messages": []any{map[string]any{"role": "user", "content": "test"}}})
			require.NoError(t, err)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(body)))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeyUsingGroup, tc.group)
			common.SetContextKey(c, constant.ContextKeyUserGroup, "public")
			common.SetContextKey(c, constant.ContextKeyUserRole, common.RoleCommonUser)
			if tc.allowed != nil {
				allowed := make(map[int]bool)
				for _, id := range tc.allowed {
					allowed[id] = true
				}
				common.SetContextKey(c, constant.ContextKeyTokenChannelLimitEnabled, true)
				common.SetContextKey(c, constant.ContextKeyTokenChannelLimit, allowed)
			}
			c.Set(common.RequestIdKey, "local-id")
			Distribute()(c)
			require.Equal(t, tc.status, recorder.Code, recorder.Body.String())
			require.Contains(t, recorder.Body.String(), `"code":"`+tc.code+`"`)
			if tc.status == 503 {
				require.Contains(t, recorder.Body.String(), "当前模型服务暂不可用")
				require.Contains(t, recorder.Body.String(), "local-id")
				require.NotContains(t, recorder.Body.String(), "distributor")
				require.NotContains(t, recorder.Body.String(), tc.group)
			}
		})
	}
	require.NoError(t, db.Create(&[]model.Channel{
		{Id: 4, Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Group: "public", Models: "gpt-4-gizmo-*", Key: "test"},
		{Id: 5, Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusManuallyDisabled, Group: "public", Models: "kimi-k3", Key: "test"},
	}).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "public", Model: "gpt-4-gizmo-*", ChannelId: 4, Enabled: true}).Error)
	pin := func(t *testing.T, id, name, group string, status, selected int) {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		defer common.CleanupBodyStorage(c)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"`+name+`","messages":[]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, group)
		common.SetContextKey(c, constant.ContextKeyUserGroup, "public")
		common.SetContextKey(c, constant.ContextKeyUserRole, common.RoleRootUser)
		common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, id)
		Distribute()(c)
		require.Equal(t, status, w.Code, w.Body.String())
		require.Equal(t, selected, c.GetInt("channel_id"))
		require.Equal(t, selected == 0, c.IsAborted())
		require.NotContains(t, w.Body.String(), "no such table")
	}
	pin(t, "4", "gpt-4-gizmo-test", "public", 200, 4)
	pin(t, "4", "gpt-4-gizmo-test", "backup", 404, 0)
	pin(t, "4", "kimi-k3", "public", 404, 0)
	pin(t, "5", "kimi-k3", "public", 503, 0)
	pin(t, "5", "gpt-4-gizmo-test", "public", 200, 4)
	pin(t, "999", "typo", "public", 400, 0)
	require.NoError(t, db.Migrator().DropTable(&model.Ability{}))
	pin(t, "4", "typo", "public", 503, 0)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	require.True(t, hasConfiguredRequestModel(c, "kimi-k3", "public"), "database errors must remain availability errors")
}
