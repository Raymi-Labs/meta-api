package deepseek

import (
	"bytes"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/samber/hot"
)

// Only remember the path, never the request, credentials or response. A changed
// base or a different channel must negotiate independently.
var versionedPaths = hot.NewHotCache[string, bool](hot.LRU, 256).WithTTL(10 * time.Minute).Build()

func responsesPathKey(info *relaycommon.RelayInfo) string {
	if info.ChannelId <= 0 {
		return ""
	}
	base := strings.TrimRight(info.ChannelBaseUrl, "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		base != u.Scheme+"://"+u.Host || strings.EqualFold(strings.TrimRight(u.Hostname(), "."), "api.deepseek.com") {
		return ""
	}
	return fmt.Sprintf("%d:%s", info.ChannelId, base)
}

func directPost(resp *http.Response, target string) bool {
	req := resp.Request
	return req != nil && req.Response == nil && req.Method == http.MethodPost && req.URL != nil && req.URL.String() == target
}

func canRetryResponsesPath(c *gin.Context, resp *http.Response, target string) bool {
	return resp.StatusCode == http.StatusMethodNotAllowed && directPost(resp, target) &&
		c.Request.Context().Err() == nil && !c.Writer.Written()
}

// Use a request-local adaptor and independent readers over the same final
// bytes. Never change the channel base shared with other protocol handlers.
func (a Adaptor) doResponsesRequest(c *gin.Context, info *relaycommon.RelayInfo, body *bytes.Reader) (*http.Response, error) {
	key := responsesPathKey(info)
	if key == "" || a.AcquireAdditionalRPM == nil || c.Request.Method != http.MethodPost {
		return channel.DoApiRequest(&a, c, info, body)
	}
	a.versionedResponses, _ = versionedPaths.MustGet(key)
	retryBody := *body
	resp, err := channel.DoApiRequest(&a, c, info, body)
	if err != nil {
		return nil, err
	}
	if a.versionedResponses && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed) {
		versionedPaths.Delete(key)
	}
	target, _ := a.GetRequestURL(info)
	if !canRetryResponsesPath(c, resp, target) {
		return resp, nil
	}

	_ = resp.Body.Close()
	if capacityErr := a.AcquireAdditionalRPM(c, info); capacityErr != nil {
		return nil, capacityErr
	}
	a.versionedResponses = !a.versionedResponses
	target, _ = a.GetRequestURL(info)
	logger.LogWarn(c.Request.Context(), fmt.Sprintf("DeepSeek Responses HTTP 405: retrying channel %d with versioned path=%t", info.ChannelId, a.versionedResponses))
	resp, err = channel.DoApiRequest(&a, c, info, &retryBody)
	if err == nil && a.versionedResponses && resp.StatusCode == http.StatusOK && directPost(resp, target) {
		contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if contentType == "application/json" || contentType == "text/event-stream" {
			versionedPaths.Set(key, true)
		}
	}
	return resp, err
}
