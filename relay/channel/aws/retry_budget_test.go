package aws

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAWSInvokeRetryBudget(t *testing.T) {
	old := common.RelayTimeout
	common.RelayTimeout = 60
	t.Cleanup(func() { common.RelayTimeout = old })
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	stop := relaycommon.StartRetryBudget(c, time.Now().Add(-time.Second))
	defer stop()
	ctx, cancel := newAwsInvokeContext(c)
	defer cancel()
	require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
	require.Equal(t, types.ErrorCodeRetryBudgetExceeded, awsInvokeError(c, "InvokeModel", ctx.Err()).GetErrorCode())
	require.Equal(t, types.ErrorCodeAwsInvokeError, awsInvokeError(c, "InvokeModel", errors.New("unavailable")).GetErrorCode())
	require.NoError(t, c.Request.Context().Err())
}
