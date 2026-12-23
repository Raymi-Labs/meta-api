package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
)

func TestResetStatusCode(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name             string
		statusCode       int
		statusCodeConfig string
		expectedCode     int
	}{
		{
			name:             "map string value",
			statusCode:       429,
			statusCodeConfig: `{"429":"503"}`,
			expectedCode:     503,
		},
		{
			name:             "map int value",
			statusCode:       429,
			statusCodeConfig: `{"429":503}`,
			expectedCode:     503,
		},
		{
			name:             "skip invalid string value",
			statusCode:       429,
			statusCodeConfig: `{"429":"bad-code"}`,
			expectedCode:     429,
		},
		{
			name:             "skip status code 200",
			statusCode:       200,
			statusCodeConfig: `{"200":503}`,
			expectedCode:     200,
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			newAPIError := &types.NewAPIError{
				StatusCode: tc.statusCode,
			}
			ResetStatusCode(newAPIError, tc.statusCodeConfig)
			require.Equal(t, tc.expectedCode, newAPIError.StatusCode)
		})
	}
}

type relayErrorBody struct {
	io.Reader
	closeCount int
}

func (b *relayErrorBody) Close() error {
	b.closeCount++
	return nil
}

func TestRelayErrorHandlerClosesBodyOnce(t *testing.T) {
	for _, tc := range []struct {
		name string
		body io.Reader
	}{
		{"complete", strings.NewReader(`{"error":{"message":"gateway timeout"}}`)},
		{"interrupted", io.MultiReader(strings.NewReader(`{"error":`), iotest.ErrReader(io.ErrUnexpectedEOF))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &relayErrorBody{Reader: tc.body}
			resp := &http.Response{
				StatusCode: http.StatusGatewayTimeout,
				Header:     http.Header{"Retry-After": {"7"}, "X-Request-Id": {"upstream-123"}},
				Body:       body,
			}

			apiErr := RelayErrorHandler(t.Context(), resp, false)
			require.Equal(t, 1, body.closeCount)
			require.NotNil(t, apiErr)
			require.Equal(t, http.StatusGatewayTimeout, apiErr.StatusCode)
			require.Equal(t, http.StatusGatewayTimeout, apiErr.UpstreamStatusCode)
			require.Equal(t, 7*time.Second, apiErr.RetryAfter)
			require.NotNil(t, apiErr.Upstream)
			require.Equal(t, "upstream-123", apiErr.Upstream.RequestID)
		})
	}
}

func TestRelayErrorHandlerAttachesUpstreamDiagnostics(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "https://crs.example.com/openai/v1/responses?api_key=secret", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.ContentLength = 1114684
	resp := &http.Response{
		StatusCode: http.StatusBadRequest,
		Header: http.Header{
			"X-Request-Id": []string{"2hr1mdrh0ni"},
		},
		Body:    io.NopCloser(strings.NewReader(`{"error":{"message":"bad payload","type":"upstream_error","code":null}}`)),
		Request: req,
	}

	apiErr := RelayErrorHandler(context.Background(), resp, false)
	if apiErr == nil || apiErr.Upstream == nil {
		t.Fatalf("expected upstream diagnostics, got %#v", apiErr)
	}
	if apiErr.Upstream.RequestID != "2hr1mdrh0ni" {
		t.Fatalf("request id = %q", apiErr.Upstream.RequestID)
	}
	if apiErr.Upstream.RequestLength != 1114684 {
		t.Fatalf("request length = %d", apiErr.Upstream.RequestLength)
	}
	if strings.Contains(apiErr.Upstream.URL, "secret") {
		t.Fatalf("upstream url leaked query: %s", apiErr.Upstream.URL)
	}
	if !strings.Contains(apiErr.UpstreamDiagnosticsLogString(), "2hr1mdrh0ni") {
		t.Fatalf("diagnostics log missing request id: %s", apiErr.UpstreamDiagnosticsLogString())
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 8, 17, 12, 0, 0, 0, time.UTC)
	require.Equal(t, 30*time.Second, ParseRetryAfter("30", now))
	require.Equal(t, 45*time.Second, ParseRetryAfter(now.Add(45*time.Second).Format(http.TimeFormat), now))
	require.Zero(t, ParseRetryAfter("0", now))
	require.Zero(t, ParseRetryAfter(now.Add(-time.Second).Format(http.TimeFormat), now))
	require.Zero(t, ParseRetryAfter("invalid", now))
}

func TestRelayErrorHandlerPreservesRateLimitMetadataAfterMapping(t *testing.T) {
	resp := &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Header:     http.Header{"Retry-After": []string{"7"}},
		Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"rate limited","type":"rate_limit_error","code":"rate_limit"}}`)),
	}

	apiErr := RelayErrorHandler(context.Background(), resp, false)
	ResetStatusCode(apiErr, `{"429":503}`)
	require.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
	require.Equal(t, http.StatusTooManyRequests, apiErr.UpstreamStatusCode)
	require.Equal(t, 7*time.Second, apiErr.RetryAfter)
	require.True(t, IsUpstreamRateLimitError(apiErr))
}

func TestTaskErrorFromAPIErrorPreservesRateLimitMetadata(t *testing.T) {
	apiErr := types.NewOpenAIError(errors.New("rate limited"), types.ErrorCodeBadResponseStatusCode, http.StatusServiceUnavailable)
	apiErr.UpstreamStatusCode = http.StatusTooManyRequests
	apiErr.RetryAfter = 7 * time.Second

	taskErr := TaskErrorFromAPIError(apiErr)
	require.NotNil(t, taskErr)
	require.Equal(t, http.StatusServiceUnavailable, taskErr.StatusCode)
	require.Equal(t, http.StatusTooManyRequests, taskErr.UpstreamStatusCode)
	require.Equal(t, 7*time.Second, taskErr.RetryAfter)
}
