package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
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
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	oldDB := model.DB
	oldVal := model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled
	model.DB = db
	t.Cleanup(func() {
		model.DB = oldDB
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

	// Toggle back on via string "true".
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodPut, "/api/option/", strings.NewReader(`{"key":"claude.thinking_signature_heal_enabled","value":"true"}`))
	UpdateOption(c2)
	require.Equal(t, http.StatusOK, w2.Code)
	require.Contains(t, w2.Body.String(), `"success":true`)
	require.True(t, model_setting.GetClaudeSettings().ThinkingSignatureHealEnabled)
}
