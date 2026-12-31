package relay

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestClaudeHelperRejectsMissingMaxTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	info := &relaycommon.RelayInfo{
		RelayFormat:     types.RelayFormatClaude,
		OriginModelName: "claude-sonnet-4-6",
		Request: &dto.ClaudeRequest{
			Model: "claude-sonnet-4-6",
			Messages: []dto.ClaudeMessage{
				{Role: "user", Content: "hi"},
			},
		},
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeAnthropic,
			ApiType:           constant.APITypeAnthropic,
			UpstreamModelName: "claude-sonnet-4-6",
		},
	}

	err := ClaudeHelper(c, info)
	require.NotNil(t, err)
	require.Equal(t, http.StatusBadRequest, err.StatusCode)
	require.Equal(t, types.ErrorCodeInvalidRequest, err.GetErrorCode())
	require.True(t, types.IsSkipRetryError(err))
	require.Equal(t, "invalid_request_error", err.ToClaudeError().Type)
	require.Contains(t, err.ToClaudeError().Message, "max_tokens")
}
