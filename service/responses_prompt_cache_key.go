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
	group := promptCacheGroup(c, info)
	if !model.ResponsesPromptCacheKeyEnabled(info.TokenId, info.ChannelId, group, info.OriginModelName) {
		return
	}
	source, seed := responsesCacheSeed(c, original)
	out.PromptCacheKey = generatePromptCacheKey(info, "responses-cache-v1", group, source, seed)
	if len(out.PromptCacheKey) > 0 {
		info.ResponsesPromptCacheKeySource = source
	}
}

func promptCacheGroup(c *gin.Context, info *relaycommon.RelayInfo) string {
	group := info.UsingGroup
	if selected := common.GetContextKeyString(c, constant.ContextKeyAutoGroup); selected != "" {
		group = selected
	}
	return group
}

func generatePromptCacheKey(info *relaycommon.RelayInfo, domain, group, source, seed string) []byte {
	if seed == "" {
		return nil
	}
	// The selected channel is an eligibility check, not part of the session:
	// a retry between approved siblings should send the same opaque key.
	scope := strings.Join([]string{domain, strconv.Itoa(info.TokenId), group, info.OriginModelName, source, seed}, "\x00")
	encoded, err := common.Marshal(common.GenerateHMAC(scope))
	if err != nil {
		return nil
	}
	return encoded
}

func promptCacheSession(c *gin.Context, conversation gjson.Result, metadata []byte) string {
	for _, name := range autoFallbackSessionHeaders {
		if id := extractHeaderAffinityValue(c, name); id != "" {
			return id
		}
	}
	if conversation.IsObject() {
		conversation = conversation.Get("id")
	}
	for _, value := range []gjson.Result{conversation, gjson.GetBytes(metadata, "session_id"), gjson.GetBytes(metadata, "conversation_id")} {
		if value.Type == gjson.String && strings.TrimSpace(value.Str) != "" {
			return strings.TrimSpace(value.Str)
		}
	}
	return ""
}

func responsesCacheSeed(c *gin.Context, req *dto.OpenAIResponsesRequest) (string, string) {
	if id := promptCacheSession(c, gjson.ParseBytes(req.Conversation), req.Metadata); id != "" {
		return "session", id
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
