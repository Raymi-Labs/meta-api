package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestUpstreamAccountSettingsRoutesRequireAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldLimit := common.GlobalApiRateLimitEnable
	common.GlobalApiRateLimitEnable = false
	t.Cleanup(func() { common.GlobalApiRateLimitEnable = oldLimit })

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	oldDB, oldLogDB := model.DB, model.LOG_DB
	model.DB, model.LOG_DB = db, db
	common.OptionMapRWMutex.Lock()
	oldOptionMap := common.OptionMap
	common.OptionMap = make(map[string]string)
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.OptionMapRWMutex.Lock()
		common.OptionMap = oldOptionMap
		common.OptionMapRWMutex.Unlock()
	})
	if err := db.AutoMigrate(&model.Option{}); err != nil {
		t.Fatalf("migrate options: %v", err)
	}

	role := common.RoleCommonUser
	r := gin.New()
	r.Use(sessions.Sessions("upstream-settings", cookie.NewStore([]byte("upstream-settings-test-key"))))
	r.Use(func(c *gin.Context) {
		if c.GetHeader("X-Test-Login") == "true" {
			s := sessions.Default(c)
			s.Set("username", "settings-user")
			s.Set("role", role)
			s.Set("id", 1)
			s.Set("status", common.UserStatusEnabled)
		}
		c.Next()
	})
	SetApiRouter(r)
	request := func(method, body string, loggedIn bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/upstream_accounts/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("New-Api-User", "1")
		if loggedIn {
			req.Header.Set("X-Test-Login", "true")
		}
		response := httptest.NewRecorder()
		r.ServeHTTP(response, req)
		return response
	}

	for _, methodAndBody := range []struct{ method, body string }{
		{http.MethodGet, ""},
		{http.MethodPut, `{"default_balance_alert_threshold_usd":12}`},
	} {
		for _, loggedIn := range []bool{false, true} {
			response := request(methodAndBody.method, methodAndBody.body, loggedIn)
			var result struct {
				Success bool `json:"success"`
			}
			if err := common.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatalf("decode unauthorized response: %v", err)
			}
			if result.Success {
				t.Fatalf("non-admin access succeeded: method=%s loggedIn=%t response=%s", methodAndBody.method, loggedIn, response.Body.String())
			}
		}
	}

	role = common.RoleAdminUser
	response := request(http.MethodGet, "", true)
	if !strings.Contains(response.Body.String(), `"success":true`) || !strings.Contains(response.Body.String(), `"default_balance_alert_threshold_usd":50`) {
		t.Fatalf("admin GET failed: %s", response.Body.String())
	}
	response = request(http.MethodPut, `{"default_balance_alert_threshold_usd":12.5}`, true)
	if !strings.Contains(response.Body.String(), `"success":true`) || !strings.Contains(response.Body.String(), `"default_balance_alert_threshold_usd":12.5`) {
		t.Fatalf("admin PUT failed: %s", response.Body.String())
	}
}
