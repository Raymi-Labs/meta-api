package model

import (
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// Owner history, token history and owner exports share this boundary. Copy only
// public fields: relay compatibility and the model name never grant access to
// routing metadata. Keep the legacy empty channel fields on the wire.
func formatUserLogs(logs []*Log, startIdx int) {
	for i, row := range logs {
		content, other := userLogDetails(row)
		*row = Log{
			Id: startIdx + i + 1, UserId: row.UserId, Username: row.Username, CreatedAt: row.CreatedAt,
			Type: row.Type, TokenId: row.TokenId, TokenName: row.TokenName, ModelName: row.ModelName,
			Group: row.Group, Ip: row.Ip, RequestId: row.RequestId, IsStream: row.IsStream, UseTime: row.UseTime,
			Quota: row.Quota, PromptTokens: row.PromptTokens, CompletionTokens: row.CompletionTokens,
			Payer: row.Payer, EnterpriseName: row.EnterpriseName,
			Content: content, Other: common.MapToJsonStr(other),
		}
	}
}

var invoiceRefundNote = regexp.MustCompile(`^发票申请（ID [0-9]+）被驳回，退还手续费 [0-9]+ 额度$`)

func userLogDetails(row *Log) (string, map[string]any) {
	other, _ := common.StrToMap(row.Other)
	switch row.Type {
	case LogTypeError:
		admin, _ := other["admin_info"].(map[string]any)
		diagnostic, _ := admin["error_message"].(string)
		public := userFailureFields(other, diagnostic)
		reason, _ := public["failure_reason"].(string)
		if reason == "" {
			reason = "请求失败，请提供请求 ID 联系管理员排查。"
		}
		return reason, public
	case LogTypeConsume:
		return publicConsumptionNote(row.Content), userBillingFields(row, other)
	case LogTypeRefund:
		// Invoice fee refunds are local account events, not relay task failures.
		if row.ChannelId == 0 && row.ModelName == "" && invoiceRefundNote.MatchString(row.Content) {
			return row.Content, nil
		}
		return "额度已退回", userBillingFields(row, other)
	case LogTypeSystem:
		text := userAccountNote(row)
		text = strings.ReplaceAll(text, "上游明确拒绝了本次请求", "本次请求未通过内容安全检查")
		text = strings.ReplaceAll(text, "次请求被上游策略拒绝", "次请求未通过内容安全检查")
		fields := map[string]any{}
		copyLogObject(fields, other, "pulse_reward", []string{"quota_delta"}, []string{"source_ref", "action"})
		return text, fields
	case LogTypeTopup, LogTypeManage:
		return userAccountNote(row), nil
	default:
		return "", nil
	}
}

func userAccountNote(row *Log) string {
	// A former administrator can still read their own historical audit events.
	if strings.HasPrefix(row.Content, "查看渠道密钥信息") {
		return "查看渠道密钥信息"
	}
	if row.ChannelId != 0 || row.ChannelName != "" {
		return ""
	}
	return redactUserVisibleManageContent(row.Content)
}

// Only complete, known billing fragments can be copied. In particular, image
// dimensions come from request text, not a trusted numeric database column.
var publicUsageFragment = regexp.MustCompile(`^(?:` +
	`大小 (?:auto|[0-9]{1,5}[xX*×][0-9]{1,5})|请求品质 (?:auto|low|medium|high|standard|hd)|生成数量 [0-9]+|` +
	`(?:web_search(?:_preview)?|image_generation|file_search) 调用 [0-9]+ 次，花费 [0-9]+|` +
	`(?:模型价格 [0-9.]+|模型倍率 [0-9.]+，补全倍率 [0-9.]+，音频倍率 [0-9.]+，音频补全倍率 [0-9.]+)，分组倍率 [0-9.]+|` +
	`音频输入按时长计费 [0-9]+ 秒，单价 \$[0-9.]+/小时(?:，分组倍率 [0-9.]+)?|` +
	`时间倍率 [0-9.]+|Violation fee charged)$`)

// Historical consumption text may combine billing notes with arbitrary provider
// diagnostics. Never echo the remainder into JSON, public token history or CSV.
func publicConsumptionNote(content string) string {
	if content == "" {
		return ""
	}
	var notes []string
	for _, part := range strings.Split(content, ", ") {
		if publicUsageFragment.MatchString(part) {
			notes = append(notes, part)
		}
	}
	switch {
	case strings.Contains(content, "超额部分未成功结算"):
		notes = append(notes, "超额部分未成功结算")
	case strings.Contains(content, "返还未成功"):
		notes = append(notes, "差额返还未成功")
	case strings.Contains(content, "无法扣费（可能是上游超时）"):
		notes = append(notes, "未收到计费信息，未扣费")
	case strings.Contains(content, "可计费用量为 0，未扣费"):
		notes = append(notes, "可计费用量为 0，未扣费")
	case strings.Contains(content, "仅按工具调用扣费"):
		notes = append(notes, "仅按工具调用扣费")
	case strings.Contains(content, "按输入音频时长结算"):
		notes = append(notes, "按输入音频时长结算")
	case strings.Contains(content, "每连接结算一次"):
		note := "语音合成累计用量；每连接结算一次"
		if strings.Contains(content, "输入单位为计费字符") {
			note += "；输入单位为计费字符"
		}
		if strings.Contains(content, "任务未完整结束") {
			note += "；任务未完整结束，仅结算已确认用量"
		}
		notes = append(notes, note)
	case strings.Contains(content, "按次计费"):
		notes = append(notes, "按次计费")
	case strings.Contains(content, "上游无计费信息"):
		notes = append(notes, "未收到计费信息")
	}
	return strings.Join(notes, ", ")
}

func copyPublicRequestPath(dst, src map[string]any) {
	if path, ok := src["request_path"].(string); ok && strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") && !strings.ContainsAny(path, "?#") {
		dst["request_path"] = path
	}
}

