package coze

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCozePollingRetryBudget(t *testing.T) {
	service.InitHttpClient()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3/chat" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"conversation_id":"test","id":"chat"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"status":"in_progress"}}`))
	}))
	defer server.Close()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	stop := relaycommon.StartRetryBudget(c, time.Now().Add(300*time.Millisecond))
	defer stop()
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: server.URL}}
	_, err := (&Adaptor{}).DoRequest(c, info, strings.NewReader("{}"))
	var apiErr *types.NewAPIError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, types.ErrorCodeRetryBudgetExceeded, apiErr.GetErrorCode())
	require.NoError(t, c.Request.Context().Err())
}
