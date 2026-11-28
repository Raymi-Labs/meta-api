package common

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/require"
)

func TestDeepSeekEndpointMetadataIncludesNativeFormats(t *testing.T) {
	require.Equal(t, []constant.EndpointType{
		constant.EndpointTypeOpenAI,
		constant.EndpointTypeOpenAIResponse,
		constant.EndpointTypeAnthropic,
	}, GetEndpointTypesByChannelType(constant.ChannelTypeDeepSeek, "deepseek-chat"))
}
