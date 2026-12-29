package service

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	maxAffinityPrefixHashBytes = 8192
	minSingleTurnPrefixBytes   = 64
)

var (
	affinityBlockedHeaders = map[string]struct{}{
		"authorization":       {},
		"proxy-authorization": {},
		"x-api-key":           {},
		"x-goog-api-key":      {},
		"cookie":              {},
		"set-cookie":          {},
	}

	autoFallbackSessionHeaders = []string{
		"X-Claude-Code-Session-Id",
		"Session_id",
		"X-Session-Id",
		"Session-Id",
		"Conversation_id",
		"X-Conversation-Id",
	}

	envDetailsTagPattern = regexp.MustCompile(`(?s)<environment_details>.*?</environment_details>`)
)

func extractHeaderAffinityValue(c *gin.Context, headerName string) string {
	if c == nil || c.Request == nil {
		return ""
	}
	headerName = strings.TrimSpace(headerName)
	if headerName == "" {
		return ""
	}
	if _, blocked := affinityBlockedHeaders[strings.ToLower(headerName)]; blocked {
		return ""
	}
	return strings.TrimSpace(c.Request.Header.Get(headerName))
}

func affinityIdentityScope(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if tokenID := c.GetInt(string(constant.ContextKeyTokenId)); tokenID > 0 {
		return "t:" + strconv.Itoa(tokenID)
	}
	if userID := c.GetInt(string(constant.ContextKeyUserId)); userID > 0 {
		return "u:" + strconv.Itoa(userID)
	}
	return ""
}

func isResponsesAffinityPath(path string) bool {
	return path == "/v1/responses" || path == "/v1/responses/compact"
}

func isAutoSessionFallbackPath(path string) bool {
	switch path {
	case "/v1/messages", "/v1/chat/completions", "/pg/chat/completions":
		return true
	}
	if strings.HasPrefix(path, "/v1beta/models/") || strings.HasPrefix(path, "/v1/models/") {
		return strings.HasSuffix(path, ":generateContent") || strings.HasSuffix(path, ":streamGenerateContent")
	}
	return isResponsesAffinityPath(path)
}

var sessionBodyFields = []string{
	"prompt_cache_key", "conversation.id", "conversation", "metadata.session_id",
	"metadata.conversation_id", "metadata.user_id", "cachedContent",
}

// A compact request may carry the same ID in a different field. Keep the
// identity and value in the digest, independent of the source's spelling.
func scopedSessionValue(c *gin.Context, value string) string {
	scope := affinityIdentityScope(c)
	if scope == "" || value == "" {
		return ""
	}
	return "sid:" + common.GenerateHMAC(scope+"\x00"+value)
}

func readAffinityBodyBytes(c *gin.Context) []byte {
	if c == nil || c.Request == nil || c.Request.Body == nil {
		return nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil
	}
	body, err := storage.Bytes()
	if err != nil || len(body) == 0 {
		return nil
	}
	return body
}

type boundedPrefixHasher struct {
	h         hash.Hash
	written   int
	remaining int
	hasMedia  bool
}

func newBoundedPrefixHasher() *boundedPrefixHasher {
	return &boundedPrefixHasher{
		h:         sha256.New(),
		remaining: maxAffinityPrefixHashBytes,
	}
}

func (b *boundedPrefixHasher) writeField(kind, value string) {
	value = strings.TrimSpace(value)
	if value == "" || b.remaining <= 0 {
		return
	}
	if kind != "text" {
		b.hasMedia = true
	}
	if len(value) > b.remaining {
		value = value[:b.remaining]
	}
	_, _ = b.h.Write([]byte(kind))
	_, _ = b.h.Write([]byte{':'})
	_, _ = b.h.Write([]byte(value))
	_, _ = b.h.Write([]byte{'\n'})
	b.written += len(value)
	b.remaining -= len(value)
}

func (b *boundedPrefixHasher) hasContent() bool {
	return b.written > 0
}

