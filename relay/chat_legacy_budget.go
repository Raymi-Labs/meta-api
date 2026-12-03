package relay

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/outputbudget"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// ValidateSelectedChatBudget resolves only an ambiguous legacy field. Use the
// distributor's first route before billing and the actual route on every attempt.
func ValidateSelectedChatBudget(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	legacy := outputbudget.LegacyIfForwarded(c)
	if legacy == nil {
		return nil
	}
	settings, _ := common.GetContextKeyType[dto.ChannelSettings](c, constant.ContextKeyChannelSetting)
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled || settings.PassThroughBodyEnabled {
		return legacy
	}
	// Literal overrides replace only their own top-level key. A budget/model
	// override or a conditional operations program can change the effective value.
	for key := range common.GetContextKeyStringMap(c, constant.ContextKeyChannelParamOverride) {
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "max_tokens", "max_completion_tokens", "max_output_tokens", "model", "operations":
			return legacy
		}
	}
	channelType := common.GetContextKeyInt(c, constant.ContextKeyChannelType)
	if channelType == 0 {
		return legacy
	}
	// A separate view lets model mapping run without changing the request or
	// resetting per-attempt diagnostics on the real relay info.
	selected := &relaycommon.RelayInfo{
		OriginModelName: info.OriginModelName,
		RelayMode:       info.RelayMode,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelId:         common.GetContextKeyInt(c, constant.ContextKeyChannelId),
			ChannelType:       channelType,
			ChannelSetting:    settings,
			UpstreamModelName: info.OriginModelName,
		},
	}
	// The bridge uses the same GetMaxTokens precedence as the precharge.
	if shouldUseResponsesBridge(selected) {
		return nil
	}
	if channelType != constant.ChannelTypeOpenAI && channelType != constant.ChannelTypeAzure {
		return legacy
	}
	if err := helper.ModelMappedHelper(c, selected, nil); err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}
	_, base := reasoning.ParseOpenAIReasoningEffortFromModelSuffix(selected.UpstreamModelName)
	if dto.GetOpenAIChatCapabilities(base, "").UseMaxCompletionTokens {
		return nil
	}
	return legacy
}
