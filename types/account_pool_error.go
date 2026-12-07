package types

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
)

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
	typ, code := "server_error", "api_error"
	msg := e.PrivateAvailabilityMessage()
	if e.IsThinkingSignatureRejection() {
		msg = ThinkingSignatureMessage
		typ, code = "invalid_request_error", "invalid_request_error"
	}
	if msg == "" {
		return e
	}
	if requestID != "" {
		msg = common.MessageWithRequestId(msg, requestID)
	}
	return WithOpenAIError(OpenAIError{Message: msg, Type: typ, Code: code}, e.StatusCode)
}