// Select leaf values as well as keys. A future nested diagnostic must not be
// copied just because it sits inside a public billing snapshot.
func copyLogObject(dst, src map[string]any, key string, numbers, text []string) {
	raw, ok := src[key].(map[string]any)
	if !ok {
		return
	}
	obj := make(map[string]any)
	for _, k := range numbers {
		if n, ok := raw[k].(float64); ok {
			obj[k] = n
		}
	}
	for _, k := range text {
		if s, ok := raw[k].(string); ok {
			obj[k] = s
		}
	}
	if len(obj) > 0 {
		dst[key] = obj
	}
}

func userBillingFields(row *Log, other map[string]any) map[string]any {
	out := make(map[string]any)
	for key, v := range other {
		switch key {
		case "model_ratio", "model_price", "group_ratio", "user_group_ratio", "completion_ratio", "service_tier_multiplier",
			"frt", "first_effective_output_ms", "time_ratio", "cache_tokens", "cache_ratio", "cache_creation_tokens", "cache_creation_ratio",
			"cache_creation_tokens_5m", "cache_creation_ratio_5m", "cache_creation_tokens_1h", "cache_creation_ratio_1h", "cache_creation_tokens_unclassified",
			"audio_input", "audio_output", "text_input", "text_output", "audio_ratio", "audio_completion_ratio", "audio_input_token_count", "audio_input_price",
			"audio_duration_seconds", "audio_duration_price_per_hour", "image_ratio", "image_output", "image_generation_call_count", "image_generation_call_price",
			"web_search_call_count", "web_search_price", "file_search_call_count", "file_search_price", "fee_quota", "base_amount",
			"subscription_id", "subscription_plan_id", "subscription_pre_consumed", "subscription_post_delta", "subscription_consumed", "subscription_total", "subscription_used", "subscription_remain",
			"tiered_fallback_quota", "tiered_quota_before_group", "tiered_quota_after_group", "tiered_cost_usd", "tiered_settled_usd",
			"pre_consumed_quota", "actual_quota", "charged_quota", "wallet_quota_deducted":
			if n, ok := v.(float64); ok {
				out[key] = n
			}
		case "no_discount", "ws", "audio", "audio_input_seperate_price", "audio_duration_billing", "image", "image_generation_call", "web_search", "file_search", "violation_fee", "settle_failed", "tiered_settle_failed":
			if b, ok := v.(bool); ok {
				out[key] = b
			}
		case "billing_mode", "billing_source", "billing_unit", "subscription_plan_title", "time_ratio_rule", "time_ratio_timezone", "time_ratio_matched_at",
			"requested_service_tier", "reasoning_effort", "task_id", "image_generation_call_quality", "image_generation_call_size", "matched_tier", "expr_b64", "deepseek_tool":
			if s, ok := v.(string); ok {
				out[key] = s
			}
		}
	}
	copyPublicRequestPath(out, other)
	copyLogObject(out, other, "tiered_params", []string{"p", "c", "len", "cr", "cc", "cc1h", "img", "img_o", "ai", "ao"}, nil)
	copyLogObject(out, other, "task_billing", []string{"base_cost", "base_quota", "charged_quota", "group_ratio", "time_ratio", "requested_seconds", "input_image_base_usd", "input_video_reserved_quota"}, []string{"kind", "matched_tier"})
	if ss, ok := other["stream_status"].(map[string]any); ok {
		status := map[string]any{}
		if n, ok := ss["error_count"].(float64); ok {
			status["error_count"] = n
		}
		switch ss["status"] {
		case "ok", "error":
			status["status"] = ss["status"]
		}
		switch ss["end_reason"] {
		case "done", "timeout", "client_gone", "scanner_error", "handler_stop", "eof", "panic", "ping_fail":
			status["end_reason"] = ss["end_reason"]
		}
		if len(status) > 0 {
			out["stream_status"] = status
		}
	}
	// Resolve legacy cache semantics before dropping the internal conversion chain.
	if semantic := other["prompt_tokens_semantic"]; semantic == "inclusive" || semantic == "non_cache" {
		out["prompt_tokens_semantic"] = semantic
	} else if other["claude"] == true || other["usage_semantic"] != nil {
		var usage tokenUsageOtherInfo
		if common.UnmarshalJsonStr(row.Other, &usage) == nil {
			out["prompt_tokens_semantic"] = "inclusive"
			if promptTokensExcludeCache(row.PromptTokens, usage.CacheTokens, sumCacheCreationTokens(usage), usage) {
				out["prompt_tokens_semantic"] = "non_cache"
			}
		}
	}
	return out
}
