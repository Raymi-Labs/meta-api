package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
)

type stubTurnstileOAuthProvider struct {
	name            string
	exchangeCalls   atomic.Int32
	fixedProviderID string
}

func (p *stubTurnstileOAuthProvider) GetName() string           { return p.name }
func (p *stubTurnstileOAuthProvider) IsEnabled() bool           { return true }
func (p *stubTurnstileOAuthProvider) GetProviderPrefix() string { return "stub_" }
func (p *stubTurnstileOAuthProvider) ExchangeToken(ctx context.Context, code string, c *gin.Context) (*oauth.OAuthToken, error) {
	p.exchangeCalls.Add(1)
	return &oauth.OAuthToken{AccessToken: "tok-" + code}, nil
}
func (p *stubTurnstileOAuthProvider) GetUserInfo(ctx context.Context, token *oauth.OAuthToken) (*oauth.OAuthUser, error) {
	id := p.fixedProviderID
	if id == "" {
		id = "stub-user-" + token.AccessToken
	}
	return &oauth.OAuthUser{
		ProviderUserID: id,
		Username:       id,
		DisplayName:    id,
		Email:          id + "@example.com",
	}, nil
}
func (p *stubTurnstileOAuthProvider) IsUserIDTaken(providerUserID string) bool {
	var count int64
	_ = model.DB.Unscoped().Model(&model.User{}).Where("github_id = ?", providerUserID).Count(&count).Error
	return count > 0
}
func (p *stubTurnstileOAuthProvider) FillUserByProviderID(user *model.User, providerUserID string) error {
	return model.DB.Where("github_id = ?", providerUserID).First(user).Error
}
func (p *stubTurnstileOAuthProvider) SetProviderUserID(user *model.User, providerUserID string) {
	user.GitHubId = providerUserID
}

func TestOAuthStateTurnstileSingleUseProofPreventsCookieReplay(t *testing.T) {
	setupRegisterRiskControllerTestDB(t)
	resetOAuthTurnstileStateMemoryForTest()
	t.Cleanup(resetOAuthTurnstileStateMemoryForTest)

	originRedis := common.RedisEnabled
	originRegister := common.RegisterEnabled
	originTurnstile := common.TurnstileCheckEnabled
	common.RedisEnabled = false
	common.RegisterEnabled = true
	common.OptionMapRWMutex.Lock()
	common.TurnstileCheckEnabled = true
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.RedisEnabled = originRedis
		common.RegisterEnabled = originRegister
		common.OptionMapRWMutex.Lock()
		common.TurnstileCheckEnabled = originTurnstile
		common.OptionMapRWMutex.Unlock()
	})

	providerName := "test_turnstile_replay_provider"
	provider := &stubTurnstileOAuthProvider{name: providerName}
	oauth.Register(providerName, provider)

	router := gin.New()
	router.Use(sessions.Sessions("session", cookie.NewStore([]byte("oauth-turnstile-replay-test-secret"))))
	router.GET("/api/oauth/state", func(c *gin.Context) {
		// Simulate Turnstile middleware success for anonymous request.
		c.Set(middleware.ContextKeyOAuthStateMode, middleware.OAuthStateModeAuth)
		c.Set(middleware.ContextKeyTurnstileVerified, true)
		c.Next()
	}, GenerateOAuthCode)
	router.GET("/api/oauth/:provider", HandleOAuth)

	// 1. Obtain a Turnstile-verified OAuth state and save the session cookie.
	stateRec := httptest.NewRecorder()
	stateReq := httptest.NewRequest(http.MethodGet, "/api/oauth/state", nil)
	router.ServeHTTP(stateRec, stateReq)
	require.Equal(t, http.StatusOK, stateRec.Code)

	var stateResp struct {
		Success bool   `json:"success"`
		Data    string `json:"data"`
	}
	require.NoError(t, common.Unmarshal(stateRec.Body.Bytes(), &stateResp))
	require.True(t, stateResp.Success)
	require.GreaterOrEqual(t, len(stateResp.Data), 20)
	cookies := stateRec.Result().Cookies()

	// 2. Fire 8 concurrent callback requests replaying the exact same cookie + state.
	const attempts = 8
	var wg sync.WaitGroup
	var succeeded atomic.Int32
	var rejected atomic.Int32

	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/api/oauth/"+providerName+"?code=c"+string(rune('a'+idx))+"&state="+stateResp.Data, nil)
			req.RemoteAddr = "198.51.100.77:12345"
			for _, ck := range cookies {
				req.AddCookie(ck)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			var body struct {
				Success bool   `json:"success"`
				Message string `json:"message"`
			}
			if err := common.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Errorf("decode callback: %v", err)
				return
			}
			if body.Success {
				succeeded.Add(1)
			} else if body.Message == "Turnstile 校验失败，请刷新重试！" {
				rejected.Add(1)
			}
		}(i)
	}
	wg.Wait()

	require.Equal(t, int32(1), succeeded.Load(), "exactly one callback may consume the single-use Turnstile proof")
	require.Equal(t, int32(attempts-1), rejected.Load(), "all replayed callbacks must be rejected")
	require.Equal(t, int32(1), provider.exchangeCalls.Load(), "replayed callbacks must fail before exchanging upstream token")
}

