package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestTurnstileRouteCoverageAndPasswordLoginExemption(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())

	originRedis := common.RedisEnabled
	originPasswordLogin := common.PasswordLoginEnabled
	common.RedisEnabled = false
	common.PasswordLoginEnabled = false
	common.OptionMapRWMutex.Lock()
	originEnabled := common.TurnstileCheckEnabled
	originSecret := common.TurnstileSecretKey
	common.TurnstileCheckEnabled = true
	common.TurnstileSecretKey = "route-test-secret"
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.RedisEnabled = originRedis
		common.PasswordLoginEnabled = originPasswordLogin
		common.OptionMapRWMutex.Lock()
		common.TurnstileCheckEnabled = originEnabled
		common.TurnstileSecretKey = originSecret
		common.OptionMapRWMutex.Unlock()
	})

	engine := gin.New()
	engine.Use(sessions.Sessions("session", cookie.NewStore([]byte("router-turnstile-test-secret"))))
	SetApiRouter(engine)

	protectedRoutes := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"email verification", http.MethodGet, "/api/verification?email=test@example.com", ""},
		{"password reset", http.MethodGet, "/api/reset_password?email=test@example.com", ""},
		{"anonymous oauth state", http.MethodGet, "/api/oauth/state", ""},
		{"wechat auth", http.MethodGet, "/api/oauth/wechat?code=123456", ""},
		{"password register", http.MethodPost, "/api/user/register", `{"username":"u","password":"password123"}`},
	}

	for _, tc := range protectedRoutes {
		t.Run("protected "+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			req.RemoteAddr = "198.51.100.11:12345"
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)

			require.Equal(t, http.StatusOK, rec.Code)
			require.JSONEq(t, `{"success":false,"message":"Turnstile token 为空"}`, rec.Body.String())
		})
	}

	t.Run("password login is exempt from Turnstile", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/user/login", strings.NewReader(`{"username":"u","password":"password123"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.12:12345"
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.NotContains(t, rec.Body.String(), "Turnstile")
	})
}
