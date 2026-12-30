package types

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestToClaudeErrorNeverEmitsNilOrPlaceholderType(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    *NewAPIError
		expect string
	}{
		// Anthropic bodies parsed as generic errors carry type but no code.
		{"anthropic 400 without code", WithOpenAIError(OpenAIError{Message: "prompt is too long", Type: "invalid_request_error"}, 400), "invalid_request_error"},
		{"standard type wins over provider code", WithOpenAIError(OpenAIError{Message: "context", Type: "invalid_request_error", Code: "context_length_exceeded"}, 400), "invalid_request_error"},
		{"standard type normalized", WithOpenAIError(OpenAIError{Message: "x", Type: " Overloaded_Error "}, 529), "overloaded_error"},
		{"standard type preserved over status", WithOpenAIError(OpenAIError{Message: "x", Type: "not_found_error"}, 400), "not_found_error"},
		{"standard code when type is placeholder", WithOpenAIError(OpenAIError{Message: "x", Type: "upstream_error", Code: "rate_limit_error"}, 400), "rate_limit_error"},
		{"typed error code", NewOpenAIError(errors.New("x"), ErrorCode("authentication_error"), 401), "authentication_error"},
		{"empty type becomes placeholder then status", WithOpenAIError(OpenAIError{Message: "x"}, 400), "invalid_request_error"},
		{"literal nil type", WithOpenAIError(OpenAIError{Message: "x", Type: "<nil>"}, 400), "invalid_request_error"},
		{"openai_error placeholder", WithOpenAIError(OpenAIError{Message: "x", Type: "openai_error"}, 401), "authentication_error"},
		{"new_api_error placeholder", WithOpenAIError(OpenAIError{Message: "x", Type: "new_api_error"}, 403), "permission_error"},
		{"provider type 404", WithOpenAIError(OpenAIError{Message: "x", Type: "model_not_found", Code: "model_not_found"}, 404), "not_found_error"},
		{"provider type 413", WithOpenAIError(OpenAIError{Message: "x", Type: "payload_too_large"}, 413), "request_too_large"},
		{"provider type 429", WithOpenAIError(OpenAIError{Message: "x", Type: "insufficient_quota", Code: "insufficient_quota"}, 429), "rate_limit_error"},
		{"provider type 529", WithOpenAIError(OpenAIError{Message: "x", Type: "server_busy"}, 529), "overloaded_error"},
		{"numeric code", WithOpenAIError(OpenAIError{Message: "x", Type: "upstream_error", Code: 400}, 400), "invalid_request_error"},
		{"other 4xx stays client error", WithOpenAIError(OpenAIError{Message: "x", Type: "unprocessable"}, 422), "invalid_request_error"},
		// A real upstream 5xx must never be downgraded to a client error.
		{"upstream 500 server_error", WithOpenAIError(OpenAIError{Message: "x", Type: "server_error"}, 500), "api_error"},
		{"upstream 503 placeholder", WithOpenAIError(OpenAIError{Message: "x", Type: "upstream_error", Code: nil}, 503), "api_error"},
		{"missing status", WithOpenAIError(OpenAIError{Message: "x", Type: "upstream_error"}, 0), "api_error"},
		{"openai type without relay error", &NewAPIError{Err: errors.New("x"), errorType: ErrorTypeOpenAIError, StatusCode: 400}, "invalid_request_error"},
		{"claude upstream type preserved", WithClaudeError(ClaudeError{Type: "overloaded_error", Message: "x"}, 529), "overloaded_error"},
		{"local new api error 400 maps to standard type", NewErrorWithStatusCode(errors.New("sensitive_words_detected"), ErrorCodeSensitiveWordsDetected, http.StatusBadRequest), "invalid_request_error"},
		{"local new api error 401 maps to authentication_error", NewErrorWithStatusCode(errors.New("invalid token"), ErrorCodeAccessDenied, http.StatusUnauthorized), "authentication_error"},
		{"local new api error 403 maps to permission_error", NewErrorWithStatusCode(errors.New("forbidden"), ErrorCodeAccessDenied, http.StatusForbidden), "permission_error"},
		{"local new api error 404 maps to not_found_error", NewErrorWithStatusCode(errors.New("model not found"), ErrorCodeModelNotFound, http.StatusNotFound), "not_found_error"},
		{"local new api error 413 maps to request_too_large", NewErrorWithStatusCode(errors.New("too large"), ErrorCode("request_body_too_large"), http.StatusRequestEntityTooLarge), "request_too_large"},
		{"local new api error 429 maps to rate_limit_error", NewErrorWithStatusCode(errors.New("rate limited"), ErrorCode("rate_limited"), http.StatusTooManyRequests), "rate_limit_error"},
		{"local new api error 500 maps to api_error", NewError(errors.New("panic"), ErrorCodeRelayPanic), "api_error"},
		{"local new api error 503 maps to api_error", NewErrorWithStatusCode(errors.New("no channel"), ErrorCodeNoAvailableChannel, http.StatusServiceUnavailable), "api_error"},
		{"local new api error 529 maps to overloaded_error", NewErrorWithStatusCode(errors.New("busy"), ErrorCode("overloaded"), 529), "overloaded_error"},
		{"local new api error 503 with standard overloaded_error code", NewErrorWithStatusCode(errors.New("busy"), ErrorCode("overloaded_error"), http.StatusServiceUnavailable), "overloaded_error"},
		{"local new api error 500 never downgraded to 4xx code", NewErrorWithStatusCode(errors.New("internal"), ErrorCode("invalid_request_error"), http.StatusInternalServerError), "api_error"},
		{"untyped local error falls back to status", &NewAPIError{Err: errors.New("x"), StatusCode: http.StatusServiceUnavailable}, "api_error"},
		{"empty local error fills non-empty message", &NewAPIError{StatusCode: http.StatusBadRequest}, "invalid_request_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.err.ToClaudeError()
			require.Equal(t, tc.expect, got.Type)
			require.NotEmpty(t, got.Message)
			data, err := common.Marshal(got)
			require.NoError(t, err)
			require.NotContains(t, string(data), "<nil>")
			require.Contains(t, string(data), `"type":"`+tc.expect+`"`)
		})
	}
}

