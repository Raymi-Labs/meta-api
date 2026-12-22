package deepseek

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDeepSeekResponsesPathEligibility(t *testing.T) {
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 7}}
	for _, base := range []string{
		"https://api.deepseek.com", "https://API.DeepSeek.Com.:443/", "http://api.deepseek.com:8443",
		"https://proxy.example/v1/", "https://proxy.example/prefix", "https://proxy.example/%2F",
		"https://user@proxy.example", "https://proxy.example?q=1", "https://proxy.example#test",
		"ftp://proxy.example", "invalid", "",
	} {
		info.ChannelBaseUrl = base
		require.Empty(t, responsesPathKey(info), base)
	}
	info.ChannelBaseUrl = "https://proxy.example:8443/"
	key := responsesPathKey(info)
	require.NotEmpty(t, key)
	info.ChannelBaseUrl = "https://proxy.example:8443"
	require.Equal(t, key, responsesPathKey(info))
	info.ChannelBaseUrl = "https://other.example:8443"
	require.NotEqual(t, key, responsesPathKey(info))
	info.ChannelId = 0
	require.Empty(t, responsesPathKey(info))
}

func TestDeepSeekResponsesPathRetryGuard(t *testing.T) {
	const target = "https://proxy.example/responses"
	for _, tc := range []string{"direct", "redirect", "wrong-url", "get", "no-request", "canceled", "written", "success"} {
		t.Run(tc, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
			resp := &http.Response{StatusCode: http.StatusMethodNotAllowed, Request: httptest.NewRequest(http.MethodPost, target, nil)}
			switch tc {
			case "redirect":
				resp.Request.Response = &http.Response{StatusCode: http.StatusTemporaryRedirect}
			case "wrong-url":
				resp.Request.URL.Host = "other.example"
			case "get":
				resp.Request.Method = http.MethodGet
			case "no-request":
				resp.Request = nil
			case "canceled":
				cancel()
			case "written":
				c.Writer.WriteHeaderNow()
			case "success":
				resp.StatusCode = http.StatusOK
			}
			require.Equal(t, tc == "direct", canRetryResponsesPath(c, resp, target))
		})
	}
}
