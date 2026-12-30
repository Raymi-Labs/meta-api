package middleware

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func setupTurnstileTestConfig(t *testing.T, enabled bool, secret string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	common.OptionMapRWMutex.Lock()
	originEnabled := common.TurnstileCheckEnabled
	originSecret := common.TurnstileSecretKey
	common.TurnstileCheckEnabled = enabled
	common.TurnstileSecretKey = secret
	common.OptionMapRWMutex.Unlock()

	originURL := turnstileVerifyURL
	originClient := turnstileHTTPClient

	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.TurnstileCheckEnabled = originEnabled
		common.TurnstileSecretKey = originSecret
		common.OptionMapRWMutex.Unlock()
		turnstileVerifyURL = originURL
		turnstileHTTPClient = originClient
	})
}

func TestRegisterTurnstileCheckRequiresTokenWithEmailVerification(t *testing.T) {
	setupTurnstileTestConfig(t, true, "test-secret")
	originEmailVerificationEnabled := common.EmailVerificationEnabled
	common.EmailVerificationEnabled = true
	t.Cleanup(func() {
		common.EmailVerificationEnabled = originEmailVerificationEnabled
	})

	router := gin.New()
	router.POST("/register", RegisterTurnstileCheck(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true})
	})

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/register", nil)
	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"success":false,"message":"Turnstile token 为空"}`, recorder.Body.String())
}

func TestRegisterTurnstileCheckRequiresTokenWithoutEmailVerification(t *testing.T) {
	setupTurnstileTestConfig(t, true, "test-secret")
	originEmailVerificationEnabled := common.EmailVerificationEnabled
	common.EmailVerificationEnabled = false
	t.Cleanup(func() {
		common.EmailVerificationEnabled = originEmailVerificationEnabled
	})

	router := gin.New()
	router.POST("/register", RegisterTurnstileCheck(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"success": true})
	})

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/register", nil)
	router.ServeHTTP(recorder, req)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"success":false,"message":"Turnstile token 为空"}`, recorder.Body.String())
}

func TestTurnstileCheckFailsClosedWhenSecretMissing(t *testing.T) {
	setupTurnstileTestConfig(t, true, "   ")

	called := false
	router := gin.New()
	router.GET("/verification", TurnstileCheck(), func(c *gin.Context) {
		called = true
		c.JSON(http.StatusOK, gin.H{"success": true})
	})

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/verification?turnstile=some-token", nil)
	router.ServeHTTP(recorder, req)

	require.False(t, called)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"success":false,"message":"Turnstile 配置不完整，请联系管理员"}`, recorder.Body.String())
}

func TestTurnstileCheckVerifiesSuccessfullyAndMarksContext(t *testing.T) {
	setupTurnstileTestConfig(t, true, "secret-123")

	var gotSecret, gotResponse, gotRemoteIP string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.NoError(t, r.ParseForm())
		gotSecret = r.FormValue("secret")
		gotResponse = r.FormValue("response")
		gotRemoteIP = r.FormValue("remoteip")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"hostname":"meta-api.com"}`))
	}))
	defer ts.Close()
	turnstileVerifyURL = ts.URL

	verified := false
	router := gin.New()
	router.GET("/verification", TurnstileCheck(), func(c *gin.Context) {
		verified = c.GetBool(ContextKeyTurnstileVerified)
		c.JSON(http.StatusOK, gin.H{"success": true})
	})

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/verification?turnstile=valid-token", nil)
	req.RemoteAddr = "198.51.100.42:54321"
	router.ServeHTTP(recorder, req)

	require.True(t, verified)
	require.Equal(t, "secret-123", gotSecret)
	require.Equal(t, "valid-token", gotResponse)
	require.Equal(t, "198.51.100.42", gotRemoteIP)
	require.JSONEq(t, `{"success":true}`, recorder.Body.String())
}

func TestTurnstileCheckRejectsFailedSiteverify(t *testing.T) {
	setupTurnstileTestConfig(t, true, "secret-123")

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"],"hostname":"meta-api.com"}`))
	}))
	defer ts.Close()
	turnstileVerifyURL = ts.URL

	called := false
	router := gin.New()
	router.GET("/verification", TurnstileCheck(), func(c *gin.Context) {
		called = true
		c.JSON(http.StatusOK, gin.H{"success": true})
	})

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/verification?turnstile=bad-token", nil)
	router.ServeHTTP(recorder, req)

	require.False(t, called)
	require.JSONEq(t, `{"success":false,"message":"Turnstile 校验失败，请刷新重试！"}`, recorder.Body.String())
}

