package types

import (
	"regexp"
	"strings"
)

const ModelUnavailableMessage = "当前模型服务暂不可用"

// Match a routing diagnostic, not arbitrary occurrences of 'channel' in an error
// (e.g. a rejected audio parameter). Upstream gateways use model_not_found for
// both this failure and genuine unknown models, including inside HTTP 200 SSE.
const (
	routeGroupCN  = `(?:获取|獲取|当前|當前)?(?:分组|分組)\s+.+?\s+下(?:对于|對於)?模型\s+.+?\s+`
	noChannelCN   = `(?:[暂暫]?[无無]|[没沒]有)可用(?:渠道|管道)`
	routeLookupCN = `的?可用(?:渠道|管道)(?:不存在|失败|失敗)`
	noChannelEN   = `no available channels?`
	routeBoundary = `(?:$|\s*[:：,，.;。；!(（])`
)

var routeUnavailableMessage = regexp.MustCompile(`(?i)^(?:status_code=\d{3},\s*)?(?:` +
	routeGroupCN + `(?:` + routeLookupCN + `|` + noChannelCN + `)` + routeBoundary + `|` +
	`(?:` + noChannelEN + `|failed to get available channel)\s+(?:for|in|under) (?:the |this )?(?:model|group|request)\b|` +
	`(?:` + noChannelEN + `|` + noChannelCN + `)` + routeBoundary + `|当前速度档位暂无可用渠道` + routeBoundary + `)`)

// PrivateAvailabilityMessage returns the replacement only for recognized errors.
// It is shared by client writers and user-log projections, never by routing.
func PrivateAvailabilityMessage(code, message string) string {
	if IsAccountPoolErrorCode(code) || isAccountPoolMessage(message) {
		return ModelBusyMessage
	}
	switch strings.ToLower(strings.TrimSpace(code)) {
	case string(ErrorCodeNoAvailableChannel), "no_available_channels":
		return ModelUnavailableMessage
	}
	if routeUnavailableMessage.MatchString(strings.TrimSpace(message)) {
		return ModelUnavailableMessage
	}
	return ""
}

// TypedOrPrivate distinguishes an upstream error object from an empty placeholder.
// Some gateways omit 'type' even on explicit route errors in HTTP 200 bodies.
func (e *OpenAIError) TypedOrPrivate() bool {
	if e == nil {
		return false
	}
	if e.Type != "" {
		return true
	}
	code, _ := e.Code.(string)
	return PrivateAvailabilityMessage(code, e.Message) != ""
}

func (e *NewAPIError) PrivateAvailabilityMessage() string {
	if e == nil {
		return ""
	}
	if msg := PrivateAvailabilityMessage(string(e.GetErrorCode()), e.Error()); msg != "" {
		return msg
	}
	switch upstream := e.RelayError.(type) {
	case OpenAIError:
		return PrivateAvailabilityMessage(upstream.Type, upstream.Message)
	case ClaudeError:
		return PrivateAvailabilityMessage(upstream.Type, upstream.Message)
	}
	return ""
}
