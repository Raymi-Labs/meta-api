package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestIsClaudeMessagesRequest(t *testing.T) {
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"/v1/messages", true},
		{"/v1/messages/count_tokens", true},
		{"/v1/messages/batches", true},
		{"/v1/messages_export", false},
		{"/v1/chat/completions", false},
		{"/v1/responses", false},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, tc.path, nil)
		require.Equal(t, tc.want, IsClaudeMessagesRequest(c), tc.path)
	}
	require.False(t, IsClaudeMessagesRequest(nil))
}

func TestClaudeMessagesMiddlewareErrorEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("abortWithOpenAiMessage_maps_all_statuses_on_claude_and_keeps_openai", func(t *testing.T) {
		cases := []struct {
			status         int
			code           types.ErrorCode
			wantType       string
			wantOpenAIType string
		}{
			{http.StatusBadRequest, types.ErrorCodeInvalidRequest, "invalid_request_error", "new_api_error"},
			{http.StatusUnauthorized, "", "authentication_error", "new_api_error"},
			{http.StatusForbidden, types.ErrorCodeAccessDenied, "permission_error", "new_api_error"},
			{http.StatusNotFound, types.ErrorCodeModelNotFound, "not_found_error", "new_api_error"},
			{http.StatusTooManyRequests, types.ErrorCode("rate_limited"), "rate_limit_error", "new_api_error"},
			{http.StatusInternalServerError, types.ErrorCodeQueryDataError, "api_error", "new_api_error"},
			{http.StatusServiceUnavailable, types.ErrorCodeNoAvailableChannel, "api_error", "server_error"},
		}
		for _, tc := range cases {
			for _, path := range []string{"/v1/messages", "/v1/messages/count_tokens", "/v1/chat/completions"} {
				r := gin.New()
				r.POST(path, func(c *gin.Context) {
					c.Set(common.RequestIdKey, "req-123")
					abortWithOpenAiMessage(c, tc.status, "gateway rejected", tc.code)
				})
				w := httptest.NewRecorder()
				r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
				require.Equal(t, tc.status, w.Code)
				body := w.Body.String()
				if strings.HasPrefix(path, "/v1/messages") {
					require.Equal(t, "error", gjson.Get(body, "type").Str, path)
					require.Equal(t, tc.wantType, gjson.Get(body, "error.type").Str, path)
					require.Contains(t, gjson.Get(body, "error.message").Str, "req-123", path)
					require.False(t, gjson.Get(body, "error.code").Exists(), path)
				} else {
					require.False(t, gjson.Get(body, "type").Exists(), path)
					require.Equal(t, tc.wantOpenAIType, gjson.Get(body, "error.type").Str, path)
				}
			}
		}
	})

	t.Run("abortWithRequestBodyTooLarge_uses_request_too_large_on_claude", func(t *testing.T) {
		for _, path := range []string{"/v1/messages", "/v1/chat/completions"} {
			r := gin.New()
			r.POST(path, func(c *gin.Context) {
				c.Set(common.RequestIdKey, "req-413")
				abortWithRequestBodyTooLarge(c)
			})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
			require.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
			body := w.Body.String()
			if path == "/v1/messages" {
				require.Equal(t, "error", gjson.Get(body, "type").Str)
				require.Equal(t, "request_too_large", gjson.Get(body, "error.type").Str)
				require.Contains(t, gjson.Get(body, "error.message").Str, "req-413")
			} else {
				require.Equal(t, "invalid_request_error", gjson.Get(body, "error.type").Str)
				require.Equal(t, "request_body_too_large", gjson.Get(body, "error.code").Str)
			}
		}
	})

	t.Run("abortWithRateLimit_uses_rate_limit_error_on_claude", func(t *testing.T) {
		for _, path := range []string{"/v1/messages", "/v1/chat/completions"} {
			r := gin.New()
			r.POST(path, func(c *gin.Context) {
				abortWithRateLimit(c, 10, 60, "GA")
			})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
			require.Equal(t, http.StatusTooManyRequests, w.Code)
			require.Equal(t, "60", w.Header().Get("Retry-After"))
			body := w.Body.String()
			if path == "/v1/messages" {
				require.Equal(t, "error", gjson.Get(body, "type").Str)
				require.Equal(t, "rate_limit_error", gjson.Get(body, "error.type").Str)
				require.NotEmpty(t, gjson.Get(body, "error.message").Str)
			} else {
				require.Equal(t, "rate_limited", gjson.Get(body, "error.code").Str)
			}
		}
	})

	t.Run("decompress_invalid_gzip_returns_anthropic_400_on_claude", func(t *testing.T) {
		r := gin.New()
		r.Use(DecompressRequestMiddleware())
		r.POST("/v1/messages", func(c *gin.Context) {
			c.Status(http.StatusOK)
		})
		req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader("not-gzip"))
		req.Header.Set("Content-Encoding", "gzip")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Equal(t, "error", gjson.Get(w.Body.String(), "type").Str)
		require.Equal(t, "invalid_request_error", gjson.Get(w.Body.String(), "error.type").Str)
	})

	t.Run("system_performance_check_returns_anthropic_envelope_on_claude", func(t *testing.T) {
		oldCheck := checkSystemPerformanceFunc
		checkSystemPerformanceFunc = func() *types.NewAPIError {
			return types.NewErrorWithStatusCode(errors.New("system overloaded"), types.ErrorCode("cpu_overloaded"), http.StatusServiceUnavailable)
		}
		t.Cleanup(func() { checkSystemPerformanceFunc = oldCheck })
		for _, path := range []string{"/v1/messages", "/v1/chat/completions"} {
			r := gin.New()
			r.Use(SystemPerformanceCheck())
			r.POST(path, func(c *gin.Context) { c.Status(http.StatusOK) })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
			require.Equal(t, http.StatusServiceUnavailable, w.Code)
			body := w.Body.String()
			if path == "/v1/messages" {
				require.Equal(t, "error", gjson.Get(body, "type").Str)
				require.Equal(t, "api_error", gjson.Get(body, "error.type").Str)
				require.Contains(t, gjson.Get(body, "error.message").Str, "system overloaded")
			} else {
				require.False(t, gjson.Get(body, "type").Exists())
				require.Equal(t, "new_api_error", gjson.Get(body, "error.type").Str)
			}
		}
	})

	t.Run("relay_panic_recover_uses_anthropic_envelope_on_claude", func(t *testing.T) {
		for _, path := range []string{"/v1/messages", "/v1/chat/completions"} {
			r := gin.New()
			r.Use(RelayPanicRecover())
			r.POST(path, func(c *gin.Context) { panic("boom") })
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
			require.Equal(t, http.StatusInternalServerError, w.Code)
			body := w.Body.String()
			if path == "/v1/messages" {
				require.Equal(t, "error", gjson.Get(body, "type").Str)
				require.Equal(t, "api_error", gjson.Get(body, "error.type").Str)
			} else {
				require.Equal(t, "new_api_panic", gjson.Get(body, "error.type").Str)
			}
		}
	})
}

