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
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Test-only schema: an upgrade can leave decisions on disk, but neither direct
// nor mapped requests should depend on that table. Normal permissions still apply.
func TestRetirementHistoryDoesNotControlDistribution(t *testing.T) {
	require.NoError(t, i18n.Init())
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB, cache, redis := model.DB, common.MemoryCacheEnabled, common.RedisEnabled
	model.DB, common.MemoryCacheEnabled, common.RedisEnabled = db, false, false
	model.InvalidateModelPermissionCache()
	t.Cleanup(func() {
		model.InvalidateModelPermissionCache()
		model.DB, common.MemoryCacheEnabled, common.RedisEnabled = oldDB, cache, redis
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.ModelPermission{}))
	mapping := `{"alias":"old-model"}`
	ch := model.Channel{Id: 1, Type: constant.ChannelTypeOpenAI, Name: "fixture", Key: "fixture", Group: "public", Models: "old-model,alias,blocked", ModelMapping: &mapping}
	require.NoError(t, db.Create(&ch).Error)
	for _, name := range []string{"old-model", "alias", "blocked"} {
		require.NoError(t, db.Create(&model.Ability{Group: "public", Model: name, ChannelId: ch.Id, Enabled: true, Weight: 100}).Error)
	}
	require.NoError(t, (&model.ModelPermission{ModelName: "blocked", CallScope: model.ModelPermissionScopeNone}).Insert())
	type legacyDecision struct {
		ModelName   string
		Review      string
		EffectiveAt int64
	}
	const table = "model_retirements"
	for _, upgrade := range []bool{false, true} {
		if upgrade {
			require.NoError(t, db.Table(table).AutoMigrate(&legacyDecision{}))
			require.NoError(t, db.Table(table).Create(&legacyDecision{ModelName: "old-model", Review: "approved", EffectiveAt: 1}).Error)
		}
		for _, tc := range []struct{ path, name string }{
			{"/v1/chat/completions", "old-model"},
			{"/v1/responses", "alias"},
			{"/v1/messages", "old-model"},
			{"/v1/chat/completions", "blocked"},
			{"/v1/messages", "blocked"},
		} {
			name := tc.name
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(`{"model":"`+name+`","messages":[]}`))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "public")
			common.SetContextKey(c, constant.ContextKeyUserGroup, "public")
			common.SetContextKey(c, constant.ContextKeyUserRole, common.RoleCommonUser)
			Distribute()(c)
			common.CleanupBodyStorage(c)
			if name == "blocked" {
				require.True(t, c.IsAborted())
				require.Equal(t, http.StatusForbidden, w.Code)
				if tc.path == "/v1/messages" {
					require.Contains(t, w.Body.String(), `"type":"permission_error"`)
				} else {
					require.Contains(t, w.Body.String(), string(types.ErrorCodeAccessDenied))
				}
				continue
			}
			require.False(t, c.IsAborted(), w.Body.String())
			require.Equal(t, ch.Id, c.GetInt("channel_id"))
			candidates, _, err := service.CacheGetSatisfiedChannelCandidates(&service.RetryParam{Ctx: c, TokenGroup: "public", ModelName: name})
			require.NoError(t, err)
			require.Len(t, candidates, 1)
		}
	}
	var rows []legacyDecision
	require.NoError(t, db.Table(table).Find(&rows).Error)
	require.Equal(t, []legacyDecision{{ModelName: "old-model", Review: "approved", EffectiveAt: 1}}, rows)
}
