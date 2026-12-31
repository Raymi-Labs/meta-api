package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRelayResponseHeaderBoundary(t *testing.T) {
	for _, hide := range []string{"", "true"} {
		t.Run("hide="+hide, func(t *testing.T) {
			t.Setenv("HIDE_VERSION_HEADER", hide)
			engine := gin.New()
			engine.Use(middleware.RequestId(), middleware.PoweredBy())
			var localID string
			src := http.Header{
				"x-new-api-VERSION": {"other"}, "X-Oneapi-Request-Id": {"other"},
				"X-Frimodel-Backend": {"other"}, "Via": {"other"}, "Server": {"other"},
				"X-Internal-Proxy": {"other"}, "Set-Cookie": {"other"}, "Location": {"other"},
				"Access-Control-Allow-Origin": {"other"}, "X-Accel-Redirect": {"other"},
				"Connection": {"keep-alive, Content-Language", "Content-Range"},
				"cONNection": {"EXPIRES"}, "Content-Language": {"other"}, "content-range": {"other"},
				"Expires": {"other"}, "Transfer-Encoding": {"chunked"}, "content-length": {"999"},
				"Content-Type": {"application/json"}, "Content-Disposition": {},
				"Cache-Control": {"private", "no-store"}, "Retry-After": {"3"},
				"Anthropic-Ratelimit-Tokens-Remaining": {"54"}, "X-RateLimit-Limit-Requests": {"25"},
			}
			engine.GET("/copy", func(c *gin.Context) {
				localID = c.GetString(common.RequestIdKey)
				c.Header("Access-Control-Allow-Origin", "local")
				service.IOCopyBytesGracefully(c, &http.Response{Header: src, StatusCode: 201}, []byte("{}"))
			})
			engine.GET("/stream", func(c *gin.Context) {
				c.Header("Content-Type", "text/event-stream")
				c.Writer.Flush()
			})
			engine.GET("/error", func(c *gin.Context) { c.AbortWithStatus(401) })
			for _, path := range []string{"/copy", "/stream", "/error"} {
				rec := httptest.NewRecorder()
				engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
				h := rec.Result().Header
				if hide == "true" {
					require.Empty(t, h.Values("X-New-Api-Version"))
				} else {
					require.Equal(t, []string{common.Version}, h.Values("X-New-Api-Version"))
				}
				if path != "/copy" {
					continue
				}
				require.Equal(t, 201, rec.Code)
				require.Equal(t, "{}", rec.Body.String())
				require.NotContains(t, h, "Transfer-Encoding")
				for _, values := range h {
					require.NotContains(t, values, "other")
				}
				require.NotEmpty(t, localID)
				require.Equal(t, []string{localID}, h.Values(common.RequestIdKey))
				require.Equal(t, "local", h.Get("Access-Control-Allow-Origin"))
				require.Equal(t, "2", h.Get("Content-Length"))
				require.Equal(t, "application/json", h.Get("Content-Type"))
				require.Equal(t, []string{"private", "no-store"}, h.Values("Cache-Control"))
				require.Equal(t, "3", h.Get("Retry-After"))
				require.Equal(t, "54", h.Get("Anthropic-Ratelimit-Tokens-Remaining"))
				require.Equal(t, "25", h.Get("X-RateLimit-Limit-Requests"))
				require.Equal(t, "other", src.Get("X-Frimodel-Backend"))
			}
		})
	}
}