func TestClaudePanicDoesNotExposeDetailsOrCorruptStream(t *testing.T) {
	for _, recoverer := range []gin.HandlerFunc{PanicRecover(), RelayPanicRecover(), RequestFailureLog()} {
		for _, stream := range []bool{false, true} {
			r := gin.New()
			r.Use(recoverer, RouteTag("relay"))
			r.POST("/v1/messages", func(c *gin.Context) {
				if stream {
					c.Header("Content-Type", "text/event-stream")
					c.String(http.StatusOK, "event: ping\ndata: {}\n\n")
				}
				panic("private request data")
			})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/messages", nil))
			body := w.Body.String()
			require.NotContains(t, body, "private request data")
			if stream {
				require.Equal(t, http.StatusOK, w.Code)
				require.Equal(t, 1, strings.Count(body, "event: error"))
				_, body, _ = strings.Cut(body, "event: error\ndata: ")
			} else {
				require.Equal(t, http.StatusInternalServerError, w.Code)
			}
			require.True(t, gjson.Valid(body))
			require.Equal(t, "error", gjson.Get(body, "type").Str)
			require.Equal(t, "api_error", gjson.Get(body, "error.type").Str)
		}
	}
}

func TestClaudeInternalFailureOnlyKeepsDetailInLogs(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	c.Set(common.RequestIdKey, "req-local")
	abortWithOpenAiMessage(c, http.StatusInternalServerError, "private database detail")
	require.NotContains(t, w.Body.String(), "private database detail")
	require.Contains(t, w.Body.String(), "req-local")
	require.Equal(t, "api_error", gjson.Get(w.Body.String(), "error.type").Str)
	require.Equal(t, "private database detail", c.MustGet("final_request_failure").(*types.NewAPIError).Error())
}
