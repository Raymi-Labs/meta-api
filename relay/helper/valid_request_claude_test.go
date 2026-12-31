package helper

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGetAndValidateClaudeRequestMaxTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, tc := range []struct {
		name        string
		body        string
		contentType string
		nilBody     bool
		wantErr     string
		wantMax     uint
	}{
		{
			name:    "missing_max_tokens_rejected",
			body:    `{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`,
			wantErr: "max_tokens: Field required",
		},
		{
			name:    "null_max_tokens_rejected",
			body:    `{"model":"claude-sonnet-4-6","max_tokens":null,"messages":[{"role":"user","content":"hi"}]}`,
			wantErr: "max_tokens: Field required",
		},
		{
			name:    "zero_max_tokens_rejected",
			body:    `{"model":"claude-sonnet-4-6","max_tokens":0,"messages":[{"role":"user","content":"hi"}]}`,
			wantErr: "max_tokens: Input should be greater than or equal to 1",
		},
		{
			name:    "negative_max_tokens_rejected",
			body:    `{"model":"claude-sonnet-4-6","max_tokens":-1,"messages":[{"role":"user","content":"hi"}]}`,
			wantErr: "cannot unmarshal",
		},
		{
			name:    "string_max_tokens_rejected",
			body:    `{"model":"claude-sonnet-4-6","max_tokens":"16","messages":[{"role":"user","content":"hi"}]}`,
			wantErr: "cannot unmarshal",
		},
		{
			name:    "float_max_tokens_rejected",
			body:    `{"model":"claude-sonnet-4-6","max_tokens":16.5,"messages":[{"role":"user","content":"hi"}]}`,
			wantErr: "cannot unmarshal",
		},
		{
			name:    "nil_body_rejected",
			nilBody: true,
			wantErr: "request body is empty",
		},
		{
			name:        "valid_max_tokens_without_content_type",
			body:        `{"model":"claude-sonnet-4-6","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`,
			contentType: "",
			wantMax:     64,
		},
		{
			name:        "valid_max_tokens_json",
			body:        `{"model":"claude-sonnet-4-6","max_tokens":1,"messages":[{"role":"user","content":"hi"}]}`,
			contentType: "application/json",
			wantMax:     1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			var reader io.Reader
			if !tc.nilBody {
				reader = strings.NewReader(tc.body)
			}
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", reader)
			if tc.nilBody {
				c.Request.Body = nil
			}
			if tc.contentType != "" {
				c.Request.Header.Set("Content-Type", tc.contentType)
			}
			t.Cleanup(func() { common.CleanupBodyStorage(c) })

			req, err := GetAndValidateClaudeRequest(c)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				require.Nil(t, req)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, req)
			require.Equal(t, tc.wantMax, req.MaxTokens)

			// Body remains readable for downstream passthrough and content capture.
			raw, readErr := io.ReadAll(c.Request.Body)
			require.NoError(t, readErr)
			require.Equal(t, tc.body, string(raw))
		})
	}
}

func TestClaudeSamplingBounds(t *testing.T) {
	for _, tc := range []struct{ parameters, field string }{
		{`"temperature":0,"top_p":1,"top_k":0`, ""},
		{`"temperature":1,"top_p":0,"top_k":100`, ""},
		{`"temperature":-0.001`, "temperature"},
		{`"temperature":1.001`, "temperature"},
		{`"temperature":5`, "temperature"},
		{`"top_p":-0.001`, "top_p"},
		{`"top_p":1.001`, "top_p"},
		{`"top_k":-1`, "top_k"},
		{`"top_k":1.2`, "top_k"},
	} {
		t.Run(tc.parameters, func(t *testing.T) {
			for _, name := range []string{"claude-fable-5-2", "claude-haiku-5-5", "claude-sonnet-5-5"} {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				body := `{"model":"` + name + `","max_tokens":32,"messages":[{"role":"user","content":"OK"}],` + tc.parameters + `}`
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
				c.Request.Header.Set("Content-Type", "application/json")
				_, err := GetAndValidateClaudeRequest(c)
				common.CleanupBodyStorage(c)
				if tc.field == "" {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, tc.field)
				}
			}
		})
	}
}

func TestChatSamplingFollowsSelectedChannel(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	defer common.CleanupBodyStorage(c)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-5","temperature":1.5,"messages":[{"role":"user","content":"hello"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	req, err := GetAndValidateTextRequest(c, relayconstant.RelayModeChatCompletions)
	require.NoError(t, err)
	require.ErrorContains(t, ValidateChatSampling(relayconstant.RelayModeChatCompletions, constant.ChannelTypeAnthropic, req), "temperature")
}

func TestSamplingValidationBoundaries(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	defer common.CleanupBodyStorage(c)
	c.Request = httptest.NewRequest(http.MethodPost, relayconstant.ClaudeCountTokensPath, strings.NewReader(`{"model":"claude-haiku-5-5","messages":[{"role":"user","content":"hi"}],"temperature":5}`))
	_, err := GetAndValidateClaudeRequest(c)
	require.NoError(t, err)

	chat, _ := gin.CreateTestContext(httptest.NewRecorder())
	defer common.CleanupBodyStorage(chat)
	chat.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-5","messages":[{"role":"user","content":"hi"}],"prompt_cache_key":123}`))
	chat.Request.Header.Set("Content-Type", "application/json")
	_, err = GetAndValidateTextRequest(chat, relayconstant.RelayModeChatCompletions)
	require.ErrorContains(t, err, "prompt_cache_key")
}