func (b *boundedPrefixHasher) hex24() string {
	sum := b.h.Sum(nil)
	return hex.EncodeToString(sum)[:24]
}

func canonicalizePromptText(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(trimmed, "<environment_details>") {
		return strings.TrimSpace(envDetailsTagPattern.ReplaceAllString(trimmed, ""))
	}
	return trimmed
}

func hashCanonicalContent(h *boundedPrefixHasher, content gjson.Result) {
	hashContentAtDepth(h, content, 0)
}

func hashContentAtDepth(h *boundedPrefixHasher, content gjson.Result, depth int) {
	// Avoid repeatedly scanning unbounded nested tool results on the routing path.
	if depth >= 8 || !content.Exists() || content.Type == gjson.Null {
		return
	}
	if content.Type == gjson.String {
		h.writeField("text", canonicalizePromptText(content.String()))
		return
	}
	if !content.IsArray() {
		return
	}
	content.ForEach(func(_, part gjson.Result) bool {
		if h.remaining <= 0 {
			return false
		}
		if part.Type == gjson.String {
			h.writeField("text", canonicalizePromptText(part.String()))
			return true
		}
		partType := strings.ToLower(strings.TrimSpace(part.Get("type").String()))
		switch partType {
		case "", "text", "input_text", "output_text":
			h.writeField("text", canonicalizePromptText(part.Get("text").String()))
		case "image_url":
			url := strings.TrimSpace(part.Get("image_url.url").String())
			if url == "" {
				url = strings.TrimSpace(part.Get("image_url").String())
			}
			h.writeField("img", truncatePrefixSample(url, 256))
		case "input_image":
			url := strings.TrimSpace(part.Get("image_url").String())
			if url == "" {
				url = strings.TrimSpace(part.Get("file_id").String())
			}
			h.writeField("img", truncatePrefixSample(url, 256))
		case "image":
			mediaType := strings.TrimSpace(part.Get("source.media_type").String())
			data := strings.TrimSpace(part.Get("source.data").String())
			if data == "" {
				data = strings.TrimSpace(part.Get("source.url").String())
			}
			h.writeField("img", mediaType+"|"+truncatePrefixSample(data, 256))
		case "document", "file", "input_file":
			id := strings.TrimSpace(part.Get("file_id").String())
			if id == "" {
				id = strings.TrimSpace(part.Get("filename").String())
			}
			if id == "" {
				id = strings.TrimSpace(part.Get("source.data").String())
			}
			if id == "" {
				id = strings.TrimSpace(part.Get("file_data").String())
			}
			h.writeField("file", truncatePrefixSample(id, 256))
		case "tool_result":
			h.writeField("tool_result", strings.TrimSpace(part.Get("tool_use_id").String()))
			hashContentAtDepth(h, part.Get("content"), depth+1)
		default:
			if text := part.Get("text").String(); strings.TrimSpace(text) != "" {
				h.writeField(partType, canonicalizePromptText(text))
			} else if contentField := part.Get("content"); contentField.Exists() {
				hashContentAtDepth(h, contentField, depth+1)
			}
		}
		return true
	})
}

func hashGeminiParts(h *boundedPrefixHasher, parts gjson.Result) {
	if !parts.Exists() || !parts.IsArray() {
		return
	}
	parts.ForEach(func(_, part gjson.Result) bool {
		if h.remaining <= 0 {
			return false
		}
		if text := part.Get("text"); text.Exists() && text.Type == gjson.String {
			h.writeField("text", canonicalizePromptText(text.String()))
		}
		if uri := strings.TrimSpace(part.Get("fileData.fileUri").String()); uri != "" {
			h.writeField("file", truncatePrefixSample(uri, 256))
		}
		if inline := part.Get("inlineData"); inline.Exists() {
			mime := strings.TrimSpace(inline.Get("mimeType").String())
			data := strings.TrimSpace(inline.Get("data").String())
			if mime != "" || data != "" {
				h.writeField("inline", mime+"|"+truncatePrefixSample(data, 256))
			}
		}
		return true
	})
}

