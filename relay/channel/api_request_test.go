package channel

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestProcessHeaderOverride_ChannelTestSkipsPassthroughRules(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("X-Trace-Id", "trace-123")

	info := &relaycommon.RelayInfo{
		IsChannelTest: true,
		ChannelMeta: &relaycommon.ChannelMeta{
			HeadersOverride: map[string]any{
				"*": "",
			},
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	require.Empty(t, headers)
}

func TestProcessHeaderOverride_ChannelTestSkipsClientHeaderPlaceholder(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("X-Trace-Id", "trace-123")

	info := &relaycommon.RelayInfo{
		IsChannelTest: true,
		ChannelMeta: &relaycommon.ChannelMeta{
			HeadersOverride: map[string]any{
				"X-Upstream-Trace": "{client_header:X-Trace-Id}",
			},
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	_, ok := headers["x-upstream-trace"]
	require.False(t, ok)
}

func TestProcessHeaderOverride_NonTestKeepsClientHeaderPlaceholder(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("X-Trace-Id", "trace-123")

	info := &relaycommon.RelayInfo{
		IsChannelTest:   false,
		OriginModelName: "gpt-5.5",
		ChannelMeta: &relaycommon.ChannelMeta{
			HeadersOverride: map[string]any{
				"X-Upstream-Trace": "{client_header:X-Trace-Id}",
			},
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	require.Equal(t, "trace-123", headers["x-upstream-trace"])
}

func TestProcessHeaderOverride_PassthroughSkipsAcceptEncoding(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("X-Trace-Id", "trace-123")
	ctx.Request.Header.Set("Accept-Encoding", "gzip")

	info := &relaycommon.RelayInfo{
		IsChannelTest: false,
		ChannelMeta: &relaycommon.ChannelMeta{
			HeadersOverride: map[string]any{
				"*": "",
			},
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	require.Equal(t, "trace-123", headers["x-trace-id"])

	_, hasAcceptEncoding := headers["accept-encoding"]
	require.False(t, hasAcceptEncoding)
}

func TestAttachNewAPIRequestIDHeader(t *testing.T) {
	t.Parallel()

	header := http.Header{}
	attachNewAPIRequestIDHeader(header, &relaycommon.RelayInfo{RequestId: " req-123 "})

	require.Equal(t, "req-123", header.Get(upstreamNewAPIRequestIDHeader))
}

func TestAttachNewAPIRequestIDHeaderSkipsBlank(t *testing.T) {
	t.Parallel()

	header := http.Header{}
	attachNewAPIRequestIDHeader(header, &relaycommon.RelayInfo{RequestId: "   "})

	require.Empty(t, header.Get(upstreamNewAPIRequestIDHeader))
}

func TestAttachNewAPIRequestIDHeaderAllowsHeaderOverride(t *testing.T) {
	t.Parallel()

	header := http.Header{}
	attachNewAPIRequestIDHeader(header, &relaycommon.RelayInfo{RequestId: "req-123"})
	req := &http.Request{Header: header}
	applyHeaderOverrideToRequest(req, map[string]string{
		upstreamNewAPIRequestIDHeader: "override-req",
	})

	require.Equal(t, "override-req", req.Header.Get(upstreamNewAPIRequestIDHeader))
}

func TestProcessHeaderOverride_StripsDeprecatedContextBetaForClaude46RuntimeOverride(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	info := &relaycommon.RelayInfo{
		OriginModelName:           "claude-sonnet-4-6",
		ChannelMeta:               &relaycommon.ChannelMeta{},
		UseRuntimeHeadersOverride: true,
		RuntimeHeadersOverride: map[string]any{
			"anthropic-beta": "context-1m-2025-08-07,computer-use-2025-01-24",
		},
	}

	headers, err := processHeaderOverride(info, ctx)
	require.NoError(t, err)
	require.Equal(t, "computer-use-2025-01-24", headers["anthropic-beta"])
}

func TestNewDoRequestErrorMapsResponseHeaderTimeoutToGatewayTimeout(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits", nil)

	apiErr := newDoRequestError(ctx, errors.New(`Post "http://example.test/v1/images/edits": net/http: timeout awaiting response headers`))
	require.Equal(t, http.StatusGatewayTimeout, apiErr.StatusCode)
	require.True(t, apiErr.ResponseHeaderTimeout)
	require.True(t, types.IsSkipRetryError(apiErr))
	require.Contains(t, apiErr.Error(), "upstream response header timeout")
}

func TestNewDoRequestErrorKeepsClientCancellationClassification(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	requestCtx, cancel := context.WithCancel(context.Background())
	cancel()
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(requestCtx)
	apiErr := newDoRequestError(ctx, context.Canceled)
	apiErr.SetMessage(apiErr.Error() + " (request id: req-canceled)")
	require.Equal(t, types.StatusClientClosedRequest, apiErr.StatusCode)
	require.False(t, apiErr.ResponseHeaderTimeout)
	require.Equal(t, types.FailureClientCanceled, types.ClassifyFailure(apiErr))
	require.True(t, types.IsSkipRetryError(apiErr))
}

func TestShouldUseImageHTTPClientForResponsesImageGenerationTool(t *testing.T) {
	t.Parallel()

	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeResponses,
		Request: &dto.OpenAIResponsesRequest{
			Tools: []byte(`[{"type":"image_generation","size":"auto"}]`),
		},
	}

	require.True(t, shouldUseImageHTTPClient(info))
}

func TestShouldUseImageHTTPClientKeepsTextResponsesOnDefaultClient(t *testing.T) {
	t.Parallel()

	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeResponses,
		Request: &dto.OpenAIResponsesRequest{
			Tools: []byte(`[{"type":"web_search_preview"}]`),
		},
	}

	require.False(t, shouldUseImageHTTPClient(info))
}

func TestDoRequestStopsBeforeDispatch(t *testing.T) {
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		w.WriteHeader(200)
	}))
	defer server.Close()
	for _, cause := range []string{"deadline", "cancel", "failed_repair"} {
		t.Run(cause, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
			c.Set(relaycommon.LongOutputTimeoutKey, 28*time.Minute)
			expected := types.ErrorCodeDoRequestFailed
			switch cause {
			case "deadline":
				cancel := relaycommon.StartRetryBudget(c, time.Now().Add(-time.Second))
				defer cancel()
				expected = types.ErrorCodeRetryBudgetExceeded
			case "cancel":
				ctx, cancel := context.WithCancel(c.Request.Context())
				c.Request = c.Request.WithContext(ctx)
				cancel()
				expected = types.ErrorCodeClientCanceled
			case "failed_repair":
				c.Set(relaycommon.LongOutputTransportErrorKey, types.NewError(errors.New("transport ended"), expected))
			}
			// Simulate an adapter with an independent request context.
			req, err := http.NewRequest("POST", server.URL, http.NoBody)
			require.NoError(t, err)
			resp, err := doRequest(c, req, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}})
			require.Nil(t, resp)
			var apiErr *types.NewAPIError
			require.ErrorAs(t, err, &apiErr)
			require.Equal(t, expected, apiErr.GetErrorCode())
			require.Same(t, apiErr, relaycommon.LongOutputTransportError(c))
			require.Zero(t, sent.Load())
		})
	}
}
