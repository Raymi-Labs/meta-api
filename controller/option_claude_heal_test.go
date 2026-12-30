package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUpdateOptionClaudeThinkingSignatureHealEnabled(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Invalid boolean values must be rejected before touching the DB.
	for _, value := range []string{`"maybe"`, `"2"`, `""`} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/option/", strings.NewReader(`{"key":"claude.thinking_signature_heal_enabled","value":`+value+`}`))
		UpdateOption(c)
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), `"success":false`)
	}

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	oldDB := model.DB
	common.OptionMapRWMutex.RLock()
	previous := common.OptionMap
	common.OptionMapRWMutex.RUnlock()
	oldVal := model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled
	model.DB = db
	t.Cleanup(func() {
		model.DB = oldDB
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previous
		common.OptionMapRWMutex.Unlock()
		model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled = oldVal
	})
	model.InitOptionMap()
	require.True(t, model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled)

	// Default value is exported in GET /api/option/.
	common.OptionMapRWMutex.RLock()
	exported := common.OptionMap["claude.thinking_signature_heal_enabled"]
	common.OptionMapRWMutex.RUnlock()
	require.Equal(t, "true", exported)

	// Toggle off via PUT /api/option/.
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/option/", strings.NewReader(`{"key":"claude.thinking_signature_heal_enabled","value":false}`))
	UpdateOption(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"success":true`)
	require.False(t, model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled)

	const key = "claude.thinking_signature_heal_enabled"
	var stored model.Option
	require.NoError(t, db.Where(&model.Option{Key: key}).First(&stored).Error)
	require.Equal(t, "false", stored.Value)
	require.Equal(t, "false", config.GlobalConfig.ExportAllConfigs()[key])
	require.NoError(t, config.GlobalConfig.SaveToDB(func(k, v string) error {
		if k == key {
			require.Equal(t, "false", v)
			return model.UpdateOption(k, v)
		}
		return nil
	}))

	// A malformed stored value must not overwrite the last known good state.
	require.Error(t, model.UpdateOption(key, "maybe"))
	require.NoError(t, db.Model(&stored).Update("value", "invalid").Error)
	model.InitOptionMap()
	_, enabled := model_setting.ClaudeSignatureHealSettings()
	require.False(t, enabled)
	common.OptionMapRWMutex.RLock()
	exported = common.OptionMap[key]
	common.OptionMapRWMutex.RUnlock()
	require.Equal(t, "false", exported)

	// Toggle back on via string "true".
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodPut, "/api/option/", strings.NewReader(`{"key":"claude.thinking_signature_heal_enabled","value":"true"}`))
	UpdateOption(c2)
	require.Equal(t, http.StatusOK, w2.Code)
	require.Contains(t, w2.Body.String(), `"success":true`)
	require.True(t, model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled)

	// Exercise the live option path concurrently with the same read used on a rejection.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 10000; i++ {
			model_setting.ClaudeSignatureHealSettings()
		}
	}()
	for _, value := range []string{"false", "true"} {
		require.NoError(t, model.UpdateOption(key, value))
	}
	<-done
	require.NoError(t, db.First(&stored).Error)
	require.Equal(t, "true", stored.Value)
	_, enabled = model_setting.ClaudeSignatureHealSettings()
	require.True(t, enabled)
}
