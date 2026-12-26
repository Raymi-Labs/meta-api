package model

import "github.com/QuantumNous/new-api/types"

const (
	LocalFailureCategory = "local_error"
	LocalFailureReason   = "错误：服务器内部错误，请联系管理员！"
	LocalFailureHint     = "请稍后重试；仍失败时复制排查信息并联系管理员。"
)

// Rebuild the user view, including rows written before public error filtering.
// Neither failure_reason nor error_code is a trusted provider-free field.
type publicFailureText struct {
	reason, hint string
}

var publicFailureMessages = map[string]publicFailureText{
	LocalFailureCategory:      {LocalFailureReason, LocalFailureHint},
	"rate_limit":              {"请求受到限流或并发限制", "请按 Retry-After 等待，降低并发后重试。"},
	"timeout":                 {"请求处理超时", "请先检查是否已收到结果，避免重复提交。"},
	"stream_interrupted":      {"响应流异常中断", "请保留已收到的内容与请求 ID，避免重复提交。"},
	"unavailable":             {types.ModelUnavailableMessage, "请稍后重试或选择其他可用模型。"},
	"request_failed":          {"请求处理失败", "请提供请求 ID 联系管理员排查。"},
	"invalid_request":         {"请求参数或模型不受支持", "请检查接口路径、模型名称和请求参数。"},
	"model_not_found":         {"未找到模型", "请检查模型名称。"},
	"model_unavailable":       {"当前令牌可用范围内未找到该模型", "请使用同一令牌查询 /v1/models。"},
	"authentication":          {"API 密钥无效、过期或已停用", "请检查所用令牌的状态、有效期和额度。"},
	"permission":              {"当前请求没有访问权限", "请检查令牌的模型、分组和 IP 限制。"},
	"quota":                   {"账户或令牌额度不足", "请检查账户余额、令牌额度及套餐限制。"},
	"context_length":          {"请求上下文超过模型上限", "请缩短历史消息或减少附件后重试。"},
	"request_too_large":       {"请求体超过大小限制", "请减少消息、附件或图片大小后重试。"},
	"unsupported_video":       {"不支持此视频提交格式", "请使用支持视频的模型与接口，检查视频格式。"},
	"unsupported_file":        {"文件数据或格式不受支持", "请检查接口支持的文件类型、file_data 编码与上传方式。"},
	"unsupported_endpoint":    {"当前模型不支持此接口协议", "请核对模型的可用接口。"},
	"empty_response":          {"响应结束但未识别到有效输出", "请稍后重试，如持续出现请提供请求 ID。"},
	"client_canceled":         {"客户端连接中断", "请检查网络连接和客户端超时设置。"},
	"content_policy":          {"请求被内容安全策略拒绝", "请调整请求内容，遵守使用政策。"},
	"conversation_state":      {"对话上下文已失效", "请新建会话并重新发送完整上下文。"},
	"thinking_history":        {"对话历史缺少思考内容", "请完整回传历史思考内容，或新建会话。"},
	"thinking_signature":      {types.ThinkingSignatureMessage, "请勿原样重发同一段历史；如需排查，请提供本站请求 ID。"},
	"output_budget_parameter": {"当前模型不支持 max_tokens 参数", "请改用 max_completion_tokens。"},
	"reasoning_parameter":     {"当前模型不支持此思考强度", "请调整思考强度。"},
	"sampling_parameter":      {"当前模型不支持此采样参数", "请关闭自定义采样参数后重试。"},
}

func userFailureFields(other map[string]any, diagnostic string) map[string]any {
	result := make(map[string]any)
	for _, key := range []string{"status_code", "http_status", "latency_ms", "retry_after_seconds"} {
		if v, ok := other[key].(float64); ok {
			result[key] = v
		}
	}
	copyPublicRequestPath(result, other)
	if other["request_failure"] != true {
		return result
	}
	category, _ := other["failure_category"].(string)
	code, _ := other["error_code"].(string)
	reason, _ := other["failure_reason"].(string)
	msg := types.PrivateAvailabilityMessage(code, reason)
	if msg == "" && diagnostic != "" {
		msg = types.PrivateAvailabilityMessage(code, diagnostic)
	}
	switch {
	case msg != "":
		category = "unavailable"
	case category == "upstream_auth":
		category = "unavailable"
	case category == "upstream_stream_break":
		category = "stream_interrupted"
	case category == "" && code == "model_not_found" && reason == "未找到模型":
		category = "model_not_found"
	}
	display, ok := publicFailureMessages[category]
	if !ok {
		category = "request_failed"
		display = publicFailureMessages[category]
	}
	// Preserve distinct, locally generated advice without copying historical prose.
	switch category {
	case "unavailable":
		if msg != "" {
			display.reason = msg
		} else if reason == types.ModelBusyMessage || reason == "模型服务暂时过载" {
			display.reason = reason
			display.hint = "请先检查已收到的内容，避免重复提交。"
		}
	case "quota":
		switch reason {
		case "其他在途请求暂时占用额度":
			display = publicFailureText{reason, "请等待在途请求结束后重试。"}
		case "本次请求预估费用超过可用额度":
			display = publicFailureText{reason, "请缩短上下文、降低输出上限或补充相应额度。"}
		}
	case "invalid_request":
		if reason == "请求传输中断，服务器未收到完整请求" {
			display = publicFailureText{reason, "请检查网络连接和代理设置，确认请求未被取消后重试。"}
		}
	}
	result["request_failure"] = true
	result["failure_category"], result["error_code"] = category, category
	// Keep the public protocol code without forwarding arbitrary provider codes.
	if category == "thinking_signature" {
		result["error_code"] = "invalid_request_error"
	}
	result["failure_reason"], result["failure_hint"] = display.reason, display.hint
	return result
}