func TestOAuthBindStateCannotBeUsedForAnonymousCallback(t *testing.T) {
	require.NoError(t, i18n.Init())
	setupRegisterRiskControllerTestDB(t)
	resetOAuthTurnstileStateMemoryForTest()
	t.Cleanup(resetOAuthTurnstileStateMemoryForTest)

	originTurnstile := common.TurnstileCheckEnabled
	common.OptionMapRWMutex.Lock()
	common.TurnstileCheckEnabled = true
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.TurnstileCheckEnabled = originTurnstile
		common.OptionMapRWMutex.Unlock()
	})

	providerName := "test_turnstile_bind_isolation"
	provider := &stubTurnstileOAuthProvider{name: providerName}
	oauth.Register(providerName, provider)

	router := gin.New()
	router.Use(sessions.Sessions("session", cookie.NewStore([]byte("oauth-bind-isolation-secret"))))
	router.POST("/seed-bind-state", func(c *gin.Context) {
		s := sessions.Default(c)
		// Simulate a forged/leftover bind-mode state with no username in session.
		s.Set("oauth_state", "bind-only-state")
		s.Set("oauth_state_mode", middleware.OAuthStateModeBind)
		s.Set("oauth_state_bind_user_id", 7)
		require.NoError(t, s.Save())
		c.Status(http.StatusOK)
	})
	router.GET("/api/oauth/:provider", HandleOAuth)

	seedRec := httptest.NewRecorder()
	router.ServeHTTP(seedRec, httptest.NewRequest(http.MethodPost, "/seed-bind-state", nil))

	req := httptest.NewRequest(http.MethodGet, "/api/oauth/"+providerName+"?code=abc&state=bind-only-state", nil)
	for _, ck := range seedRec.Result().Cookies() {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Equal(t, int32(0), provider.exchangeCalls.Load())
}

func TestOAuthRegisterRiskBlocksNewUsersButAllowsExistingUsers(t *testing.T) {
	setupRegisterRiskControllerTestDB(t)

	originRegister := common.RegisterEnabled
	common.RegisterEnabled = true
	t.Cleanup(func() { common.RegisterEnabled = originRegister })

	createRegisterRiskUsers(t,
		model.User{Username: "oauth-risk-1", Email: "a@example.com", AffCode: "or1", RegisterIP: "198.51.100.55", GitHubId: "existing-gh-id"},
		model.User{Username: "oauth-risk-2", Email: "b@example.com", AffCode: "or2", RegisterIP: "198.51.100.55"},
	)

	provider := &stubTurnstileOAuthProvider{name: "github"}

	// New OAuth user from same IP is blocked by register risk.
	ctxNew := newRegisterRiskTestContext(t, "198.51.100.55", "Mozilla/5.0")
	user, err := findOrCreateOAuthUser(ctxNew, provider, &oauth.OAuthUser{
		ProviderUserID: "brand-new-gh-id",
		Username:       "newcomer",
		Email:          "newcomer@example.com",
	}, nil)
	require.Nil(t, user)
	require.ErrorIs(t, err, errRegisterRiskBlocked)

	// Existing OAuth user logging in from the exact same IP still succeeds.
	ctxExisting := newRegisterRiskTestContext(t, "198.51.100.55", "Mozilla/5.0")
	existingUser, err := findOrCreateOAuthUser(ctxExisting, provider, &oauth.OAuthUser{
		ProviderUserID: "existing-gh-id",
		Username:       "oauth-risk-1",
		Email:          "a@example.com",
	}, nil)
	require.NoError(t, err)
	require.NotNil(t, existingUser)
	require.Equal(t, "oauth-risk-1", existingUser.Username)
}

