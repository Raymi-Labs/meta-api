package middleware

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

func TestRetirementDistributeAndRetry(t *testing.T) {
	require.NoError(t, i18n.Init())
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	oldDB, cache, redis := model.DB, common.MemoryCacheEnabled, common.RedisEnabled
	model.DB, common.MemoryCacheEnabled, common.RedisEnabled = db, false, false
	model.InvalidateModelPermissionCache()
	require.NoError(t, db.AutoMigrate(&model.ModelRetirement{}, &model.Channel{}, &model.Ability{}, &model.ModelPermission{}))
	t.Cleanup(func() {
		db.Where("1=1").Delete(&model.ModelRetirement{})
		require.NoError(t, model.RefreshRetirements(context.Background()))
		model.InvalidateModelPermissionCache()
		model.DB, common.MemoryCacheEnabled, common.RedisEnabled = oldDB, cache, redis
		sql, _ := db.DB()
		_ = sql.Close()
	})
	mapping := `{"mixed":"secret-route","secret-route":"retired-1","legacy":"retired-1"}`
	for id := 1; id <= 2; id++ {
		ch := model.Channel{Id: id, Type: constant.ChannelTypeOpenAI, Name: "private-name", Key: "fixture", Models: "mixed", Group: "public", Priority: common.GetPointer(int64(10 - id))}
		if id == 1 {
			ch.ModelMapping = &mapping
			ch.Models = "mixed,legacy"
		}
		require.NoError(t, db.Create(&ch).Error)
		require.NoError(t, db.Create(&model.Ability{Group: "public", Model: "mixed", ChannelId: id, Priority: ch.Priority, Enabled: true, Weight: 100}).Error)
	}
	require.NoError(t, db.Create(&model.ModelRetirement{ModelName: "retired-1", Review: model.RetirementApproved, EffectiveAt: time.Now().Unix() - 1, Source: "https://secret.example", Replacement: "private-fallback"}).Error)
	require.NoError(t, model.RefreshRetirements(context.Background()))
	for _, cached := range []bool{true, false} {
		common.MemoryCacheEnabled = cached
		if cached {
			model.InitChannelCache()
		}
		for _, tc := range []struct {
			path, name, pin string
			status          int
		}{
			{"/v1/chat/completions", "retired-1", "", 410}, {"/v1/responses", "retired-1", "", 410}, {"/v1/messages", "legacy", "", 410}, {"/pg/chat/completions", "retired-1", "", 410}, {"/v1/chat/completions", "mixed", "1", 410}, {"/v1/chat/completions", "mixed", "", 204},
		} {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("POST", tc.path, strings.NewReader(`{"model":"`+tc.name+`","messages":[]}`))
			c.Request.Header.Set("Content-Type", "application/json")
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "public")
			common.SetContextKey(c, constant.ContextKeyUserGroup, "public")
			common.SetContextKey(c, constant.ContextKeyUserRole, common.RoleRootUser)
			if tc.pin != "" {
				common.SetContextKey(c, constant.ContextKeyTokenSpecificChannelId, tc.pin)
			}
			Distribute()(c)
			common.CleanupBodyStorage(c)
			if tc.status == 410 {
				require.True(t, c.IsAborted())
				require.Equal(t, 410, w.Code, w.Body.String())
				if tc.path == "/v1/messages" {
					require.Contains(t, w.Body.String(), `"type":"error"`)
					require.Contains(t, w.Body.String(), `"type":"invalid_request_error"`)
					val, _ := c.Get("final_request_failure")
					apiErr, _ := val.(*types.NewAPIError)
					require.NotNil(t, apiErr)
					require.Equal(t, types.ErrorCodeModelRetired, apiErr.GetErrorCode())
				} else {
					require.Contains(t, w.Body.String(), `"model_retired"`)
				}
				for _, marker := range []string{"secret", "private-", "fixture"} {
					require.NotContains(t, w.Body.String(), marker)
				}
				continue
			}
			require.False(t, c.IsAborted(), w.Body.String())
			require.Equal(t, 2, c.GetInt("channel_id"))
			candidates, _, err := service.CacheGetSatisfiedChannelCandidates(&service.RetryParam{Ctx: c, TokenGroup: "public", ModelName: "mixed", ExcludeChannels: []int{2}})
			require.NoError(t, err)
			require.Empty(t, candidates, "retry cannot fall back to retired mapping")
		}
	}
}
