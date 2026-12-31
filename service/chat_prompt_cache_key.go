package service

import (
	"strings"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/setting/model_setting"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// ApplyChatPromptCacheKey runs on the outbound copy, before either the Chat
// adaptor or the Responses bridge. Never carry generated keys across attempts.
func ApplyChatPromptCacheKey(c *gin.Context, info *relaycommon.RelayInfo, out *dto.GeneralOpenAIRequest) {
	if c == nil || c.Request == nil || c.Request.URL == nil || c.Request.URL.Path != "/v1/chat/completions" ||
		info == nil || info.ChannelMeta == nil || out == nil || info.IsChannelTest ||
		info.RelayMode != relayconstant.RelayModeChatCompletions || info.OriginModelName != out.Model ||
		(info.ChannelType != constant.ChannelTypeOpenAI && info.ChannelType != constant.ChannelTypeAzure) ||
		info.ChannelSetting.PassThroughBodyEnabled || model_setting.GetGlobalSettings().PassThroughRequestEnabled ||
		len(out.PromptCacheKey) != 0 {
		return
	}
	original, ok := info.Request.(*dto.GeneralOpenAIRequest)
	if !ok || original == nil || len(original.PromptCacheKey) != 0 {
		return
	}
	group := promptCacheGroup(c, info)
	if !model.ChatPromptCacheKeyEnabled(info.TokenId, info.ChannelId, group, info.OriginModelName) {
		return
	}
	source, seed := chatCacheSeed(c, original)
	out.PromptCacheKey = generatePromptCacheKey(info, "chat-cache-v1", group, source, seed)
	if len(out.PromptCacheKey) > 0 {
		info.ChatPromptCacheKeySource = source
	}
}

func chatCacheSeed(c *gin.Context, req *dto.GeneralOpenAIRequest) (string, string) {
	if id := promptCacheSession(c, gjson.Result{}, req.Metadata); id != "" {
		return "session", id
	}
	// Reuse the affinity parser and its explicit cache breakpoints. Do not
	// include the stream flag, later turns or tool results in the fingerprint.
	raw := readAffinityBodyBytes(c)
	var messages gjson.Result
	var id string
	// Chat clients also send session hints outside the standard DTO. Read
	// them from the cached request without forwarding extra fields.
	gjson.ParseBytes(raw).ForEach(func(k, value gjson.Result) bool {
		switch k.Str {
		case "messages":
			messages = value
		case "conversation", "session_id", "conversation_id":
			if k.Str == "conversation" && value.IsObject() {
				value = value.Get("id")
			}
			if value.Type == gjson.String {
				id = strings.TrimSpace(value.Str)
			}
		}
		return id == ""
	})
	if id != "" {
		return "session", id
	}
	if !messages.IsArray() {
		return "", ""
	}
	// Fix the size of the hashed window. Changing the suffix of the *same*
	// message must be as stable as appending an entire turn.
	h := newBoundedPrefixHasher()
	h.remaining = minCachedSystemPrefixBytes
	hashLeadingSystemItems(h, messages)
	if h.hasMedia {
		return "", ""
	}
	if h.written >= minCachedSystemPrefixBytes {
		return "system_prefix", h.hex24()
	}
	// Keep a short leading instruction in the digest, but do not let it
	// qualify a short user message for a cache key.
	before := h.written
	h.remaining = minCachedSystemPrefixBytes
	messages.ForEach(func(_, item gjson.Result) bool {
		switch strings.ToLower(strings.TrimSpace(item.Get("role").String())) {
		case "system", "developer":
			return true
		case "user":
			hashSystemContent(h, item.Get("content"))
		}
		return false
	})
	if h.written-before < minCachedSystemPrefixBytes || h.hasMedia {
		return "", ""
	}
	return "first_user", h.hex24()
}
