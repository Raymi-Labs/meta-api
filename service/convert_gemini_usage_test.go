package service

import (
	"testing"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/require"
)

func TestResponseOpenAI2GeminiPreservesCachedTokens(t *testing.T) {
	response := &dto.OpenAITextResponse{Usage: dto.Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120}}
	response.PromptTokensDetails.CachedTokens = 60

	converted := ResponseOpenAI2Gemini(response, nil)
	require.Equal(t, 100, converted.UsageMetadata.PromptTokenCount)
	require.Equal(t, 60, converted.UsageMetadata.CachedContentTokenCount)
}

func TestStreamResponseOpenAI2GeminiKeepsUsageOnlyChunk(t *testing.T) {
	usage := &dto.Usage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120}
	usage.PromptTokensDetails.CachedTokens = 60
	response := &dto.ChatCompletionsStreamResponse{Usage: usage}
	info := &relaycommon.RelayInfo{}

	converted := StreamResponseOpenAI2Gemini(response, info)
	require.NotNil(t, converted)
	require.Empty(t, converted.Candidates)
	require.Equal(t, 60, converted.UsageMetadata.CachedContentTokenCount)
	require.Equal(t, 120, converted.UsageMetadata.TotalTokenCount)
}
