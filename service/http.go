package service

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"

	"github.com/gin-gonic/gin"
)

func CloseResponseBodyGracefully(httpResponse *http.Response) {
	if httpResponse == nil || httpResponse.Body == nil {
		return
	}
	err := httpResponse.Body.Close()
	if err != nil {
		common.SysError("failed to close response body: " + err.Error())
	}
}

// CopyRelayResponseHeaders leaves identity, routing, cookies, CORS and framing
// to this gateway. Keep the original response intact for internal diagnostics.
func CopyRelayResponseHeaders(dst, src http.Header) {
	connectionFields := make(map[string]bool)
	for name, values := range src {
		if strings.EqualFold(name, "Connection") {
			for _, value := range values {
				for _, field := range strings.Split(value, ",") {
					connectionFields[strings.ToLower(strings.TrimSpace(field))] = true
				}
			}
		}
	}
	for name, values := range src {
		key := strings.ToLower(name)
		if len(values) == 0 || connectionFields[key] || !allowRelayResponseHeader(key) {
			continue
		}
		dst[http.CanonicalHeaderKey(name)] = slices.Clone(values)
	}
}

func allowRelayResponseHeader(key string) bool {
	switch key {
	case "content-type", "content-encoding", "content-language", "content-disposition",
		"accept-ranges", "content-range", "cache-control", "expires", "retry-after",
		"ratelimit", "ratelimit-policy", "ratelimit-limit", "ratelimit-remaining", "ratelimit-reset":
		return true
	}
	return strings.HasPrefix(key, "anthropic-ratelimit-") || strings.HasPrefix(key, "x-ratelimit-")
}

func IOCopyBytesGracefully(c *gin.Context, src *http.Response, data []byte) {
	if c.Writer == nil {
		return
	}

	body := io.NopCloser(bytes.NewBuffer(data))

	// We shouldn't set the header before we parse the response body, because the parse part may fail.
	// And then we will have to send an error response, but in this case, the header has already been set.
	// So the httpClient will be confused by the response.
	// For example, Postman will report error, and we cannot check the response at all.
	if src != nil {
		CopyRelayResponseHeaders(c.Writer.Header(), src.Header)
	}

	// set Content-Length header manually BEFORE calling WriteHeader
	c.Writer.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))

	// Write header with status code (this sends the headers)
	if src != nil {
		c.Writer.WriteHeader(src.StatusCode)
	} else {
		c.Writer.WriteHeader(http.StatusOK)
	}

	_, err := io.Copy(c.Writer, body)
	if err != nil {
		logger.LogError(c, fmt.Sprintf("failed to copy response body: %s", err.Error()))
	}
	c.Writer.Flush()
}
