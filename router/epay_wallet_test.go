package router

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestEpayWalletRequiresVerifiedRoot(t *testing.T) {
	t.Setenv("EPAY_WALLET_BRIDGE_FILE", "")
	global, critical := common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable
	common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = false, false
	defer func() { common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = global, critical }()
	engine := gin.New()
	engine.Use(sessions.Sessions("test", cookie.NewStore([]byte("test-local-only"))))
	role, verified := 0, false
	engine.Use(func(c *gin.Context) {
		if role != 0 {
			session := sessions.Default(c)
			session.Set("username", "fixture")
			session.Set("id", 7)
			session.Set("role", role)
			session.Set("status", common.UserStatusEnabled)
			if verified {
				session.Set("secure_verified_at", time.Now().Unix())
			}
		}
		c.Next()
	})
	SetApiRouter(engine)
	req := func(method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/option/epay-wallet", strings.NewReader(body))
		r.Header.Set("New-Api-User", "7")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	for _, role = range []int{0, common.RoleCommonUser, common.RoleAdminUser} {
		for _, method := range []string{"GET", "POST"} {
			require.Contains(t, req(method, "").Body.String(), `"success":false`)
		}
	}
	role = common.RoleRootUser
	w := req("GET", "")
	require.Contains(t, w.Body.String(), `"configured":false`)
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	require.Contains(t, req("POST", "{}").Body.String(), "VERIFICATION_REQUIRED")
	verified = true
	for _, body := range []string{`{"action":"test","pid":"other"}`, `{"action":"activate","actor":8}`, `{"action":"saveToken"}`, `{"action":"test"} {}`} {
		require.Contains(t, req("POST", body).Body.String(), "无效的钱包操作")
	}
	require.Contains(t, req("POST", `{"action":"test"}`).Body.String(), "钱包管理暂不可用")
}

func TestWalletRBACRevocation(t *testing.T) {
	t.Setenv("EPAY_WALLET_BRIDGE_FILE", "")
	h := setupAdminRBACTest(t)
	root := h.createUser("walletroot", common.RoleRootUser)
	staff := h.createUser("walletstaff", common.RoleAdminUser)
	require.NoError(t, model.MigrateAdminRBAC(h.db))
	const path = "/api/option/epay-wallet"
	require.True(t, h.call(root.Id, common.RoleRootUser, "GET", path, nil).Success)
	require.False(t, h.call(staff.Id, common.RoleAdminUser, "GET", path, nil).Success)
	// A stale root claim alone must not win over a live demotion.
	require.False(t, h.call(staff.Id, common.RoleRootUser, "GET", path, nil).Success)
}