func TestWeChatAuthEnforcesRegisterRiskForNewUsersOnly(t *testing.T) {
	setupRegisterRiskControllerTestDB(t)

	originEnabled := common.WeChatAuthEnabled
	originAddr := common.WeChatServerAddress
	originToken := common.WeChatServerToken
	originRegister := common.RegisterEnabled
	common.WeChatAuthEnabled = true
	common.WeChatServerToken = "wc-token"
	common.RegisterEnabled = true
	t.Cleanup(func() {
		common.WeChatAuthEnabled = originEnabled
		common.WeChatServerAddress = originAddr
		common.WeChatServerToken = originToken
		common.RegisterEnabled = originRegister
	})

	wcServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := r.URL.Query().Get("code")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":"wx-` + code + `"}`))
	}))
	defer wcServer.Close()
	common.WeChatServerAddress = wcServer.URL

	createRegisterRiskUsers(t,
		model.User{Username: "wx-existing", Email: "wx1@example.com", AffCode: "wx1", RegisterIP: "198.51.100.90", WeChatId: "wx-old"},
		model.User{Username: "wx-second", Email: "wx2@example.com", AffCode: "wx2", RegisterIP: "198.51.100.90"},
	)

	router := gin.New()
	router.Use(sessions.Sessions("session", cookie.NewStore([]byte("wechat-risk-secret"))))
	router.GET("/api/oauth/wechat", WeChatAuth)

	// New WeChat registration from the saturated IP is blocked.
	reqNew := httptest.NewRequest(http.MethodGet, "/api/oauth/wechat?code=new", nil)
	reqNew.RemoteAddr = "198.51.100.90:54321"
	recNew := httptest.NewRecorder()
	router.ServeHTTP(recNew, reqNew)
	require.JSONEq(t, `{"success":false,"message":"注册环境异常，请稍后再试或联系管理员"}`, recNew.Body.String())

	// Existing WeChat user logging in from the same IP is allowed.
	reqOld := httptest.NewRequest(http.MethodGet, "/api/oauth/wechat?code=old", nil)
	reqOld.RemoteAddr = "198.51.100.90:54321"
	recOld := httptest.NewRecorder()
	router.ServeHTTP(recOld, reqOld)
	var oldResp struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(recOld.Body.Bytes(), &oldResp))
	require.True(t, oldResp.Success)
}

func resetOAuthTurnstileStateMemoryForTest() {
	oauthTurnstileStateMu.Lock()
	oauthTurnstileStateMemory = make(map[string]time.Time)
	oauthTurnstileStateMu.Unlock()
}

func TestOAuthStateTurnstileRedisConsumptionAndExpiry(t *testing.T) {
	server := miniredis.RunT(t)
	enabled, rdb := common.RedisEnabled, common.RDB
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	common.RedisEnabled, common.RDB = true, client
	t.Cleanup(func() {
		common.RedisEnabled, common.RDB = enabled, rdb
		client.Close()
		resetOAuthTurnstileStateMemoryForTest()
	})
	ctx := context.Background()
	state := issueOAuthState(ctx, true)
	require.Equal(t, oauthTurnstileStateTTL, server.TTL(oauthTurnstileStateRedisPrefix+state))
	require.True(t, consumeOAuthTurnstileState(ctx, state))
	require.False(t, consumeOAuthTurnstileState(ctx, state))
	require.False(t, consumeOAuthTurnstileState(ctx, issueOAuthState(ctx, false)))
	state = issueOAuthState(ctx, true)
	server.FastForward(oauthTurnstileStateTTL)
	require.False(t, consumeOAuthTurnstileState(ctx, state))

	server.SetError("ERR unavailable")
	state = issueOAuthState(ctx, true)
	server.SetError("")
	require.True(t, consumeOAuthTurnstileState(ctx, state))
	require.False(t, consumeOAuthTurnstileState(ctx, state))
}

func TestOAuthStateTurnstileRejectsLoginStateAfterSessionChange(t *testing.T) {
	require.NoError(t, i18n.Init())
	provider := &stubTurnstileOAuthProvider{name: "test_turnstile_session_change"}
	oauth.Register(provider.name, provider)
	router := gin.New()
	router.Use(sessions.Sessions("session", cookie.NewStore([]byte("oauth-switch-session-test-secret"))))
	router.GET("/seed", func(c *gin.Context) {
		s := sessions.Default(c)
		s.Set("id", 7)
		s.Set("username", "alice")
		s.Set("status", common.UserStatusEnabled)
		s.Set("oauth_state", "test-state")
		s.Set("oauth_state_mode", c.Query("mode"))
		if c.Query("mode") == middleware.OAuthStateModeBind {
			s.Set("oauth_state_bind_user_id", 8)
		}
		require.NoError(t, s.Save())
		c.Status(http.StatusOK)
	})
	router.GET("/api/oauth/:provider", HandleOAuth)
	for _, mode := range []string{middleware.OAuthStateModeAuth, middleware.OAuthStateModeBind} {
		seed := httptest.NewRecorder()
		router.ServeHTTP(seed, httptest.NewRequest(http.MethodGet, "/seed?mode="+mode, nil))
		req := httptest.NewRequest(http.MethodGet, "/api/oauth/"+provider.name+"?state=test-state", nil)
		for _, cookie := range seed.Result().Cookies() {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code)
	}
	require.Zero(t, provider.exchangeCalls.Load())
}