func TestTurnstileCheckHandlesUpstreamStatusAndTimeoutWithoutLeakingErrors(t *testing.T) {
	t.Run("non-200 status", func(t *testing.T) {
		setupTurnstileTestConfig(t, true, "secret-123")
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("internal upstream gateway detail"))
		}))
		defer ts.Close()
		turnstileVerifyURL = ts.URL

		router := gin.New()
		router.GET("/verification", TurnstileCheck(), func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"success": true})
		})

		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/verification?turnstile=tok", nil))
		require.JSONEq(t, `{"success":false,"message":"Turnstile 校验服务暂时不可用，请稍后重试！"}`, recorder.Body.String())
	})

	t.Run("timeout", func(t *testing.T) {
		setupTurnstileTestConfig(t, true, "secret-123")
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(120 * time.Millisecond)
			_, _ = w.Write([]byte(`{"success":true}`))
		}))
		defer ts.Close()
		turnstileVerifyURL = ts.URL
		turnstileHTTPClient = &http.Client{Timeout: 20 * time.Millisecond}

		router := gin.New()
		router.GET("/verification", TurnstileCheck(), func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"success": true})
		})

		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/verification?turnstile=tok", nil))
		require.JSONEq(t, `{"success":false,"message":"Turnstile 校验服务暂时不可用，请稍后重试！"}`, recorder.Body.String())
	})
}

func TestOAuthStateTurnstileCheckAnonymousVsAuthenticatedBind(t *testing.T) {
	setupTurnstileTestConfig(t, true, "secret-123")

	var verifyCalls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer ts.Close()
	turnstileVerifyURL = ts.URL

	router := gin.New()
	router.Use(sessions.Sessions("session", cookie.NewStore([]byte("test-oauth-state-secret-123456"))))
	router.POST("/test-session", func(c *gin.Context) {
		s := sessions.Default(c)
		switch c.Query("kind") {
		case "active":
			s.Set("id", 42)
			s.Set("username", "alice")
			s.Set("status", common.UserStatusEnabled)
		case "disabled":
			s.Set("id", 42)
			s.Set("username", "alice")
			s.Set("status", common.UserStatusDisabled)
		case "appeal":
			s.Set("appeal_user_id", 42)
		}
		require.NoError(t, s.Save())
		c.Status(http.StatusOK)
	})
	router.GET("/oauth/state", OAuthStateTurnstileCheck(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"success":  true,
			"mode":     c.GetString(ContextKeyOAuthStateMode),
			"bind_uid": c.GetInt(ContextKeyOAuthStateBindUserID),
			"verified": c.GetBool(ContextKeyTurnstileVerified),
		})
	})

	// 1. Anonymous without token -> blocked
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/oauth/state", nil))
	require.JSONEq(t, `{"success":false,"message":"Turnstile token 为空"}`, rec.Body.String())

	// 2. Anonymous with valid token -> verified auth mode
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/oauth/state?turnstile=ok", nil))
	require.JSONEq(t, `{"success":true,"mode":"auth","bind_uid":0,"verified":true}`, rec.Body.String())
	require.Equal(t, int32(1), verifyCalls.Load())

	// 3. Active logged-in user -> bind mode without calling Cloudflare
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, httptest.NewRequest(http.MethodPost, "/test-session?kind=active", nil))
	activeCookies := loginRec.Result().Cookies()

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/oauth/state", nil)
	for _, ck := range activeCookies {
		req.AddCookie(ck)
	}
	router.ServeHTTP(rec, req)
	require.JSONEq(t, `{"success":true,"mode":"bind","bind_uid":42,"verified":false}`, rec.Body.String())
	require.Equal(t, int32(1), verifyCalls.Load())

	// 4. Disabled user or appeal session -> still treated as non-active and requires Turnstile
	for _, kind := range []string{"disabled", "appeal"} {
		sessRec := httptest.NewRecorder()
		router.ServeHTTP(sessRec, httptest.NewRequest(http.MethodPost, "/test-session?kind="+kind, nil))
		req := httptest.NewRequest(http.MethodGet, "/oauth/state", nil)
		for _, ck := range sessRec.Result().Cookies() {
			req.AddCookie(ck)
		}
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.JSONEq(t, `{"success":false,"message":"Turnstile token 为空"}`, rec.Body.String(), "kind=%s", kind)
	}
}
