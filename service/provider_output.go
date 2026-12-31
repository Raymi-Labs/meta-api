package service

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Only opt in independently identified providers. Protocol bridges may use a
// different vendor for the last hop than the one selected by the client.
func UseProviderOutputPolicy(info *relaycommon.RelayInfo) bool {
	if info == nil || info.ChannelMeta == nil {
		return false
	}
	if info.ChannelType == constant.ChannelTypeCodex || info.ChannelType == constant.ChannelTypeAnthropic {
		return false
	}
	if info.RelayFormat == types.RelayFormatClaude || info.GetFinalRequestRelayFormat() == types.RelayFormatClaude {
		return false
	}
	if common.PreserveModelOutput(info.OriginModelName) || common.PreserveModelOutput(info.UpstreamModelName) {
		return false
	}
	if info.RelayFormat == types.RelayFormatGemini {
		return true
	}
	switch info.ChannelType {
	case constant.ChannelTypeXai, constant.ChannelTypeDeepSeek, constant.ChannelTypeGemini, constant.ChannelTypeAli, constant.ChannelTypeMoonshot, constant.ChannelTypeMiniMax, constant.ChannelTypeZhipu, constant.ChannelTypeZhipu_v4, constant.ChannelTypeVolcEngine, constant.ChannelTypeBaidu, constant.ChannelTypeBaiduV2, constant.ChannelTypeTencent:
		return true
	}
	return common.HasProviderOutputPolicy(info.OriginModelName) || common.HasProviderOutputPolicy(info.UpstreamModelName)
}

// Only inspect protocol fields. User text, tool input and generated content are opaque.
func ProviderFailure(data []byte) bool {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' {
		return false
	}
	// Avoid allocating a string for large audio / image success payloads.
	if !bytes.Contains(data, []byte("error")) && !bytes.Contains(data, []byte("failed")) && !bytes.Contains(data, []byte("\\u")) {
		return false
	}
	root := gjson.ParseBytes(data)
	if !root.IsObject() {
		return false
	}
	kind := root.Get("type").String()
	if kind == "error" || kind == "upstream_error" || strings.HasSuffix(kind, ".failed") || root.Get("status").String() == "failed" {
		return true
	}
	for _, path := range []string{"error", "response.error", "response.status_details.error", "status_details.error"} {
		e := root.Get(path)
		if e.Type != gjson.Null && e.Type != gjson.False && e.Raw != `""` && e.Raw != "{}" && e.Raw != "[]" {
			return true
		}
	}
	return false
}

func PublicProviderFailure(info *relaycommon.RelayInfo, data []byte) []byte {
	code, status := http.StatusBadGateway, "UNAVAILABLE"
	switch gjson.GetBytes(data, "error.code").String() {
	case "429", "rate_limit_exceeded":
		code, status = http.StatusTooManyRequests, "RESOURCE_EXHAUSTED"
	case "408", "504", "request_timeout":
		code, status = http.StatusGatewayTimeout, "DEADLINE_EXCEEDED"
	}
	public := types.WithOpenAIError(types.OpenAIError{}, code).ForProviderClient(info.RequestId).ToOpenAIError()
	var detail any = public
	if info.RelayFormat == types.RelayFormatGemini {
		detail = gin.H{"code": code, "status": status, "message": public.Message}
	}
	body, err := common.Marshal(gin.H{"error": detail})
	if err != nil {
		return []byte(`{"error":{"message":"Request failed","code":"api_error"}}`)
	}
	return body
}

// Project only the bytes sent to the caller. Keep the original response,
// decoded usage and handler result for settlement and retry decisions.
func CopyProviderJSON(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response, data []byte) {
	if UseProviderOutputPolicy(info) {
		if ProviderFailure(data) {
			data = PublicProviderFailure(info, data)
		}
		if resp != nil {
			resp = &http.Response{StatusCode: resp.StatusCode, Header: http.Header{"Content-Type": {"application/json"}}}
		}
	}
	IOCopyBytesGracefully(c, resp, data)
}

func ClientRelayError(info *relaycommon.RelayInfo, e *types.NewAPIError, requestID string) *types.NewAPIError {
	if info != nil && info.RelayMode == relayconstant.RelayModeClaudeCountTokens {
		// Keep the native status contract, but never disclose provider error text.
		if public := e.ForProviderClient(requestID); public != e {
			return types.WithClaudeError(types.ClaudeError{
				Type: types.ClaudeErrorTypeForStatus(e.StatusCode), Message: public.Error(),
			}, e.StatusCode)
		}
	}
	if UseProviderOutputPolicy(info) || (info != nil && info.RelayFormat == types.RelayFormatAliTTS) {
		return e.ForProviderClient(requestID)
	}
	return e.ForClient(requestID)
}
