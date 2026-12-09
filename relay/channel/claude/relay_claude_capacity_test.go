package claude

import (
	"net/http/httptest"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestHandleStreamResponseData_IgnoresHTTP200ForCapacityErrors(t *testing.T) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	info := &relaycommon.RelayInfo{}
	claudeInfo := &ClaudeResponseInfo{}

	err := HandleStreamResponseData(
		ctx,
		info,
		claudeInfo,
		`{"type":"error","error":{"type":"api_error","message":"Selected model is at capacity.Please try a different model."}}`,
		200,
	)
	require.NotNil(t, err)
	require.Equal(t, 529, err.StatusCode)
	require.Equal(t, "api_error", err.ToOpenAIError().Type)
}

func TestResolveClaudeErrorStatusCodeExplicitTypes(t *testing.T) {
	for _, tc := range []struct {
		errorType, message string
		fallback, want     int
	}{
		{"not_found_error", "model: claude-x", 200, 404},
		{"request_too_large", "request exceeds the maximum allowed number of bytes", 200, 413},
		{"invalid_request_error", "prompt is too long", 200, 400},
		// A real HTTP status is authoritative and is never rewritten by type.
		{"invalid_request_error", "internal", 500, 500},
		{"not_found_error", "x", 503, 503},
		// No broad substring matching: an api_error mentioning "invalid" stays 500.
		{"api_error", "invalid response from backend", 200, 500},
	} {
		got := resolveClaudeErrorStatusCode(&types.ClaudeError{Type: tc.errorType, Message: tc.message}, tc.fallback)
		require.Equal(t, tc.want, got, "%s/%d", tc.errorType, tc.fallback)
	}
}
