package service

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/setting/model_setting"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// ApplyResponsesPromptCacheKey only mutates the outbound copy. In particular,
// a retry on an unlisted channel must see the original client payload.
func ApplyResponsesPromptCacheKey(c *gin.Context, info *relaycommon.RelayInfo, out *dto.OpenAIResponsesRequest) {
	if c == nil || c.Request == nil || c.Request.URL == nil || c.Request.URL.Path != "/v1/responses" ||
		info == nil || info.ChannelMeta == nil || out == nil || info.IsChannelTest ||
		info.RelayMode != relayconstant.RelayModeResponses || info.OriginModelName != out.Model ||
		info.ChannelSetting.PassThroughBodyEnabled || model_setting.GetGlobalSettings().PassThroughRequestEnabled ||
		len(out.PromptCacheKey) != 0 {
		return
	}
	original, ok := info.Request.(*dto.OpenAIResponsesRequest)
	if !ok || original == nil || len(original.PromptCacheKey) != 0 {
		return
	}
	group := info.UsingGroup
	if selected := common.GetContextKeyString(c, constant.ContextKeyAutoGroup); selected != "" {
		group = selected
	}
	if !model.ResponsesPromptCacheKeyEnabled(info.TokenId, info.ChannelId, group, info.OriginModelName) {
		return
	}
	source, seed := responsesCacheSeed(c, original)
	if seed == "" {
		return
	}
	// The selected channel is an eligibility check, not part of the session:
	// a retry between approved siblings should send the same opaque key.
	scope := strings.Join([]string{"responses-cache-v1", strconv.Itoa(info.TokenId), group, info.OriginModelName, source, seed}, "\x00")
	key := common.GenerateHMAC(scope)
	encoded, err := common.Marshal(key)
	if err != nil {
		return
	}
	out.PromptCacheKey = encoded
	info.ResponsesPromptCacheKeySource = source
}

func responsesCacheSeed(c *gin.Context, req *dto.OpenAIResponsesRequest) (string, string) {
	for _, name := range autoFallbackSessionHeaders {
		if id := extractHeaderAffinityValue(c, name); id != "" {
			return "session", id
		}
	}
	conversation := gjson.ParseBytes(req.Conversation)
	if conversation.IsObject() {
		conversation = conversation.Get("id")
	}
	for _, value := range []gjson.Result{conversation, gjson.GetBytes(req.Metadata, "session_id"), gjson.GetBytes(req.Metadata, "conversation_id")} {
		if value.Type == gjson.String && strings.TrimSpace(value.Str) != "" {
			return "session", strings.TrimSpace(value.Str)
		}
	}
	// A linked turn may only carry a delta. Never derive a fresh key from
	// that delta, a tool result, the shared system prompt or a user ID.
	if req.PreviousResponseID != "" {
		return "", ""
	}
	input := gjson.ParseBytes(req.Input)
	var first gjson.Result
	if input.Type == gjson.String {
		first = input
	} else if input.IsArray() {
		input.ForEach(func(_, item gjson.Result) bool {
			switch item.Get("role").String() {
			case "system", "developer":
				return true
			case "user":
				first = item.Get("content")
			}
			return false
		})
	}
	h := newBoundedPrefixHasher()
	hashCanonicalContent(h, first)
	if h.written < minSingleTurnPrefixBytes || h.hasMedia {
		return "", ""
	}
	return "first_user", h.hex24()
}