func TestToClaudeErrorKeepsMessageAndOpenAIShape(t *testing.T) {
	err := WithOpenAIError(OpenAIError{Message: "prompt is too long: 210000 tokens > 200000 maximum", Type: "invalid_request_error"}, 400)
	claudeErr := err.ToClaudeError()
	require.Equal(t, "prompt is too long: 210000 tokens > 200000 maximum", claudeErr.Message)
	// The OpenAI wire shape is unchanged by the Claude mapping.
	openAIErr := err.ToOpenAIError()
	require.Equal(t, "invalid_request_error", openAIErr.Type)
	require.Nil(t, openAIErr.Code)
	require.Equal(t, ErrorCode("unknown_error"), err.GetErrorCode())
}

func TestToClaudeErrorNeverDowngradesServerStatus(t *testing.T) {
	for _, status := range []int{500, 502, 503, 529} {
		want := "api_error"
		if status == 529 {
			want = "overloaded_error"
		}
		for _, clientType := range []string{"invalid_request_error", "permission_error", "rate_limit_error"} {
			for name, err := range map[string]*NewAPIError{
				"openai type":            WithOpenAIError(OpenAIError{Message: "x", Type: clientType}, status),
				"openai code":            WithOpenAIError(OpenAIError{Message: "x", Type: "upstream_error", Code: clientType}, status),
				"openai type and code":   WithOpenAIError(OpenAIError{Message: "x", Type: clientType, Code: clientType}, status),
				"openai typed code":      NewOpenAIError(errors.New("x"), ErrorCode(clientType), status),
				"claude type":            WithClaudeError(ClaudeError{Message: "x", Type: clientType}, status),
				"claude normalized type": WithClaudeError(ClaudeError{Message: "x", Type: " " + strings.ToUpper(clientType) + " "}, status),
			} {
				t.Run(fmt.Sprintf("%d/%s/%s", status, clientType, name), func(t *testing.T) {
					require.Equal(t, want, err.ToClaudeError().Type)
				})
			}
		}
	}
	// Server types reported by the upstream are still honored on any 5xx.
	require.Equal(t, "overloaded_error", WithOpenAIError(OpenAIError{Message: "x", Type: "overloaded_error"}, 503).ToClaudeError().Type)
	require.Equal(t, "overloaded_error", WithClaudeError(ClaudeError{Message: "x", Type: "overloaded_error"}, 500).ToClaudeError().Type)
	require.Equal(t, "api_error", WithClaudeError(ClaudeError{Message: "x", Type: "api_error"}, 529).ToClaudeError().Type)
	// A 5xx body with a 4xx type and a server code keeps the server code.
	require.Equal(t, "api_error", WithOpenAIError(OpenAIError{Message: "x", Type: "invalid_request_error", Code: "api_error"}, 502).ToClaudeError().Type)
}

