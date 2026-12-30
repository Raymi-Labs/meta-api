package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupTurnstileOptionTestDB(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Option{}))

	originDB := model.DB
	originOptionMap := common.OptionMap
	common.OptionMapRWMutex.Lock()
	originEnabled := common.TurnstileCheckEnabled
	originSiteKey := common.TurnstileSiteKey
	originSecretKey := common.TurnstileSecretKey
	model.DB = db
	common.OptionMap = map[string]string{
		"TurnstileCheckEnabled": "false",
		"TurnstileSiteKey":      "",
		"TurnstileSecretKey":    "",
	}
	common.TurnstileCheckEnabled = false
	common.TurnstileSiteKey = ""
	common.TurnstileSecretKey = ""
	common.OptionMapRWMutex.Unlock()

	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		model.DB = originDB
		common.OptionMap = originOptionMap
		common.TurnstileCheckEnabled = originEnabled
		common.TurnstileSiteKey = originSiteKey
		common.TurnstileSecretKey = originSecretKey
		common.OptionMapRWMutex.Unlock()
	})
}

func putOptionRequest(t *testing.T, router *gin.Engine, key string, value any) (int, map[string]any) {
	t.Helper()
	payload, err := common.Marshal(map[string]any{"key": key, "value": value})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, "/api/option/", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var body map[string]any
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &body))
	return rec.Code, body
}

func TestTurnstileOptionValidationAndVisibility(t *testing.T) {
	setupTurnstileOptionTestDB(t)

	router := gin.New()
	router.GET("/api/option/", GetOptions)
	router.PUT("/api/option/", UpdateOption)

	// 1. Enabling with neither key fails.
	_, resp := putOptionRequest(t, router, "TurnstileCheckEnabled", "true")
	require.Equal(t, false, resp["success"])

	// 2. Saving Site Key with surrounding whitespace trims it, but enabling still fails without Secret Key.
	_, resp = putOptionRequest(t, router, "TurnstileSiteKey", "  0x4AAAA-site-key  ")
	require.Equal(t, true, resp["success"])
	require.Equal(t, "0x4AAAA-site-key", common.TurnstileSiteKey)

	_, resp = putOptionRequest(t, router, "TurnstileCheckEnabled", "true")
	require.Equal(t, false, resp["success"])

	// 3. Saving Secret Key trims it; now enabling succeeds.
	_, resp = putOptionRequest(t, router, "TurnstileSecretKey", "  0x4AAAA-secret-key \n")
	require.Equal(t, true, resp["success"])
	require.Equal(t, "0x4AAAA-secret-key", common.TurnstileSecretKey)

	_, resp = putOptionRequest(t, router, "TurnstileCheckEnabled", "true")
	require.Equal(t, true, resp["success"])
	require.True(t, common.TurnstileCheckEnabled)

	// 4. Clearing Site Key or Secret Key while enabled is rejected.
	_, resp = putOptionRequest(t, router, "TurnstileSiteKey", "   ")
	require.Equal(t, false, resp["success"])
	_, resp = putOptionRequest(t, router, "TurnstileSecretKey", "")
	require.Equal(t, false, resp["success"])

	// 5. GetOptions exposes public TurnstileSiteKey while keeping TurnstileSecretKey hidden.
	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/option/", nil))
	require.Equal(t, http.StatusOK, getRec.Code)

	var getResp struct {
		Success bool `json:"success"`
		Data    []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(getRec.Body.Bytes(), &getResp))
	require.True(t, getResp.Success)

	foundSiteKey := ""
	foundSecretKey := false
	for _, item := range getResp.Data {
		if item.Key == "TurnstileSiteKey" {
			foundSiteKey = item.Value
		}
		if item.Key == "TurnstileSecretKey" {
			foundSecretKey = true
		}
	}
	require.Equal(t, "0x4AAAA-site-key", foundSiteKey)
	require.False(t, foundSecretKey)
}
