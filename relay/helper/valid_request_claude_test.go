package helper

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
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