func TestToClaudeErrorNormalizesClaudeRelayType(t *testing.T) {
	for _, tc := range []struct {
		name, rawType, wantRelayType string
		status                       int
		expect                       string
	}{
		{"empty becomes placeholder then status", "", "upstream_error", 400, "invalid_request_error"},
		{"empty on 5xx", "", "upstream_error", 503, "api_error"},
		{"padded literal nil", " <nil> ", " <nil> ", 401, "authentication_error"},
		{"literal nil any case", "<NIL>", "<NIL>", 429, "rate_limit_error"},
		{"new_api_error placeholder", "new_api_error", "new_api_error", 403, "permission_error"},
		{"standard type normalized", " Overloaded_Error ", " Overloaded_Error ", 529, "overloaded_error"},
		{"standard 4xx type preserved over status", "not_found_error", "not_found_error", 400, "not_found_error"},
		{"private type maps status", "mystery_error", "mystery_error", 500, "api_error"},
		{"private type 4xx", "mystery_error", "mystery_error", 422, "invalid_request_error"},
		{"private type 529", "server_busy", "server_busy", 529, "overloaded_error"},
		{"private type without status", "mystery_error", "mystery_error", 0, "api_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := WithClaudeError(ClaudeError{Type: tc.rawType, Message: "upstream detail"}, tc.status)
			got := err.ToClaudeError()
			require.Equal(t, tc.expect, got.Type)
			require.Equal(t, "upstream detail", got.Message)
			// The raw upstream type stays on the relay error and the OpenAI shape.
			require.Equal(t, tc.wantRelayType, err.RelayError.(ClaudeError).Type)
			require.Equal(t, tc.wantRelayType, err.ToOpenAIError().Type)
			data, marshalErr := common.Marshal(got)
			require.NoError(t, marshalErr)
			require.NotContains(t, string(data), "<nil>")
		})
	}
}

func TestToClaudeErrorTrimsNilTypeOnFallback(t *testing.T) {
	// A relay error of an unexpected shape leaves no type; untyped local errors
	// carry a padded placeholder. Both fall back to the status mapping.
	for _, err := range []*NewAPIError{
		{Err: errors.New("x"), errorType: ErrorTypeClaudeError, StatusCode: 404, RelayError: "unexpected"},
		{Err: errors.New("x"), errorType: ErrorType(" <nil> "), StatusCode: 404},
		{Err: errors.New("x"), errorType: ErrorType("\t<Nil>\n"), StatusCode: 404},
	} {
		require.Equal(t, "not_found_error", err.ToClaudeError().Type)
	}
}

func TestClaudeBodyLimitAndEmptyErrors(t *testing.T) {
	limit := WithOpenAIError(OpenAIError{Type: "invalid_request_error", Code: "request_body_too_large", Message: "too large"}, http.StatusRequestEntityTooLarge)
	require.Equal(t, "request_too_large", limit.ToClaudeError().Type)
	require.Equal(t, "invalid_request_error", limit.ToOpenAIError().Type)
	var missing *NewAPIError
	require.Equal(t, "api_error", missing.ToClaudeError().Type)
	require.NotEmpty(t, missing.ToOpenAIError().Message)
	require.Equal(t, "api_error", WithClaudeError(ClaudeError{Message: " "}, 500).ToClaudeError().Message)
}
