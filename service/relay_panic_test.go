package service

import (
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRelayPanicAttributionRequiresLocalCause(t *testing.T) {
	for _, err := range []*types.NewAPIError{
		types.WithOpenAIError(types.OpenAIError{Code: "new_api_panic", Message: model.LocalFailureReason}, 500),
		types.NewErrorWithStatusCode(errors.New(model.LocalFailureReason), types.ErrorCodeRelayPanic, 500),
	} {
		category, _, _ := describeRequestFailure(err, true)
		require.Equal(t, "upstream_error", category)
	}
}

type panickingFunding struct{ TokenFunding }

func (*panickingFunding) PreConsume(int) error { panic("funding unavailable") }

func TestPreConsumePanicRefundsPartialTokenHold(t *testing.T) {
	truncate(t)
	seedUser(t, 985201, 100)
	seedToken(t, 985202, 985201, "panic-token", 100)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	s := &BillingSession{
		relayInfo: &relaycommon.RelayInfo{UserId: 985201, TokenId: 985202, TokenKey: "panic-token", ForcePreConsume: true},
		funding:   &panickingFunding{},
	}
	require.PanicsWithValue(t, "funding unavailable", func() { s.preConsume(c, 10) })
	require.Equal(t, 10, s.tokenConsumed)
	require.True(t, s.refunded)
	require.Eventually(t, func() bool {
		var token model.Token
		return model.DB.First(&token, 985202).Error == nil && token.RemainQuota == 100 && token.UsedQuota == 0
	}, 2*time.Second, 10*time.Millisecond)
}
