package controller

import (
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

// Relay must keep typed validator errors (code, cause, param) and only lower
// the legacy local 500 default to 400. See
// .agents/notes/implemented/bug-fix/2026-12-09-claude-error-status-and-keepalive-grace.md
func TestRelayRequestValidationKeepsTypedClientErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Not configured as a verified model, so the gateway integer bound applies.
	const modelID = "fixture-unverified-output-model"
	const overGateway = `2000000000`
	for _, tc := range []struct {
		name, path, body string
		format           types.RelayFormat
		code             types.ErrorCode
		// param is set only for typed output-budget errors.
		param string
		class types.FailureClass
	}{
		{"chat max_tokens exceeded", "/v1/chat/completions", `{"model":"` + modelID + `","messages":[{"role":"user","content":"x"}],"max_tokens":` + overGateway + `,"stream":true}`, types.RelayFormatOpenAI, types.ErrorCodeMaxTokensExceeded, "max_tokens", types.FailureUserRequest},
		{"chat max_completion_tokens exceeded", "/v1/chat/completions", `{"model":"` + modelID + `","messages":[{"role":"user","content":"x"}],"max_completion_tokens":` + overGateway + `}`, types.RelayFormatOpenAI, types.ErrorCodeMaxTokensExceeded, "max_completion_tokens", types.FailureUserRequest},
		{"responses max_output_tokens exceeded", "/v1/responses", `{"model":"` + modelID + `","input":"x","max_output_tokens":` + overGateway + `,"stream":true}`, types.RelayFormatOpenAIResponses, types.ErrorCodeMaxTokensExceeded, "max_output_tokens", types.FailureUserRequest},
		{"duplicate budget param", "/v1/chat/completions", `{"model":"` + modelID + `","messages":[{"role":"user","content":"x"}],"max_tokens":1,"max_tokens":2}`, types.RelayFormatOpenAI, types.ErrorCodeBadRequestBody, "max_tokens", types.FailureUserRequest},
		{"chat missing model", "/v1/chat/completions", `{"messages":[{"role":"user","content":"x"}]}`, types.RelayFormatOpenAI, types.ErrorCodeInvalidRequest, "", types.FailureUnknown},
		{"claude missing messages", "/v1/messages", `{"model":"` + modelID + `","max_tokens":16,"stream":true}`, types.RelayFormatClaude, types.ErrorCodeInvalidRequest, "", types.FailureUnknown},
		{"claude missing max_tokens", "/v1/messages", `{"model":"` + modelID + `","messages":[{"role":"user","content":"x"}],"stream":true}`, types.RelayFormatClaude, types.ErrorCodeInvalidRequest, "", types.FailureUnknown},
		{"claude zero max_tokens", "/v1/messages", `{"model":"` + modelID + `","max_tokens":0,"messages":[{"role":"user","content":"x"}]}`, types.RelayFormatClaude, types.ErrorCodeInvalidRequest, "", types.FailureUnknown},
		// Rerank still builds types.NewError, whose default status is 500.
		{"rerank legacy local 500", "/v1/rerank", `{"model":"` + modelID + `","documents":["a"]}`, types.RelayFormatRerank, types.ErrorCodeInvalidRequest, "", types.FailureUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var final *types.NewAPIError
			router := gin.New()
			router.POST(tc.path, func(c *gin.Context) {
				defer common.CleanupBodyStorage(c)
				Relay(c, tc.format)
				// service.MarkRequestFailure stores the client-facing error here.
				value, _ := c.Get("final_request_failure")
				final, _ = value.(*types.NewAPIError)
			})
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.Contains(t, w.Header().Get("Content-Type"), "application/json")
			body := w.Body.String()
			require.NotNil(t, final)
			require.Equal(t, http.StatusBadRequest, final.StatusCode)
			require.Equal(t, tc.code, final.GetErrorCode())
			require.True(t, types.IsSkipRetryError(final))
			require.Equal(t, tc.class, types.ClassifyFailure(final))

			if tc.format == types.RelayFormatClaude {
				require.Equal(t, "error", gjson.Get(body, "type").Str)
				require.Equal(t, "invalid_request_error", gjson.Get(body, "error.type").Str)
				if strings.Contains(tc.name, "max_tokens") {
					require.Contains(t, gjson.Get(body, "error.message").Str, "max_tokens")
				} else {
					require.Contains(t, gjson.Get(body, "error.message").Str, "messages")
				}
				require.Equal(t, types.ErrorTypeNewAPIError, final.GetErrorType())
				return
			}
			require.Equal(t, string(tc.code), gjson.Get(body, "error.code").Str)
			if tc.param == "" {
				require.Nil(t, final.OutputTokenParamError())
				require.Equal(t, "new_api_error", gjson.Get(body, "error.type").Str)
				return
			}
			param := final.OutputTokenParamError()
			require.NotNil(t, param, "typed output-budget cause must survive Relay")
			require.Equal(t, tc.param, param.Param)
			require.Equal(t, "invalid_request_error", gjson.Get(body, "error.type").Str)
			require.Equal(t, tc.param, gjson.Get(body, "error.param").Str)
			if tc.code == types.ErrorCodeMaxTokensExceeded {
				require.Contains(t, gjson.Get(body, "error.message").Str, overGateway)
			}
		})
	}
}

func TestRelayNotFoundUsesAnthropicEnvelopeOnClaudeMessages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		path   string
		claude bool
	}{
		{"/v1/messages", true},
		{"/v1/messages/unknown", true},
		{"/v1/unknown", false},
	} {
		r := gin.New()
		r.GET(tc.path, RelayNotFound)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		require.Equal(t, http.StatusNotFound, w.Code)
		body := w.Body.String()
		if tc.claude {
			require.Equal(t, "error", gjson.Get(body, "type").Str, tc.path)
			require.Equal(t, "not_found_error", gjson.Get(body, "error.type").Str, tc.path)
			require.Contains(t, gjson.Get(body, "error.message").Str, tc.path)
		} else {
			require.False(t, gjson.Get(body, "type").Exists(), tc.path)
			require.Equal(t, "invalid_request_error", gjson.Get(body, "error.type").Str, tc.path)
		}
	}
}
