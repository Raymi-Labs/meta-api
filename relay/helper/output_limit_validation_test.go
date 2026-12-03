package helper

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestChatOutputLimitRejectsOverflowForBothAliases(t *testing.T) {
	for _, field := range []string{"max_tokens", "max_completion_tokens"} {
		for _, value := range []string{"-1", "1.5", "18446744073709551615"} {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
				strings.NewReader(fmt.Sprintf(`{"model":"kimi-k3","messages":[{"role":"user","content":"hi"}],"%s":%s}`, field, value)))
			c.Request.Header.Set("Content-Type", "application/json")
			_, err := GetAndValidateTextRequest(c, relayconstant.RelayModeChatCompletions)
			require.Error(t, err, field+"="+value)
		}
	}
}

func TestVerifiedOutputLimitAtRequestBoundary(t *testing.T) {
	for _, api := range []struct{ path, field, payload string }{
		{"/v1/chat/completions", "max_tokens", `"messages":[{"role":"user","content":"test"}]`},
		{"/v1/chat/completions", "max_completion_tokens", `"messages":[{"role":"user","content":"test"}]`},
		{"/v1/responses", "max_output_tokens", `"input":"test"`},
	} {
		for _, tc := range []struct {
			name, model, value string
			reject             bool
		}{
			{"omitted", "gpt-6.2-sol", "", false},
			{"zero", "gpt-6.2-sol", "0", false},
			{"null", "gpt-6.2-sol", "null", false},
			{"equal", "gpt-6.2-sol", "128000", false},
			{"over", "gpt-6.2-sol", "128001", true},
			{"reported", "gpt-6.2-sol", "899905181", true},
			{"unverified alias", "gpt-6.2-sol-custom", "128001", false},
			{"integer guard", "unverified-model", "1073741824", true},
		} {
			t.Run(api.field+"/"+tc.name, func(t *testing.T) {
				fields := ""
				if tc.value != "" {
					fields = fmt.Sprintf(`,"%s":%s`, api.field, tc.value)
				}
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, api.path, strings.NewReader(fmt.Sprintf(`{"model":"%s",%s%s}`, tc.model, api.payload, fields)))
				c.Request.Header.Set("Content-Type", "application/json")
				t.Cleanup(func() { common.CleanupBodyStorage(c) })
				format := types.RelayFormatOpenAI
				if api.path == "/v1/responses" {
					format = types.RelayFormatOpenAIResponses
				}
				_, err := GetAndValidateRequest(c, format)
				if !tc.reject {
					require.NoError(t, err)
					return
				}
				var apiErr *types.NewAPIError
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
				require.Contains(t, apiErr.Error(), api.field)
				require.Contains(t, apiErr.Error(), tc.value)
			})
		}
	}
}

func TestOutputLimitInvalidNumbersAndMixedChatFields(t *testing.T) {
	for _, tc := range []struct{ path, fields, wantParam string }{
		{"/v1/chat/completions", `"max_tokens":1073741824,"max_completion_tokens":12`, "max_tokens"},
		{"/v1/chat/completions", `"max_tokens":12,"max_completion_tokens":128001`, "max_completion_tokens"},
		{"/v1/chat/completions", `"MaX_TOKENS":12,"max_tokens":128001`, "max_tokens"},
		{"/v1/responses", `"max_output_tokens":128001,"MAX_OUTPUT_TOKENS":8`, "max_output_tokens"},
		{"/v1/responses", `"MODEL":"custom","max_output_tokens":12`, "model"},
		{"/v1/chat/completions", `"max_tokens":-1`, "max_tokens"},
		{"/v1/chat/completions", `"max_completion_tokens":1.5`, "max_completion_tokens"},
		{"/v1/responses", `"max_output_tokens":"128001"`, "max_output_tokens"},
		{"/v1/responses", `"max_output_tokens":18446744073709551616`, "max_output_tokens"},
	} {
		t.Run(tc.fields, func(t *testing.T) {
			format, input := types.RelayFormatOpenAI, `"messages":[{"role":"user","content":"ok"}]`
			if tc.path == "/v1/responses" {
				format, input = types.RelayFormatOpenAIResponses, `"input":"ok"`
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(`{"model":"gpt-6.2-sol",`+input+`,`+tc.fields+`}`))
			c.Request.Header.Set("Content-Type", "application/json")
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			_, err := GetAndValidateRequest(c, format)
			var apiErr *types.NewAPIError
			require.ErrorAs(t, err, &apiErr)
			require.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
			require.Contains(t, apiErr.Error(), tc.wantParam)
			require.Equal(t, tc.wantParam, apiErr.ToOpenAIError().Param)
			require.Equal(t, "invalid_request_error", apiErr.ToOpenAIError().Type)
			if strings.Contains(tc.fields, "18446744073709551616") {
				require.Contains(t, apiErr.Error(), "18446744073709551616")
				require.Contains(t, apiErr.Error(), "128000")
			}
		})
	}
}

func TestResponsesTemplateCannotMaskOversizeOutput(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"gpt-6.2-sol","prompt":{"id":"fixture"},"max_output_tokens":128001}`))
	c.Request.Header.Set("Content-Type", "application/json")
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	_, err := GetAndValidateResponsesRequest(c)
	var rejection *types.NewAPIError
	require.ErrorAs(t, err, &rejection)
	require.Equal(t, http.StatusBadRequest, rejection.StatusCode)
	require.Equal(t, types.ErrorCodeMaxTokensExceeded, rejection.GetErrorCode())
}
