package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func ClaudeHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {

	info.InitChannelMeta(c)

	claudeReq, ok := info.Request.(*dto.ClaudeRequest)

	if !ok {
		return types.NewErrorWithStatusCode(fmt.Errorf("invalid request type, expected *dto.ClaudeRequest, got %T", info.Request), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	service.CaptureClaudeRequestSettings(c, claudeReq)

	request, err := common.DeepCopy(claudeReq)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to ClaudeRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)
	if err := info.PrepareTextProtocolPlan(); err != nil {
		return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	passThroughEnabled := model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled
	if info.TextProtocolPlan != nil {
		if err := info.TextProtocolPlan.ValidatePassThrough(passThroughEnabled); err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeConvertRequestFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
	}

	if request.MaxTokens == 0 {
		return types.NewErrorWithStatusCode(errors.New("max_tokens: Field required"), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	if baseModel, effortLevel, ok := reasoning.TrimEffortSuffix(request.Model); ok && effortLevel != "" &&
		(strings.HasPrefix(request.Model, "claude-opus-4-6") || strings.HasPrefix(request.Model, "claude-opus-4-7")) {
		request.Model = baseModel
		request.Thinking = &dto.Thinking{
			Type: "adaptive",
		}
		request.OutputConfig = json.RawMessage(fmt.Sprintf(`{"effort":"%s"}`, effortLevel))
		if strings.HasPrefix(request.Model, "claude-opus-4-7") {
			request.Thinking.Display = "summarized"
			request.Temperature = nil
			request.TopP = nil
			request.TopK = 0
		} else {
			request.TopP = nil
			request.Temperature = common.GetPointer[float64](1.0)
		}
		info.UpstreamModelName = request.Model
	} else if model_setting.GetClaudeSettings().ThinkingAdapterEnabled &&
		strings.HasSuffix(request.Model, "-thinking") {
		if request.Thinking == nil {
			baseModel := strings.TrimSuffix(request.Model, "-thinking")
			if strings.HasPrefix(baseModel, "claude-opus-4-7") {
				request.Thinking = &dto.Thinking{
					Type:    "adaptive",
					Display: "summarized",
				}
				request.OutputConfig = json.RawMessage(`{"effort":"high"}`)
				request.Temperature = nil
				request.TopP = nil
				request.TopK = 0
			} else {
				// 因为BudgetTokens 必须大于1024
				if request.MaxTokens < 1280 {
					request.MaxTokens = 1280
				}

				// BudgetTokens 为 max_tokens 的 80%
				request.Thinking = &dto.Thinking{
					Type: "enabled",
					BudgetTokens: common.GetPointer[int](int(float64(request.MaxTokens) *
						model_setting.GetClaudeSettings().ThinkingAdapterBudgetTokensPercentage)),
				}
				// TODO: 临时处理
				// https://docs.anthropic.com/en/docs/build-with-claude/extended-thinking#important-considerations-when-using-extended-thinking
				request.Temperature = common.GetPointer[float64](1.0)
			}
		}
		if !model_setting.ShouldPreserveThinkingSuffix(info.OriginModelName) {
			request.Model = strings.TrimSuffix(request.Model, "-thinking")
		}
		info.UpstreamModelName = request.Model
	}

	request.Thinking.PreserveBlockBinding(claudeReq.Thinking)

	if info.ChannelSetting.SystemPrompt != "" {
		if request.System == nil {
			request.SetStringSystem(info.ChannelSetting.SystemPrompt)
		} else if info.ChannelSetting.SystemPromptOverride {
			common.SetContextKey(c, constant.ContextKeySystemPromptOverride, true)
			if request.IsStringSystem() {
				existing := strings.TrimSpace(request.GetStringSystem())
				if existing == "" {
					request.SetStringSystem(info.ChannelSetting.SystemPrompt)
				} else {
					request.SetStringSystem(info.ChannelSetting.SystemPrompt + "\n" + existing)
				}
			} else {
				systemContents := request.ParseSystem()
				newSystem := dto.ClaudeMediaMessage{Type: dto.ContentTypeText}
				newSystem.SetText(info.ChannelSetting.SystemPrompt)
				if len(systemContents) == 0 {
					request.System = []dto.ClaudeMediaMessage{newSystem}
				} else {
					request.System = append([]dto.ClaudeMediaMessage{newSystem}, systemContents...)
				}
			}
		}
	}

	if !model_setting.GetGlobalSettings().PassThroughRequestEnabled &&
		!info.ChannelSetting.PassThroughBodyEnabled &&
		shouldUseResponsesBridgeForClaude(info) {
		webSearchRequested := claudeRequestUsesWebSearch(request)
		openAIRequest, convErr := service.ClaudeToOpenAIRequestForProtocol(c, *request, info, "responses")
		if convErr != nil {
			return types.NewError(convErr, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		usage, newApiErr := chatCompletionsViaResponses(c, info, adaptor, openAIRequest)
		if newApiErr != nil {
			if webSearchRequested || !shouldFallbackToNativeChat(c) {
				return newApiErr
			}
		} else {
			service.PostClaudeConsumeQuota(c, info, usage)
			return nil
		}
	}

	var requestBody io.Reader
	var healRequestJSON []byte // 供参数自愈重发使用（透传模式不做自愈，保持 as-is 语义）
	if passThroughEnabled {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		info.UpstreamRequestBodySize = storage.Size()
		requestBody = common.ReaderOnly(storage)
	} else {
		convertedRequest, err := adaptor.ConvertClaudeRequest(c, info, request)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)
		jsonData, err := common.Marshal(convertedRequest)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		// remove disabled fields for Claude API
		jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings, info.ChannelSetting.PassThroughBodyEnabled)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		// apply param override
		if len(info.ParamOverride) > 0 {
			jsonData, err = relaycommon.ApplyParamOverrideWithRelayInfo(jsonData, info)
			if err != nil {
				return newAPIErrorFromParamOverride(err)
			}
		}

		if common.DebugEnabled {
			println("requestBody: ", string(jsonData))
		}
		service.CaptureFinalReasoningAdaptation(c, info, jsonData)
		healRequestJSON = jsonData
		requestBody = bytes.NewBuffer(jsonData)
	}

	// Do not attribute a rejected block to the caller if the gateway may have
	// rewritten the outgoing history (overrides or a local adjustment retry).
	originalHistory := passThroughEnabled || len(info.ParamOverride) == 0
	statusCodeMappingStr := c.GetString("status_code_mapping")
	var httpResp *http.Response
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}

	if resp != nil {
		httpResp = resp.(*http.Response)
		if httpResp.StatusCode != http.StatusOK {
			if healedResp, healed := tryHealClaudeParamError(c, info, adaptor, healRequestJSON, httpResp); healed {
				httpResp = healedResp
				originalHistory = false
			} else if healedResp, healed := tryHealDeepSeekThinkingError(c, info, adaptor, healRequestJSON, httpResp); healed {
				httpResp = healedResp
				originalHistory = false
			} else if healedResp, healed := tryHealClaudeInvalidThinkingSignature(c, info, adaptor, healRequestJSON, httpResp); healed {
				httpResp = healedResp
				originalHistory = false
			}
		}
	}

	var usage any
	for {
		if httpResp != nil {
			info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
			if httpResp.StatusCode != http.StatusOK {
				newAPIError = service.RelayErrorHandler(c.Request.Context(), httpResp, false)
				setClaudeFinalErrorStatus(info, httpResp, newAPIError, statusCodeMappingStr, originalHistory)
				return newAPIError
			}
		}
		usage, newAPIError = adaptor.DoResponse(c, httpResp, info)
		if newAPIError == nil {
			break
		}
		// Never rebuild from the original JSON after a different adjustment.
		if originalHistory && info.StreamStatus != nil && info.StreamStatus.InitialClaudeError != "" {
			if healedResp, healed := tryHealClaudeInvalidThinkingSignature(c, info, adaptor, healRequestJSON, httpResp); healed {
				httpResp, originalHistory = healedResp, false
				continue
			}
		}
		setClaudeFinalErrorStatus(info, httpResp, newAPIError, statusCodeMappingStr, originalHistory)
		return newAPIError
	}

	if cacheErr := service.ValidateClaudeCacheUsage(info, usage.(*dto.Usage)); cacheErr != nil {
		return cacheErr
	}
	service.PostClaudeConsumeQuota(c, info, usage.(*dto.Usage))
	return nil
}

func claudeRequestUsesWebSearch(request *dto.ClaudeRequest) bool {
	if request == nil {
		return false
	}
	_, webSearchTools := dto.ProcessTools(request.GetTools())
	return len(webSearchTools) > 0
}
