package openai

import (
	"errors"
	"net/http"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// A scanner timeout is terminal even when only the upstream has opened an SSE
// stream. Keep diagnostic counters out of the successful settlement path.
func streamTimeoutError(c *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage, partialText string) *types.NewAPIError {
	var snapshot dto.Usage
	if usage != nil {
		snapshot = *usage
		// Responses reports input/output_tokens; Chat uses prompt/completion_tokens.
		if snapshot.PromptTokens == 0 {
			snapshot.PromptTokens = snapshot.InputTokens
		}
		if snapshot.CompletionTokens == 0 {
			snapshot.CompletionTokens = snapshot.OutputTokens
		}
		if snapshot.InputTokensDetails != nil {
			snapshot.PromptTokensDetails = snapshot.InputTokensDetails.Clone()
		}
		if snapshot.OutputTokensDetails != nil {
			snapshot.CompletionTokenDetails = *snapshot.OutputTokensDetails
		}
	}
	if snapshot.PromptTokens == 0 && snapshot.CompletionTokens == 0 && snapshot.TotalTokens == 0 && partialText != "" {
		snapshot.CompletionTokens = service.EstimateTokenByModel(info.UpstreamModelName, partialText)
		snapshot.PromptTokens = info.GetEstimatePromptTokens()
		snapshot.InputTokensEstimated = true
	}
	snapshot.TotalTokens = max(snapshot.TotalTokens, snapshot.PromptTokens+snapshot.CompletionTokens)
	snapshot.InterruptedOutput = true
	service.CaptureUnbilledRequestUsage(c, &snapshot)
	const reason = "upstream stream timed out before completion"
	if !info.StreamStatus.HasErrors() {
		info.StreamStatus.RecordError(reason)
	}
	info.StreamStatus.MarkOutcome(relaycommon.ResponseOutcomeFailed)
	return types.NewOpenAIError(errors.New(reason), types.ErrorCodeBadResponseBody, http.StatusGatewayTimeout, types.ErrOptionWithSkipRetry())
}