func truncatePrefixSample(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	// Encoded media often begins with the same header.
	return s[:maxLen/2] + ":" + strconv.Itoa(len(s)) + ":" + s[len(s)-maxLen/2:]
}

func hasNonEmptyJSONField(body []byte, path string) bool {
	res := gjson.GetBytes(body, path)
	if !res.Exists() || res.Type == gjson.Null {
		return false
	}
	switch res.Type {
	case gjson.String:
		return strings.TrimSpace(res.String()) != ""
	case gjson.JSON:
		if res.IsArray() {
			hasElem := false
			res.ForEach(func(_, _ gjson.Result) bool {
				hasElem = true
				return false
			})
			return hasElem
		}
		return strings.TrimSpace(res.Raw) != "{}" && strings.TrimSpace(res.Raw) != ""
	default:
		return true
	}
}

// extractPromptPrefixFingerprint computes a deterministic, token/user-scoped
// fingerprint of the conversation's opening user turn (ignoring mutable
// cache_control annotations and dynamic system prompts). Different concurrent
// conversations of the same user hash to distinct keys, while turn 1..N of the
// same conversation share the same fingerprint.
//
// Tiny single-turn probes (e.g. a lone "OK"/"hi" with no system/instructions/
// tools/media) are intentionally skipped: they are far below upstream prompt
// cache thresholds and would otherwise collide unrelated short requests.
func extractPromptPrefixFingerprint(c *gin.Context) string {
	return promptPrefixFingerprint(affinityIdentityScope(c), readAffinityBodyBytes(c))
}

func promptPrefixFingerprint(scope string, body []byte) string {
	if scope == "" {
		return ""
	}
	if len(body) == 0 {
		return ""
	}

	// Gemini explicit context caching binds strictly to the upstream channel that created it.
	if cachedContent := gjson.GetBytes(body, "cachedContent"); cachedContent.Exists() && cachedContent.Type == gjson.String {
		if val := strings.TrimSpace(cachedContent.String()); val != "" {
			sum := sha256.Sum256([]byte(val))
			return "gcache:" + scope + ":" + hex.EncodeToString(sum[:])[:24]
		}
	}

	h := newBoundedPrefixHasher()
	multiTurn := false
	hasContext := hasNonEmptyJSONField(body, "system") ||
		hasNonEmptyJSONField(body, "systemInstruction") ||
		hasNonEmptyJSONField(body, "instructions") ||
		hasNonEmptyJSONField(body, "tools")

	// 1. OpenAI Chat Completions & Anthropic Messages (`messages` array)
	if messages := gjson.GetBytes(body, "messages"); messages.Exists() && messages.IsArray() {
		var firstMsg gjson.Result
		var firstUser gjson.Result
		msgCount := 0
		messages.ForEach(func(_, msg gjson.Result) bool {
			msgCount++
			if !firstMsg.Exists() {
				firstMsg = msg
			}
			role := strings.ToLower(strings.TrimSpace(msg.Get("role").String()))
			if role == "system" || role == "developer" {
				hasContext = true
			}
			if !firstUser.Exists() && role == "user" {
				firstUser = msg
			}
			if msgCount >= 2 && firstUser.Exists() {
				return false
			}
			return true
		})
		if msgCount >= 2 {
			multiTurn = true
		}
		if firstUser.Exists() {
			hashCanonicalContent(h, firstUser.Get("content"))
		}
		if !h.hasContent() && firstMsg.Exists() {
			hashCanonicalContent(h, firstMsg.Get("content"))
		}
		if !h.hasContent() {
			if sys := gjson.GetBytes(body, "system"); sys.Exists() {
				hashCanonicalContent(h, sys)
			}
		}
	}

	// 2. OpenAI Responses (`input` string or item array)
	if !h.hasContent() {
		if input := gjson.GetBytes(body, "input"); input.Exists() && input.Type != gjson.Null {
			switch {
			case input.Type == gjson.String:
				h.writeField("text", canonicalizePromptText(input.String()))
			case input.IsArray():
				var firstItem gjson.Result
				var firstUser gjson.Result
				itemCount := 0
				input.ForEach(func(_, item gjson.Result) bool {
					itemCount++
					if !firstItem.Exists() {
						firstItem = item
					}
					role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))
					if role == "system" || role == "developer" {
						hasContext = true
					}
					if !firstUser.Exists() && role == "user" {
						firstUser = item
					}
					if itemCount >= 2 && firstUser.Exists() {
						return false
					}
					return true
				})
				if itemCount >= 2 {
					multiTurn = true
				}
				target := firstUser
				if !target.Exists() {
					target = firstItem
				}
				if target.Exists() {
					if content := target.Get("content"); content.Exists() {
						hashCanonicalContent(h, content)
					} else if text := target.Get("text"); text.Exists() && text.Type == gjson.String {
						h.writeField("text", canonicalizePromptText(text.String()))
					}
				}
			}
			if !h.hasContent() {
				if inst := gjson.GetBytes(body, "instructions"); inst.Exists() && inst.Type == gjson.String {
					h.writeField("text", canonicalizePromptText(inst.String()))
				}
			}
		}
	}

	// 3. Gemini (`contents` array)
	if !h.hasContent() {
		if contents := gjson.GetBytes(body, "contents"); contents.Exists() && contents.IsArray() {
			var firstItem gjson.Result
			var firstUser gjson.Result
			contentCount := 0
			contents.ForEach(func(_, item gjson.Result) bool {
				contentCount++
				if !firstItem.Exists() {
					firstItem = item
				}
				role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))
				if !firstUser.Exists() && (role == "" || role == "user") {
					firstUser = item
				}
				if contentCount >= 2 && firstUser.Exists() {
					return false
				}
				return true
			})
			if contentCount >= 2 {
				multiTurn = true
			}
			target := firstUser
			if !target.Exists() {
				target = firstItem
			}
			if target.Exists() {
				hashGeminiParts(h, target.Get("parts"))
			}
		}
	}

	if !h.hasContent() {
		return ""
	}
	if !multiTurn && !hasContext && !h.hasMedia && h.written < minSingleTurnPrefixBytes {
		return ""
	}
	return "pfx:" + scope + ":" + h.hex24()
}

