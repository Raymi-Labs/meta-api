package types

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

const RateLimitMessage = "请求过于频繁，请稍后重试。"
const ModelBusyMessage = "模型服务暂时繁忙，请稍后重试。"

// IsAccountPoolUnavailable recognizes provider error fields, never model output.
// Do not infer account availability from HTTP status or generic quota messages.
func (e *NewAPIError) IsAccountPoolUnavailable() bool {
	return e.PrivateAvailabilityMessage() == ModelBusyMessage
}

// IsAccountPoolErrorCode also recognizes historical codes in user-visible logs.
func IsAccountPoolErrorCode(code string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "account_pool_exhausted", "no_available_accounts", "no_available_account":
		return true
	}
	return false
}

func isAccountPoolMessage(message string) bool {
	m := strings.TrimSpace(strings.ToLower(message))
	for _, phrase := range []string{"no available accounts", "no available account", "无可用账号", "没有可用账号", "暂无可用账号", "无可用账户", "没有可用账户", "暂无可用账户", "账号池已耗尽", "账号池耗尽"} {
		rest, ok := strings.CutPrefix(m, phrase)
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		if rest == "" || strings.HasPrefix(rest, "for this request") || strings.HasPrefix(rest, "in group ") || strings.HasPrefix(rest, "(request id:") {
			return true
		}
		// A following noun (e.g. "account balance" or "账户余额") is a different error.
		if strings.IndexAny(rest, ":.,;!：。，；！") == 0 {
			return true
		}
	}
	return false
}

// ForClient is a last-mile projection. Logging, retry and billing keep the original.
func (e *NewAPIError) ForClient(requestID string) *NewAPIError {
	// DeepSeek tool routing may reject a request before RelayInfo exists.
	return e.forClient(requestID, e != nil && e.GetErrorCode() == "deepseek_tool_channel_required")
}

// ForProviderClient also filters provider details on explicitly opted-in paths.
func (e *NewAPIError) ForProviderClient(requestID string) *NewAPIError {
	return e.forClient(requestID, true)
}

func (e *NewAPIError) forClient(requestID string, protect bool) *NewAPIError {
	if e == nil {
		return nil
	}
	typ, code := "server_error", "api_error"
	msg := e.PrivateAvailabilityMessage()
	if e.IsThinkingSignatureRejection() {
		msg = ThinkingSignatureMessage
		typ, code = "invalid_request_error", "invalid_request_error"
	}
	if msg == "" {
		if !protect || !e.needsPublicError() {
			return e
		}
		// Never copy a provider's message, code, param or metadata into the wire error.
		switch {
		case IsContentSafetyPolicyCode(string(e.GetErrorCode())) || IsContentSafetyPolicyCode(e.ToOpenAIError().Type):
			msg, typ, code = "本站警告，请求未通过内容安全检查，请调整内容后再试。", "invalid_request_error", "content_policy"
		case e.StatusCode == http.StatusTooManyRequests || e.GetErrorCode() == "rate_limit_exceeded":
			msg, typ, code = RateLimitMessage, "rate_limit_error", "rate_limit_exceeded"
		case e.StatusCode == http.StatusGatewayTimeout || e.StatusCode == http.StatusRequestTimeout:
			msg, code = "请求处理超时，请先检查是否已收到结果。", "request_timeout"
		case e.GetErrorCode() == "deepseek_tool_channel_required":
			msg, typ, code = "当前模型不支持此网页工具。", "invalid_request_error", "unsupported_tool"
		case e.StatusCode == http.StatusRequestEntityTooLarge:
			msg, typ, code = "请求体过大，请减少消息或附件大小。", "invalid_request_error", "request_body_too_large"
		case e.GetErrorCode() == ErrorCodeEmptyResponse:
			msg, code = "未收到有效输出，请稍后重试。", "empty_response"
		case e.GetErrorCode() == "upstream_stream_break":
			msg, code = "响应中断，请检查已收到的内容。", "stream_interrupted"
		case e.GetErrorCode() == "context_length_exceeded":
			msg, typ, code = "请求内容过长，请缩短上下文。", "invalid_request_error", "context_length_exceeded"
		case e.StatusCode == http.StatusBadRequest || e.StatusCode == http.StatusUnprocessableEntity:
			msg, typ, code = "请求未能处理，请检查模型和请求参数。", "invalid_request_error", "invalid_request_error"
		case e.StatusCode == http.StatusServiceUnavailable || e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden:
			msg = ModelUnavailableMessage
		default:
			msg = "请求处理失败，请凭请求 ID 联系支持。"
		}
	}
	if requestID != "" {
		msg = common.MessageWithRequestId(msg, requestID)
	}
	return WithOpenAIError(OpenAIError{Message: msg, Type: typ, Code: code}, e.StatusCode)
}

// Native protocol errors can also arrive in a successful HTTP stream, with no
// upstream status. Keep locally validated request and quota errors actionable.
func (e *NewAPIError) needsPublicError() bool {
	if e.UpstreamStatusCode != 0 || e.GetErrorType() != ErrorTypeNewAPIError || IsChannelError(e) {
		return true
	}
	switch e.GetErrorCode() {
	case ErrorCodeGetChannelFailed, ErrorCodeDoRequestFailed, ErrorCodeReadResponseBodyFailed,
		ErrorCodeBadResponseStatusCode, ErrorCodeBadResponse, ErrorCodeBadResponseBody,
		ErrorCodeEmptyResponse, ErrorCodeAwsInvokeError, ErrorCodeClaudeRefusal, "upstream_stream_break", "deepseek_tool_channel_required":
		return true
	}
	text := strings.ToLower(e.Error() + " " + string(e.GetErrorCode()))
	return strings.Contains(text, "upstream") || strings.Contains(text, "上游")
}
