package relay

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// ClaudeCountTokensHelper sends only the native, non-generating request.
// In particular, never call DoResponse, a generation bridge or a billing helper.
func ClaudeCountTokensHelper(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	info.InitChannelMeta(c)
	request, ok := info.Request.(*dto.ClaudeRequest)
	if !ok || info.RelayMode != relayconstant.RelayModeClaudeCountTokens ||
		info.RelayFormat != types.RelayFormatClaude || info.IsStream || !service.SupportsClaudeTokenCounting(info.ChannelType) {
		return types.NewErrorWithStatusCode(errors.New("unsupported token counting request"), types.ErrorCodeInvalidRequest, http.StatusBadRequest)
	}
	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(errors.New("unsupported token counting adapter"), types.ErrorCodeInvalidApiType)
	}
	adaptor.Init(info)
	body, apiErr := claudeCountTokensBody(c, info, *request)
	if apiErr != nil {
		return apiErr
	}
	info.UpstreamRequestBodySize = int64(len(body))
	resp, err := channel.DoApiRequest(adaptor, c, info, bytes.NewBuffer(body))
	if err != nil {
		var typed *types.NewAPIError
		if errors.As(err, &typed) {
			return typed
		}
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	}
	return writeClaudeTokenCount(c, resp)
}

func claudeCountTokensBody(c *gin.Context, info *relaycommon.RelayInfo, request dto.ClaudeRequest) ([]byte, *types.NewAPIError) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeReadRequestBodyFailed)
	}
	raw, err := storage.Bytes()
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeReadRequestBodyFailed)
	}
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled {
		return raw, nil
	}
	if err := helper.ModelMappedHelper(c, info, &request); err != nil {
		return nil, types.NewError(err, types.ErrorCodeChannelModelMappedError)
	}

	// Preserve original tool schemas, large integer arguments and beta fields.
	// Each candidate starts from the client's body, never a previous mapping.
	body, err := relaycommon.RemoveDisabledFields(raw, info.ChannelOtherSettings, false)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed)
	}
	if info.IsModelMapped {
		body, err = sjson.SetBytes(body, "model", request.Model)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed)
		}
	}
	if applyClaudeSystemPrompt(c, info, &request) {
		system, err := common.Marshal(request.System)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed)
		}
		body, err = sjson.SetRawBytes(body, "system", system)
		if err != nil {
			return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed)
		}
	}
	if len(info.ParamOverride) > 0 {
		body, err = relaycommon.ApplyParamOverrideWithRelayInfo(body, info)
		if err != nil {
			return nil, newAPIErrorFromParamOverride(err)
		}
	}
	// Generation defaults may also be injected by a channel override.
	for _, field := range []string{"stream", "max_tokens"} {
		if gjson.GetBytes(body, field).Exists() {
			body, err = sjson.DeleteBytes(body, field)
			if err != nil {
				return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed)
			}
		}
	}
	return body, nil
}

func writeClaudeTokenCount(c *gin.Context, resp *http.Response) *types.NewAPIError {
	const limit = 64 << 10
	badResponse := func() *types.NewAPIError {
		return types.NewErrorWithStatusCode(errors.New("invalid Messages token count response"), types.ErrorCodeBadResponseBody, http.StatusBadGateway)
	}
	defer service.CloseResponseBodyGracefully(resp)
	if resp.StatusCode != http.StatusOK && (resp.StatusCode < http.StatusBadRequest || resp.StatusCode > 599) {
		return badResponse()
	}
	if strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		return badResponse()
	}
	// A count is a small JSON object. Never buffer an unexpected completion.
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit {
		return badResponse()
	}
	if resp.StatusCode >= http.StatusBadRequest {
		bounded := *resp
		bounded.Body = io.NopCloser(bytes.NewReader(raw))
		return service.RelayErrorHandler(c.Request.Context(), &bounded, false)
	}
	var count struct {
		InputTokens *int64 `json:"input_tokens"`
	}
	if common.Unmarshal(raw, &count) != nil || count.InputTokens == nil || *count.InputTokens < 0 ||
		!gjson.GetBytes(raw, "input_tokens").Exists() || service.ProviderFailure(raw) || gjson.GetBytes(raw, "type").Str == "message" {
		return badResponse()
	}
	c.JSON(http.StatusOK, count)
	return nil
}