func extractMetadataUserIDValue(res gjson.Result) string {
	if !res.Exists() {
		return ""
	}
	switch res.Type {
	case gjson.String, gjson.Number:
		return strings.TrimSpace(res.String())
	case gjson.JSON:
		// Support structured metadata.user_id objects carrying session_id
		// while rejecting empty/unrelated objects like {}.
		if sid := res.Get("session_id"); sid.Exists() && sid.Type == gjson.String {
			return strings.TrimSpace(sid.String())
		}
	}
	return ""
}

func extractAutoSessionFallback(c *gin.Context, readBody func() []byte) (string, operation_setting.ChannelAffinityKeySource) {
	// 1. Standard client session headers (Claude Code, Codex, generic clients).
	for _, headerName := range autoFallbackSessionHeaders {
		if val := extractHeaderAffinityValue(c, headerName); val != "" {
			return val, operation_setting.ChannelAffinityKeySource{Type: "header", Key: headerName}
		}
	}

	// 2. Standard session identifiers in JSON body.
	body := readBody()
	if len(body) > 0 {
		for _, fieldPath := range sessionBodyFields {
			res := gjson.GetBytes(body, fieldPath)
			if !res.Exists() {
				continue
			}
			var val string
			if fieldPath == "metadata.user_id" {
				val = extractMetadataUserIDValue(res)
			} else if res.Type == gjson.String || res.Type == gjson.Number {
				val = strings.TrimSpace(res.String())
			}
			if val != "" {
				return val, operation_setting.ChannelAffinityKeySource{Type: "gjson", Path: fieldPath}
			}
		}
	}

	return "", operation_setting.ChannelAffinityKeySource{}
}
