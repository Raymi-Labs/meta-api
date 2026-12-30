package service

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const (
	ContentLogProtocolOpenAIChat        = "openai_chat"
	ContentLogProtocolOpenAICompletions = "openai_completions"
	ContentLogProtocolClaudeMessages    = "claude_messages"
	ContentLogProtocolOpenAIResponses   = "openai_responses"
	ContentLogProtocolGemini            = "gemini"

	contentLogPreviewMaxRunes   = 400
	contentLogMaxToolCalls      = 32
	contentLogMaxToolArgRunes   = 1024
	contentLogMaxToolNames      = 64
	contentLogMaxSystemShareDiv = 4
	contentLogMaxSystemCap      = 4096
	contentLogMaxSingleMsgFloor = 256
)

// Keep only a possible incomplete URI header between deltas, never its body.
var dataURIHeader = regexp.MustCompile("(?i)data:([a-z0-9.+_/-]*)(?:;[a-z0-9.+_=-]+)*;base64,")
var dataURIHeaderTail = regexp.MustCompile("(?i)(?:d|da|dat|data|data:[a-z0-9.+_/;=-]{0,256})$")

type ContentExtractOptions struct {
	MaxChars            int // 0 keeps all readable text within the transport safeguards.
	IncludeSystemPrompt bool
	IncludeReasoning    bool
}

type ExtractedToolCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

type ExtractedMessage struct {
	Role      string              `json:"role"`
	Content   string              `json:"content,omitempty"`
	Reasoning string              `json:"reasoning,omitempty"`
	ToolCalls []ExtractedToolCall `json:"tool_calls,omitempty"`
	ToolName  string              `json:"tool_name,omitempty"`
	Truncated bool                `json:"truncated,omitempty"`
}

type ExtractedRequestContent struct {
	System       string             `json:"system,omitempty"`
	Messages     []ExtractedMessage `json:"messages,omitempty"`
	ToolNames    []string           `json:"tool_names,omitempty"`
	MediaSummary map[string]int     `json:"media_summary,omitempty"`
	Truncated    bool               `json:"truncated,omitempty"`
}

type ExtractedResponseContent struct {
	Text         string              `json:"text,omitempty"`
	Reasoning    string              `json:"reasoning,omitempty"`
	ToolCalls    []ExtractedToolCall `json:"tool_calls,omitempty"`
	FinishReason string              `json:"finish_reason,omitempty"`
	ErrorMessage string              `json:"error_message,omitempty"`
	MediaSummary map[string]int      `json:"media_summary,omitempty"`
	Truncated    bool                `json:"truncated,omitempty"`
}

// ExtractRequestContent parses a client request payload across OpenAI Chat,
// OpenAI Completions, Claude Messages, OpenAI Responses, and Gemini
// GenerateContent into a compact, readable structure with base64 media stripped.
func ExtractRequestContent(protocol string, body []byte, opts ContentExtractOptions) (ExtractedRequestContent, string, int) {
	result := ExtractedRequestContent{}
	if len(body) == 0 {
		return result, "", 0
	}
	var root map[string]any
	if err := common.Unmarshal(body, &root); err != nil || root == nil {
		return result, "", 0
	}

	media := make(map[string]int)
	toolSet := make(map[string]struct{})
	var systemParts []string
	var messages []ExtractedMessage

	switch protocol {
	case ContentLogProtocolClaudeMessages:
		extractClaudeRequest(root, opts, &systemParts, &messages, toolSet, media)
	case ContentLogProtocolOpenAIResponses:
		extractResponsesRequest(root, opts, &systemParts, &messages, toolSet, media)
	case ContentLogProtocolGemini:
		extractGeminiRequest(root, opts, &systemParts, &messages, toolSet, media)
	case ContentLogProtocolOpenAICompletions:
		extractOpenAICompletionsRequest(root, &messages, media)
	default:
		extractOpenAIChatRequest(root, opts, &systemParts, &messages, toolSet, media)
	}

	totalMessages := len(messages)
	systemText := strings.TrimSpace(strings.Join(systemParts, "\n\n"))
	if !opts.IncludeSystemPrompt {
		systemText = ""
	}

	preview := buildRequestPreview(messages, systemText)
	trimmedSystem, trimmedMessages, truncated := applyRequestCharBudget(systemText, messages, opts.MaxChars)
	result.System = trimmedSystem
	result.Messages = trimmedMessages
	result.Truncated = truncated

	if len(toolSet) > 0 {
		names := make([]string, 0, len(toolSet))
		for name := range toolSet {
			names = append(names, name)
		}
		sort.Strings(names)
		if len(names) > contentLogMaxToolNames {
			names = names[:contentLogMaxToolNames]
		}
		result.ToolNames = names
	}
	if len(media) > 0 {
		result.MediaSummary = media
	}

	return result, preview, totalMessages
}

func extractOpenAIChatRequest(root map[string]any, opts ContentExtractOptions, systemParts *[]string, messages *[]ExtractedMessage, toolSet map[string]struct{}, media map[string]int) {
	if rawTools, ok := root["tools"].([]any); ok {
		for _, item := range rawTools {
			toolMap, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if fn, ok := toolMap["function"].(map[string]any); ok {
				if name := strings.TrimSpace(asString(fn["name"])); name != "" {
					toolSet[name] = struct{}{}
					continue
				}
			}
			if name := strings.TrimSpace(asString(toolMap["name"])); name != "" {
				toolSet[name] = struct{}{}
			} else if kind := strings.TrimSpace(asString(toolMap["type"])); kind != "" && kind != "function" {
				toolSet[kind] = struct{}{}
			}
		}
	}
	if rawFns, ok := root["functions"].([]any); ok {
		for _, item := range rawFns {
			if fnMap, ok := item.(map[string]any); ok {
				if name := strings.TrimSpace(asString(fnMap["name"])); name != "" {
					toolSet[name] = struct{}{}
				}
			}
		}
	}

	rawMsgs, ok := root["messages"].([]any)
	if !ok {
		return
	}
	for _, raw := range rawMsgs {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(asString(entry["role"])))
		if role == "" {
			role = "unknown"
		}
		text := extractGenericContentValue(entry["content"], media)
		if role == "assistant" && !opts.IncludeReasoning {
			text = withoutTaggedThinking(text)
		}
		reasoning := ""
		if opts.IncludeReasoning {
			reasoning = firstNonEmptyContent(
				sanitizeInlineDataURIs(asString(entry["reasoning_content"]), media),
				sanitizeInlineDataURIs(asString(entry["reasoning"]), media),
			)
		}
		if role == "system" || role == "developer" {
			if opts.IncludeSystemPrompt && text != "" {
				*systemParts = append(*systemParts, text)
			}
			continue
		}

		msg := ExtractedMessage{
			Role:      role,
			Content:   text,
			Reasoning: reasoning,
			ToolName:  strings.TrimSpace(asString(entry["name"])),
		}
		if rawCalls, ok := entry["tool_calls"].([]any); ok {
			msg.ToolCalls = extractOpenAIToolCalls(rawCalls, media)
		} else if fnCall, ok := entry["function_call"].(map[string]any); ok {
			name := strings.TrimSpace(asString(fnCall["name"]))
			args := sanitizeInlineDataURIs(asString(fnCall["arguments"]), media)
			if name != "" || args != "" {
				msg.ToolCalls = []ExtractedToolCall{{Name: name, Arguments: truncateRunesWithEllipsis(args, contentLogMaxToolArgRunes)}}
			}
		}
		if msg.Content != "" || msg.Reasoning != "" || len(msg.ToolCalls) > 0 {
			*messages = append(*messages, msg)
		}
	}
}

func extractOpenAICompletionsRequest(root map[string]any, messages *[]ExtractedMessage, media map[string]int) {
	switch prompt := root["prompt"].(type) {
	case string:
		text := strings.TrimSpace(sanitizeInlineDataURIs(prompt, media))
		if text != "" {
			*messages = append(*messages, ExtractedMessage{Role: "user", Content: text})
		}
	case []any:
		parts := make([]string, 0, len(prompt))
		for _, item := range prompt {
			if s, ok := item.(string); ok {
				s = strings.TrimSpace(sanitizeInlineDataURIs(s, media))
				if s != "" {
					parts = append(parts, s)
				}
			}
		}
		if len(parts) > 0 {
			*messages = append(*messages, ExtractedMessage{Role: "user", Content: strings.Join(parts, "\n")})
		}
	}
}

func extractClaudeRequest(root map[string]any, opts ContentExtractOptions, systemParts *[]string, messages *[]ExtractedMessage, toolSet map[string]struct{}, media map[string]int) {
	if opts.IncludeSystemPrompt {
		if sysText := extractClaudeBlocksText(root["system"], media, nil, nil, false); sysText != "" {
			*systemParts = append(*systemParts, sysText)
		}
	}
	if rawTools, ok := root["tools"].([]any); ok {
		for _, raw := range rawTools {
			if toolMap, ok := raw.(map[string]any); ok {
				name := firstNonEmptyContent(strings.TrimSpace(asString(toolMap["name"])), strings.TrimSpace(asString(toolMap["type"])))
				if name != "" {
					toolSet[name] = struct{}{}
				}
			}
		}
	}
	rawMsgs, ok := root["messages"].([]any)
	if !ok {
		return
	}
	for _, raw := range rawMsgs {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(asString(entry["role"])))
		if role == "" {
			role = "unknown"
		}
		var reasoningParts []string
		var toolCalls []ExtractedToolCall
		text := extractClaudeBlocksText(entry["content"], media, &reasoningParts, &toolCalls, opts.IncludeReasoning)
		msg := ExtractedMessage{
			Role:      role,
			Content:   text,
			Reasoning: strings.TrimSpace(strings.Join(reasoningParts, "\n")),
			ToolCalls: toolCalls,
		}
		if msg.Content != "" || msg.Reasoning != "" || len(msg.ToolCalls) > 0 {
			*messages = append(*messages, msg)
		}
	}
}

func extractClaudeBlocksText(value any, media map[string]int, reasoningOut *[]string, toolCallsOut *[]ExtractedToolCall, includeReasoning bool) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(sanitizeInlineDataURIs(typed, media))
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			block, ok := item.(map[string]any)
			if !ok {
				continue
			}
			blockType := strings.ToLower(strings.TrimSpace(asString(block["type"])))
			switch blockType {
			case "", "text":
				if txt := strings.TrimSpace(sanitizeInlineDataURIs(asString(block["text"]), media)); txt != "" {
					parts = append(parts, txt)
				}
			case "thinking":
				if includeReasoning && reasoningOut != nil {
					if thinking := strings.TrimSpace(sanitizeInlineDataURIs(asString(block["thinking"]), media)); thinking != "" {
						*reasoningOut = append(*reasoningOut, thinking)
					}
				}
			case "redacted_thinking":
				// Ignore opaque redacted signatures.
			case "image":
				media["image"]++
				parts = append(parts, "[image omitted]")
			case "document":
				media["document"]++
				parts = append(parts, "[document omitted]")
			case "tool_use":
				if toolCallsOut != nil && len(*toolCallsOut) < contentLogMaxToolCalls {
					name := strings.TrimSpace(asString(block["name"]))
					args := compactMarshalValue(block["input"], media, contentLogMaxToolArgRunes)
					*toolCallsOut = append(*toolCallsOut, ExtractedToolCall{Name: name, Arguments: args})
				}
			case "tool_result":
				nested := extractClaudeBlocksText(block["content"], media, nil, nil, false)
				if nested != "" {
					parts = append(parts, "[tool_result] "+nested)
				} else {
					parts = append(parts, "[tool_result]")
				}
			default:
				if txt := strings.TrimSpace(sanitizeInlineDataURIs(asString(block["text"]), media)); txt != "" {
					parts = append(parts, txt)
				}
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	default:
		return ""
	}
}

func extractResponsesRequest(root map[string]any, opts ContentExtractOptions, systemParts *[]string, messages *[]ExtractedMessage, toolSet map[string]struct{}, media map[string]int) {
	if opts.IncludeSystemPrompt {
		if inst := strings.TrimSpace(sanitizeInlineDataURIs(asString(root["instructions"]), media)); inst != "" {
			*systemParts = append(*systemParts, inst)
		}
	}
	if rawTools, ok := root["tools"].([]any); ok {
		for _, raw := range rawTools {
			toolMap, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			name := firstNonEmptyContent(strings.TrimSpace(asString(toolMap["name"])), strings.TrimSpace(asString(toolMap["type"])))
			if name != "" {
				toolSet[name] = struct{}{}
			}
		}
	}

	switch input := root["input"].(type) {
	case string:
		text := strings.TrimSpace(sanitizeInlineDataURIs(input, media))
		if text != "" {
			*messages = append(*messages, ExtractedMessage{Role: "user", Content: text})
		}
	case []any:
		for _, raw := range input {
			if s, ok := raw.(string); ok {
				text := strings.TrimSpace(sanitizeInlineDataURIs(s, media))
				if text != "" {
					*messages = append(*messages, ExtractedMessage{Role: "user", Content: text})
				}
				continue
			}
			item, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			itemType := strings.ToLower(strings.TrimSpace(asString(item["type"])))
			switch itemType {
			case "function_call", "custom_tool_call":
				name := strings.TrimSpace(asString(item["name"]))
				args := firstNonEmptyContent(
					sanitizeInlineDataURIs(asString(item["arguments"]), media),
					sanitizeInlineDataURIs(asString(item["input"]), media),
				)
				*messages = append(*messages, ExtractedMessage{
					Role:      "assistant",
					ToolCalls: []ExtractedToolCall{{Name: name, Arguments: truncateRunesWithEllipsis(args, contentLogMaxToolArgRunes)}},
				})
			case "function_call_output", "custom_tool_call_output":
				outText := extractGenericContentValue(item["output"], media)
				if outText != "" {
					*messages = append(*messages, ExtractedMessage{
						Role:     "tool",
						Content:  outText,
						ToolName: strings.TrimSpace(asString(item["name"])),
					})
				}
			case "reasoning":
				if opts.IncludeReasoning {
					summary := extractResponsesReasoningText(item, media)
					if summary != "" {
						*messages = append(*messages, ExtractedMessage{Role: "assistant", Reasoning: summary})
					}
				}
			default:
				role := strings.ToLower(strings.TrimSpace(asString(item["role"])))
				if role == "" {
					role = "user"
				}
				text := extractGenericContentValue(item["content"], media)
				if text == "" {
					text = strings.TrimSpace(sanitizeInlineDataURIs(asString(item["text"]), media))
				}
				if role == "system" || role == "developer" {
					if opts.IncludeSystemPrompt && text != "" {
						*systemParts = append(*systemParts, text)
					}
					continue
				}
				if text != "" {
					*messages = append(*messages, ExtractedMessage{Role: role, Content: text})
				}
			}
		}
	}
}

func extractResponsesReasoningText(item map[string]any, media map[string]int) string {
	var parts []string
	if summaryList, ok := item["summary"].([]any); ok {
		for _, raw := range summaryList {
			if m, ok := raw.(map[string]any); ok {
				if txt := strings.TrimSpace(sanitizeInlineDataURIs(asString(m["text"]), media)); txt != "" {
					parts = append(parts, txt)
				}
			}
		}
	}
	if contentList, ok := item["content"].([]any); ok {
		for _, raw := range contentList {
			if m, ok := raw.(map[string]any); ok {
				if txt := strings.TrimSpace(sanitizeInlineDataURIs(asString(m["text"]), media)); txt != "" {
					parts = append(parts, txt)
				}
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func extractGeminiRequest(root map[string]any, opts ContentExtractOptions, systemParts *[]string, messages *[]ExtractedMessage, toolSet map[string]struct{}, media map[string]int) {
	if opts.IncludeSystemPrompt {
		for _, key := range []string{"systemInstruction", "system_instruction"} {
			if sysObj, ok := root[key].(map[string]any); ok {
				text, _, _ := extractGeminiParts(sysObj["parts"], media, false)
				if text != "" {
					*systemParts = append(*systemParts, text)
				}
			}
		}
	}
	if rawTools, ok := root["tools"].([]any); ok {
		for _, raw := range rawTools {
			toolMap, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			for _, key := range []string{"functionDeclarations", "function_declarations"} {
				if decls, ok := toolMap[key].([]any); ok {
					for _, d := range decls {
						if dm, ok := d.(map[string]any); ok {
							if name := strings.TrimSpace(asString(dm["name"])); name != "" {
								toolSet[name] = struct{}{}
							}
						}
					}
				}
			}
			for k := range toolMap {
				if k != "functionDeclarations" && k != "function_declarations" {
					toolSet[k] = struct{}{}
				}
			}
		}
	}

	rawContents, ok := root["contents"].([]any)
	if !ok {
		return
	}
	for _, raw := range rawContents {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(asString(entry["role"])))
		switch role {
		case "", "user":
			role = "user"
		case "model":
			role = "assistant"
		}
		text, reasoning, toolCalls := extractGeminiParts(entry["parts"], media, opts.IncludeReasoning)
		if text != "" || reasoning != "" || len(toolCalls) > 0 {
			*messages = append(*messages, ExtractedMessage{
				Role:      role,
				Content:   text,
				Reasoning: reasoning,
				ToolCalls: toolCalls,
			})
		}
	}
}

func extractGeminiParts(rawParts any, media map[string]int, includeReasoning bool) (string, string, []ExtractedToolCall) {
	list, ok := rawParts.([]any)
	if !ok {
		return "", "", nil
	}
	var textParts []string
	var reasoningParts []string
	var toolCalls []ExtractedToolCall
	for _, item := range list {
		part, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if txt := asString(part["text"]); txt != "" {
			cleaned := sanitizeInlineDataURIs(txt, media)
			if isBoolTrue(part["thought"]) {
				if includeReasoning {
					reasoningParts = append(reasoningParts, cleaned)
				}
			} else {
				textParts = append(textParts, cleaned)
			}
		}
		for _, inlineKey := range []string{"inlineData", "inline_data"} {
			if inlineObj, ok := part[inlineKey].(map[string]any); ok {
				mimeType := firstNonEmptyContent(asString(inlineObj["mimeType"]), asString(inlineObj["mime_type"]))
				kind := mediaKindFromMime(mimeType)
				media[kind]++
				textParts = append(textParts, "["+kind+" omitted]")
			}
		}
		for _, fileKey := range []string{"fileData", "file_data"} {
			if fileObj, ok := part[fileKey].(map[string]any); ok {
				mimeType := firstNonEmptyContent(asString(fileObj["mimeType"]), asString(fileObj["mime_type"]))
				kind := mediaKindFromMime(mimeType)
				media[kind]++
				textParts = append(textParts, "["+kind+"_uri]")
			}
		}
		for _, fnKey := range []string{"functionCall", "function_call"} {
			if fnObj, ok := part[fnKey].(map[string]any); ok && len(toolCalls) < contentLogMaxToolCalls {
				name := strings.TrimSpace(asString(fnObj["name"]))
				args := compactMarshalValue(fnObj["args"], media, contentLogMaxToolArgRunes)
				toolCalls = append(toolCalls, ExtractedToolCall{Name: name, Arguments: args})
			}
		}
		for _, respKey := range []string{"functionResponse", "function_response"} {
			if respObj, ok := part[respKey].(map[string]any); ok {
				name := strings.TrimSpace(asString(respObj["name"]))
				respText := compactMarshalValue(respObj["response"], media, contentLogMaxToolArgRunes)
				if name != "" {
					textParts = append(textParts, "[tool_result:"+name+"] "+respText)
				} else if respText != "" {
					textParts = append(textParts, "[tool_result] "+respText)
				}
			}
		}
	}
	return strings.TrimSpace(strings.Join(textParts, "\n")), strings.TrimSpace(strings.Join(reasoningParts, "\n")), toolCalls
}

func extractGenericContentValue(value any, media map[string]int) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(sanitizeInlineDataURIs(typed, media))
	case []any:
		parts := make([]string, 0, len(typed))
		for _, raw := range typed {
			if s, ok := raw.(string); ok {
				if cleaned := strings.TrimSpace(sanitizeInlineDataURIs(s, media)); cleaned != "" {
					parts = append(parts, cleaned)
				}
				continue
			}
			entry, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			partType := strings.ToLower(strings.TrimSpace(asString(entry["type"])))
			switch partType {
			case "", "text", "input_text", "output_text":
				if txt := strings.TrimSpace(sanitizeInlineDataURIs(asString(entry["text"]), media)); txt != "" {
					parts = append(parts, txt)
				}
			case "image_url", "input_image", "image":
				media["image"]++
				parts = append(parts, "[image omitted]")
			case "input_audio", "audio":
				media["audio"]++
				parts = append(parts, "[audio omitted]")
			case "video_url", "input_video", "video":
				media["video"]++
				parts = append(parts, "[video omitted]")
			case "file", "input_file", "document":
				media["file"]++
				filename := ""
				if fileObj, ok := entry["file"].(map[string]any); ok {
					filename = strings.TrimSpace(asString(fileObj["filename"]))
				} else {
					filename = strings.TrimSpace(asString(entry["filename"]))
				}
				if filename != "" {
					parts = append(parts, "[file:"+truncateRunesWithEllipsis(filename, 64)+"]")
				} else {
					parts = append(parts, "[file omitted]")
				}
			default:
				if txt := strings.TrimSpace(sanitizeInlineDataURIs(asString(entry["text"]), media)); txt != "" {
					parts = append(parts, txt)
				}
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	case map[string]any:
		if txt := strings.TrimSpace(sanitizeInlineDataURIs(asString(typed["text"]), media)); txt != "" {
			return txt
		}
		return compactMarshalValue(typed, media, contentLogMaxToolArgRunes)
	default:
		return ""
	}
}

func extractOpenAIToolCalls(rawCalls []any, media map[string]int) []ExtractedToolCall {
	out := make([]ExtractedToolCall, 0, min(len(rawCalls), contentLogMaxToolCalls))
	for _, raw := range rawCalls {
		if len(out) >= contentLogMaxToolCalls {
			break
		}
		callMap, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(asString(callMap["name"]))
		args := asString(callMap["arguments"])
		if fn, ok := callMap["function"].(map[string]any); ok {
			if name == "" {
				name = strings.TrimSpace(asString(fn["name"]))
			}
			if args == "" {
				args = asString(fn["arguments"])
			}
		}
		args = sanitizeInlineDataURIs(args, media)
		if name != "" || args != "" {
			out = append(out, ExtractedToolCall{
				Name:      name,
				Arguments: truncateRunesWithEllipsis(args, contentLogMaxToolArgRunes),
			})
		}
	}
	return out
}

type contentMediaFilter struct {
	pending   string
	inPayload bool
}

func isBase64Byte(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' ||
		b == '+' || b == '/' || b == '=' || b == '_' || b == '-' || b == '\r' || b == '\n'
}

// Filter each logical text/argument field independently. A media payload can
// span many frames and must not use up the answer's character budget.
func (f *contentMediaFilter) clean(text string, media map[string]int, final bool) string {
	if f.pending != "" {
		text = f.pending + text
		f.pending = ""
	}
	var out strings.Builder
	for len(text) > 0 {
		if f.inPayload {
			i := 0
			for i < len(text) && isBase64Byte(text[i]) {
				i++
			}
			if i == len(text) {
				break
			}
			f.inPayload = false
			text = text[i:]
		}
		match := dataURIHeader.FindStringSubmatchIndex(text)
		if match == nil {
			if !final {
				tail := text[max(0, len(text)-261):]
				if suffix := dataURIHeaderTail.FindStringIndex(tail); suffix != nil {
					f.pending = strings.Clone(tail[suffix[0]:])
					text = text[:len(text)-len(f.pending)]
				}
			}
			if out.Len() == 0 {
				return text
			}
			out.WriteString(text)
			break
		}
		out.WriteString(text[:match[0]])
		kind := mediaKindFromMime(text[match[2]:match[3]])
		if media != nil {
			media[kind]++
		}
		out.WriteString("[" + kind + " omitted]")
		text = text[match[1]:]
		f.inPayload = true
	}
	return out.String()
}

func sanitizeInlineDataURIs(text string, media map[string]int) string {
	var filter contentMediaFilter
	return filter.clean(text, media, true)
}

// Assistant history can contain tags from a previous converted response.
// Do not apply this rule to user text or system instructions.
func withoutTaggedThinking(text string) string {
	if !strings.Contains(text, "<think>") {
		return text
	}
	var result strings.Builder
	for {
		visible, rest, found := strings.Cut(text, "<think>")
		result.WriteString(visible)
		if !found {
			break
		}
		_, after, closed := strings.Cut(rest, "</think>")
		if !closed {
			break
		}
		text = after
	}
	return strings.TrimSpace(result.String())
}

func mediaKindFromMime(mimeType string) string {
	lower := strings.ToLower(strings.TrimSpace(mimeType))
	switch {
	case strings.HasPrefix(lower, "image/"):
		return "image"
	case strings.HasPrefix(lower, "audio/"):
		return "audio"
	case strings.HasPrefix(lower, "video/"):
		return "video"
	case lower == "application/pdf":
		return "document"
	case lower != "":
		return "file"
	default:
		return "media"
	}
}

func compactMarshalValue(v any, media map[string]int, maxRunes int) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return truncateRunesWithEllipsis(sanitizeInlineDataURIs(s, media), maxRunes)
	}
	raw, err := common.Marshal(v)
	if err != nil {
		return ""
	}
	cleaned := sanitizeInlineDataURIs(string(raw), media)
	return truncateRunesWithEllipsis(cleaned, maxRunes)
}

func messageRuneCost(m ExtractedMessage) int {
	cost := utf8.RuneCountInString(m.Content) + utf8.RuneCountInString(m.Reasoning)
	for _, tc := range m.ToolCalls {
		cost += utf8.RuneCountInString(tc.Name) + utf8.RuneCountInString(tc.Arguments)
	}
	return cost
}

func truncateMessageToBudget(m ExtractedMessage, budget int) (ExtractedMessage, bool) {
	if budget <= 0 {
		budget = contentLogMaxSingleMsgFloor
	}
	if messageRuneCost(m) <= budget {
		return m, false
	}
	out := m
	out.Truncated = true
	remaining := budget

	if out.Content != "" {
		contentRunes := utf8.RuneCountInString(out.Content)
		if contentRunes > remaining {
			out.Content = truncateRunesWithEllipsis(out.Content, remaining)
			remaining = 0
		} else {
			remaining -= contentRunes
		}
	}
	if out.Reasoning != "" {
		if remaining <= 0 {
			out.Reasoning = ""
		} else if utf8.RuneCountInString(out.Reasoning) > remaining {
			out.Reasoning = truncateRunesWithEllipsis(out.Reasoning, remaining)
			remaining = 0
		} else {
			remaining -= utf8.RuneCountInString(out.Reasoning)
		}
	}
	if len(out.ToolCalls) > 0 {
		if remaining <= 0 {
			// Keep tool names for tagging signal even when arguments are dropped.
			kept := make([]ExtractedToolCall, 0, len(out.ToolCalls))
			for _, tc := range out.ToolCalls {
				kept = append(kept, ExtractedToolCall{Name: tc.Name})
			}
			out.ToolCalls = kept
		} else {
			kept := make([]ExtractedToolCall, 0, len(out.ToolCalls))
			for _, tc := range out.ToolCalls {
				argRunes := utf8.RuneCountInString(tc.Arguments)
				if argRunes > remaining {
					tc.Arguments = truncateRunesWithEllipsis(tc.Arguments, remaining)
					remaining = 0
				} else {
					remaining -= argRunes
				}
				kept = append(kept, tc)
			}
			out.ToolCalls = kept
		}
	}
	return out, true
}

// applyRequestCharBudget preserves the system prompt (bounded), the first user
// turn (if space permits), and the newest conversation turns so user-tagging
// pipelines always see the active intent even on very long multi-turn histories.
func applyRequestCharBudget(system string, messages []ExtractedMessage, maxChars int) (string, []ExtractedMessage, bool) {
	if maxChars == 0 {
		return system, messages, false
	}
	if maxChars < 0 {
		maxChars = operation_setting.ContentLogDefaultCharsLimit
	}
	truncated := false
	remaining := maxChars

	if system != "" {
		sysCap := min(maxChars/contentLogMaxSystemShareDiv, contentLogMaxSystemCap)
		if sysCap < contentLogMaxSingleMsgFloor {
			sysCap = contentLogMaxSingleMsgFloor
		}
		if utf8.RuneCountInString(system) > sysCap {
			system = truncateRunesWithEllipsis(system, sysCap)
			truncated = true
		}
		remaining -= utf8.RuneCountInString(system)
		if remaining < contentLogMaxSingleMsgFloor {
			remaining = contentLogMaxSingleMsgFloor
		}
	}

	if len(messages) == 0 {
		return system, nil, truncated
	}

	totalCost := 0
	for _, m := range messages {
		totalCost += messageRuneCost(m)
	}
	if totalCost <= remaining {
		return system, messages, truncated
	}

	// Keep newest messages first, reserving a small slice for the opening user
	// turn when multiple messages exist so topic + latest prompt are both visible.
	truncated = true
	firstUserIdx := -1
	for i := range messages {
		if messages[i].Role == "user" {
			firstUserIdx = i
			break
		}
	}

	selected := make(map[int]ExtractedMessage)
	tailBudget := remaining
	firstBudget := 0
	if firstUserIdx >= 0 && firstUserIdx < len(messages)-1 && remaining >= 1024 {
		firstBudget = min(remaining/5, 2048)
		tailBudget = remaining - firstBudget
	}

	for i := len(messages) - 1; i >= 0; i-- {
		if tailBudget <= 0 {
			break
		}
		cost := messageRuneCost(messages[i])
		if cost <= tailBudget {
			selected[i] = messages[i]
			tailBudget -= cost
			continue
		}
		// Always retain at least the newest message (truncated) or any message
		// that can fit a meaningful slice.
		if len(selected) == 0 || tailBudget >= contentLogMaxSingleMsgFloor {
			trimmed, _ := truncateMessageToBudget(messages[i], tailBudget)
			selected[i] = trimmed
			tailBudget = 0
		}
		break
	}

	if firstUserIdx >= 0 {
		if _, already := selected[firstUserIdx]; !already && firstBudget+tailBudget >= contentLogMaxSingleMsgFloor {
			trimmed, _ := truncateMessageToBudget(messages[firstUserIdx], firstBudget+tailBudget)
			selected[firstUserIdx] = trimmed
		}
	}

	indices := make([]int, 0, len(selected))
	for idx := range selected {
		indices = append(indices, idx)
	}
	sort.Ints(indices)

	out := make([]ExtractedMessage, 0, len(indices))
	for _, idx := range indices {
		out = append(out, selected[idx])
	}
	return system, out, truncated
}

func buildRequestPreview(messages []ExtractedMessage, system string) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" && strings.TrimSpace(messages[i].Content) != "" {
			return compactPreviewText(messages[i].Content, contentLogPreviewMaxRunes)
		}
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.TrimSpace(messages[i].Content) != "" {
			return compactPreviewText(messages[i].Content, contentLogPreviewMaxRunes)
		}
	}
	return compactPreviewText(system, contentLogPreviewMaxRunes)
}

func buildResponsePreview(resp ExtractedResponseContent) string {
	if strings.TrimSpace(resp.Text) != "" {
		return compactPreviewText(resp.Text, contentLogPreviewMaxRunes)
	}
	if len(resp.ToolCalls) > 0 {
		names := make([]string, 0, len(resp.ToolCalls))
		for _, tc := range resp.ToolCalls {
			if tc.Name != "" {
				names = append(names, tc.Name)
			}
		}
		if len(names) > 0 {
			return compactPreviewText("[tool_calls] "+strings.Join(names, ", "), contentLogPreviewMaxRunes)
		}
	}
	if strings.TrimSpace(resp.ErrorMessage) != "" {
		return compactPreviewText("[error] "+resp.ErrorMessage, contentLogPreviewMaxRunes)
	}
	if strings.TrimSpace(resp.Reasoning) != "" {
		return compactPreviewText("[reasoning] "+resp.Reasoning, contentLogPreviewMaxRunes)
	}
	return ""
}

// ExtractNonStreamResponseContent extracts readable text, reasoning, tool calls,
// finish reason, and error message from a non-streaming JSON response body.
func ExtractNonStreamResponseContent(protocol string, body []byte, contentEncoding string, opts ContentExtractOptions) (ExtractedResponseContent, string) {
	result := ExtractedResponseContent{}
	if len(body) == 0 {
		return result, ""
	}
	if opts.MaxChars < 0 {
		opts.MaxChars = operation_setting.ContentLogDefaultCharsLimit
	}

	decoded := body
	if strings.Contains(strings.ToLower(contentEncoding), "gzip") {
		if gz, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			limited, readErr := io.ReadAll(io.LimitReader(gz, contentLogMaxCaptureRawBuf+1))
			_ = gz.Close()
			if len(limited) > contentLogMaxCaptureRawBuf {
				return ExtractedResponseContent{Truncated: true}, ""
			}
			if readErr == nil && len(limited) > 0 {
				decoded = limited
			}
		}
	}

	var root map[string]any
	if err := common.Unmarshal(decoded, &root); err != nil || root == nil {
		return result, ""
	}

	media := make(map[string]int)
	if errMsg := extractErrorEnvelopeMessage(root); errMsg != "" {
		errorLimit := 2048
		if opts.MaxChars > 0 {
			errorLimit = min(errorLimit, opts.MaxChars)
		}
		result.ErrorMessage = truncateRunesWithEllipsis(sanitizeInlineDataURIs(errMsg, media), errorLimit)
		if len(media) > 0 {
			result.MediaSummary = media
		}
		return result, buildResponsePreview(result)
	}

	switch protocol {
	case ContentLogProtocolClaudeMessages:
		extractClaudeResponse(root, opts, &result, media)
	case ContentLogProtocolOpenAIResponses:
		extractResponsesNonStreamResponse(root, opts, &result, media)
	case ContentLogProtocolGemini:
		extractGeminiResponse(root, opts, &result, media)
	default:
		extractOpenAIResponse(root, opts, &result, media)
	}

	if len(media) > 0 {
		result.MediaSummary = media
	}
	applyResponseCharBudget(&result, opts.MaxChars)
	return result, buildResponsePreview(result)
}

func extractErrorEnvelopeMessage(root map[string]any) string {
	if errObj, ok := root["error"].(map[string]any); ok {
		return firstNonEmptyContent(strings.TrimSpace(asString(errObj["message"])), strings.TrimSpace(asString(errObj["type"])), strings.TrimSpace(asString(errObj["code"])))
	}
	if errStr, ok := root["error"].(string); ok && strings.TrimSpace(errStr) != "" {
		return strings.TrimSpace(errStr)
	}
	if strings.EqualFold(asString(root["type"]), "error") {
		return strings.TrimSpace(asString(root["message"]))
	}
	return ""
}

func extractOpenAIResponse(root map[string]any, opts ContentExtractOptions, out *ExtractedResponseContent, media map[string]int) {
	choices, ok := root["choices"].([]any)
	if !ok || len(choices) == 0 {
		return
	}
	var textParts []string
	var reasoningParts []string
	for _, raw := range choices {
		choice, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if out.FinishReason == "" {
			out.FinishReason = strings.TrimSpace(asString(choice["finish_reason"]))
		}
		if msg, ok := choice["message"].(map[string]any); ok {
			if txt := extractGenericContentValue(msg["content"], media); txt != "" {
				textParts = append(textParts, txt)
			}
			if opts.IncludeReasoning {
				r := firstNonEmptyContent(
					sanitizeInlineDataURIs(asString(msg["reasoning_content"]), media),
					sanitizeInlineDataURIs(asString(msg["reasoning"]), media),
				)
				if strings.TrimSpace(r) != "" {
					reasoningParts = append(reasoningParts, strings.TrimSpace(r))
				}
			}
			if rawCalls, ok := msg["tool_calls"].([]any); ok {
				out.ToolCalls = append(out.ToolCalls, extractOpenAIToolCalls(rawCalls, media)...)
			} else if fnCall, ok := msg["function_call"].(map[string]any); ok {
				out.ToolCalls = append(out.ToolCalls, ExtractedToolCall{
					Name:      strings.TrimSpace(asString(fnCall["name"])),
					Arguments: truncateRunesWithEllipsis(sanitizeInlineDataURIs(asString(fnCall["arguments"]), media), contentLogMaxToolArgRunes),
				})
			}
		} else if txt := strings.TrimSpace(sanitizeInlineDataURIs(asString(choice["text"]), media)); txt != "" {
			textParts = append(textParts, txt)
		}
	}
	out.Text = strings.TrimSpace(strings.Join(textParts, "\n"))
	if !opts.IncludeReasoning {
		out.Text = withoutTaggedThinking(out.Text)
	}
	out.Reasoning = strings.TrimSpace(strings.Join(reasoningParts, "\n"))
}

func extractClaudeResponse(root map[string]any, opts ContentExtractOptions, out *ExtractedResponseContent, media map[string]int) {
	out.FinishReason = strings.TrimSpace(asString(root["stop_reason"]))
	var reasoningParts []string
	var toolCalls []ExtractedToolCall
	out.Text = extractClaudeBlocksText(root["content"], media, &reasoningParts, &toolCalls, opts.IncludeReasoning)
	out.Reasoning = strings.TrimSpace(strings.Join(reasoningParts, "\n"))
	out.ToolCalls = toolCalls
}

func extractResponsesNonStreamResponse(root map[string]any, opts ContentExtractOptions, out *ExtractedResponseContent, media map[string]int) {
	out.FinishReason = strings.TrimSpace(asString(root["status"]))
	if errMsg := extractErrorEnvelopeMessage(root); errMsg != "" {
		out.ErrorMessage = sanitizeInlineDataURIs(errMsg, media)
	}
	var textParts []string
	var reasoningParts []string
	if outputList, ok := root["output"].([]any); ok {
		for _, raw := range outputList {
			item, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(asString(item["type"]))) {
			case "message":
				if txt := extractGenericContentValue(item["content"], media); txt != "" {
					textParts = append(textParts, txt)
				}
			case "reasoning":
				if opts.IncludeReasoning {
					if r := extractResponsesReasoningText(item, media); r != "" {
						reasoningParts = append(reasoningParts, r)
					}
				}
			case "function_call", "custom_tool_call":
				if len(out.ToolCalls) < contentLogMaxToolCalls {
					name := strings.TrimSpace(asString(item["name"]))
					args := firstNonEmptyContent(
						sanitizeInlineDataURIs(asString(item["arguments"]), media),
						sanitizeInlineDataURIs(asString(item["input"]), media),
					)
					out.ToolCalls = append(out.ToolCalls, ExtractedToolCall{
						Name:      name,
						Arguments: truncateRunesWithEllipsis(args, contentLogMaxToolArgRunes),
					})
				}
			default:
				if txt := extractGenericContentValue(item["content"], media); txt != "" {
					textParts = append(textParts, txt)
				}
			}
		}
	}
	if len(textParts) == 0 {
		if txt := strings.TrimSpace(sanitizeInlineDataURIs(asString(root["output_text"]), media)); txt != "" {
			textParts = append(textParts, txt)
		}
	}
	out.Text = strings.TrimSpace(strings.Join(textParts, "\n"))
	out.Reasoning = strings.TrimSpace(strings.Join(reasoningParts, "\n"))
}

func extractGeminiResponse(root map[string]any, opts ContentExtractOptions, out *ExtractedResponseContent, media map[string]int) {
	candidates, ok := root["candidates"].([]any)
	if !ok || len(candidates) == 0 {
		return
	}
	var textParts []string
	var reasoningParts []string
	for _, raw := range candidates {
		cand, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if out.FinishReason == "" {
			out.FinishReason = firstNonEmptyContent(strings.TrimSpace(asString(cand["finishReason"])), strings.TrimSpace(asString(cand["finish_reason"])))
		}
		if contentObj, ok := cand["content"].(map[string]any); ok {
			txt, r, calls := extractGeminiParts(contentObj["parts"], media, opts.IncludeReasoning)
			if txt != "" {
				textParts = append(textParts, txt)
			}
			if r != "" {
				reasoningParts = append(reasoningParts, r)
			}
			for _, tc := range calls {
				if len(out.ToolCalls) < contentLogMaxToolCalls {
					out.ToolCalls = append(out.ToolCalls, tc)
				}
			}
		}
	}
	out.Text = strings.TrimSpace(strings.Join(textParts, "\n"))
	out.Reasoning = strings.TrimSpace(strings.Join(reasoningParts, "\n"))
}

func applyResponseCharBudget(resp *ExtractedResponseContent, maxChars int) {
	if resp == nil {
		return
	}
	if len(resp.ToolCalls) > contentLogMaxToolCalls {
		resp.ToolCalls = resp.ToolCalls[:contentLogMaxToolCalls]
		resp.Truncated = true
	}
	if maxChars <= 0 {
		return
	}
	remaining := maxChars

	if resp.Text != "" {
		n := utf8.RuneCountInString(resp.Text)
		if n > remaining {
			resp.Text = truncateRunesWithEllipsis(resp.Text, remaining)
			resp.Truncated = true
			remaining = 0
		} else {
			remaining -= n
		}
	}
	if resp.Reasoning != "" {
		if remaining <= 0 {
			resp.Reasoning = ""
			resp.Truncated = true
		} else if n := utf8.RuneCountInString(resp.Reasoning); n > remaining {
			resp.Reasoning = truncateRunesWithEllipsis(resp.Reasoning, remaining)
			resp.Truncated = true
			remaining = 0
		} else {
			remaining -= n
		}
	}
	for i := range resp.ToolCalls {
		argCap := min(contentLogMaxToolArgRunes, max(remaining, 0))
		if argCap == 0 {
			if resp.ToolCalls[i].Arguments != "" {
				resp.ToolCalls[i].Arguments = ""
				resp.Truncated = true
			}
			continue
		}
		if n := utf8.RuneCountInString(resp.ToolCalls[i].Arguments); n > argCap {
			resp.ToolCalls[i].Arguments = truncateRunesWithEllipsis(resp.ToolCalls[i].Arguments, argCap)
			resp.Truncated = true
			remaining = 0
		} else {
			remaining -= n
		}
	}
}

// contentStreamAccumulator incrementally parses SSE response frames into a
// bounded ExtractedResponseContent so long streams never buffer megabytes of
// raw SSE JSON in RAM.
type contentStreamAccumulator struct {
	protocol         string
	maxChars         int
	includeReasoning bool

	pendingLine  []byte
	currentEvent string

	textFilter, reasoningFilter contentMediaFilter
	textBuf                     strings.Builder
	textRunes                   int
	reasoningBuf                strings.Builder
	reasoningRunes              int
	finishReason                string
	errorMessage                string
	truncated                   bool
	seenDataFrame               bool
	media                       map[string]int
	toolOrder                   []string
	toolStates                  map[string]*streamToolState
	claudeBlockKind             map[int]string
}

type streamToolState struct {
	filter   contentMediaFilter
	name     string
	argsBuf  strings.Builder
	argRunes int
}

func newContentStreamAccumulator(protocol string, opts ContentExtractOptions) *contentStreamAccumulator {
	maxChars := opts.MaxChars
	if maxChars < 0 {
		maxChars = operation_setting.ContentLogDefaultCharsLimit
	}
	return &contentStreamAccumulator{
		protocol:         protocol,
		maxChars:         maxChars,
		includeReasoning: opts.IncludeReasoning,
		toolStates:       make(map[string]*streamToolState),
		claudeBlockKind:  make(map[int]string),
	}
}

func (a *contentStreamAccumulator) Reset() {
	a.pendingLine = a.pendingLine[:0]
	a.currentEvent = ""
	a.textFilter, a.reasoningFilter = contentMediaFilter{}, contentMediaFilter{}
	a.textBuf.Reset()
	a.textRunes = 0
	a.reasoningBuf.Reset()
	a.reasoningRunes = 0
	a.finishReason = ""
	a.errorMessage = ""
	a.truncated = false
	a.seenDataFrame = false
	a.media = nil
	a.toolOrder = nil
	a.toolStates = make(map[string]*streamToolState)
	a.claudeBlockKind = make(map[int]string)
}

func (a *contentStreamAccumulator) FeedBytes(data []byte) {
	const maxPendingLineBytes = 2 << 20
	for len(data) > 0 {
		nl := bytes.IndexByte(data, '\n')
		if nl < 0 {
			if len(a.pendingLine)+len(data) <= maxPendingLineBytes {
				a.pendingLine = append(a.pendingLine, data...)
			} else {
				a.truncated = true
			}
			return
		}
		chunk := data[:nl]
		if len(a.pendingLine) > 0 {
			if len(a.pendingLine)+len(chunk) <= maxPendingLineBytes {
				a.pendingLine = append(a.pendingLine, chunk...)
				a.processLine(string(a.pendingLine))
			} else {
				a.truncated = true
			}
			a.pendingLine = a.pendingLine[:0]
		} else {
			a.processLine(string(chunk))
		}
		data = data[nl+1:]
	}
}

func (a *contentStreamAccumulator) Finish() (ExtractedResponseContent, string) {
	if len(a.pendingLine) > 0 {
		a.processLine(string(a.pendingLine))
		a.pendingLine = a.pendingLine[:0]
	}
	a.appendFiltered(&a.textFilter, &a.textBuf, &a.textRunes, a.maxChars, "", true)
	a.appendFiltered(&a.reasoningFilter, &a.reasoningBuf, &a.reasoningRunes, a.maxChars, "", true)
	for _, st := range a.toolStates {
		a.appendFiltered(&st.filter, &st.argsBuf, &st.argRunes, contentLogMaxToolArgRunes, "", true)
	}
	resp := ExtractedResponseContent{
		Text:         strings.TrimSpace(a.textBuf.String()),
		Reasoning:    strings.TrimSpace(a.reasoningBuf.String()),
		FinishReason: a.finishReason,
		ErrorMessage: a.errorMessage,
		Truncated:    a.truncated,
	}
	if !a.includeReasoning && a.protocol == ContentLogProtocolOpenAIChat {
		resp.Text = withoutTaggedThinking(resp.Text)
	}
	if len(a.media) > 0 {
		resp.MediaSummary = a.media
	}
	if len(a.toolOrder) > 0 {
		resp.ToolCalls = make([]ExtractedToolCall, 0, len(a.toolOrder))
		for _, key := range a.toolOrder {
			st := a.toolStates[key]
			if st == nil {
				continue
			}
			resp.ToolCalls = append(resp.ToolCalls, ExtractedToolCall{
				Name:      st.name,
				Arguments: st.argsBuf.String(),
			})
		}
	}
	applyResponseCharBudget(&resp, a.maxChars)
	return resp, buildResponsePreview(resp)
}

func (a *contentStreamAccumulator) addMedia(kind string) {
	if a.media == nil {
		a.media = make(map[string]int)
	}
	a.media[kind]++
}

func (a *contentStreamAccumulator) appendFiltered(filter *contentMediaFilter, buf *strings.Builder, used *int, limit int, delta string, final bool) {
	if delta == "" && filter.pending == "" {
		return
	}
	cleaned := filter.clean(delta, a.ensureMediaMap(), final)
	// An SSE stream can run indefinitely. Even with no character budget,
	// bound the accumulated buffers by the raw-body memory safeguard.
	if limit == 0 {
		remaining := contentLogMaxRawBodyBytes - a.textBuf.Len() - a.reasoningBuf.Len()
		if len(cleaned) > remaining {
			a.truncated = true
			for remaining > 0 && !utf8.RuneStart(cleaned[remaining]) {
				remaining--
			}
			cleaned = cleaned[:remaining]
		}
		buf.WriteString(cleaned)
		*used += utf8.RuneCountInString(cleaned)
		return
	}
	remaining := limit - *used
	n := utf8.RuneCountInString(cleaned)
	if n > remaining {
		buf.WriteString(truncateRunes(cleaned, remaining))
		*used = limit
		a.truncated = true
		return
	}
	buf.WriteString(cleaned)
	*used += n
}

func (a *contentStreamAccumulator) appendText(delta string) {
	a.appendFiltered(&a.textFilter, &a.textBuf, &a.textRunes, a.maxChars, delta, false)
}

func (a *contentStreamAccumulator) appendReasoning(delta string) {
	if a.includeReasoning {
		a.appendFiltered(&a.reasoningFilter, &a.reasoningBuf, &a.reasoningRunes, a.maxChars, delta, false)
	}
}

func (a *contentStreamAccumulator) ensureMediaMap() map[string]int {
	if a.media == nil {
		a.media = make(map[string]int)
	}
	return a.media
}

func (a *contentStreamAccumulator) ensureTool(key, name string) *streamToolState {
	st, ok := a.toolStates[key]
	if !ok {
		if len(a.toolOrder) >= contentLogMaxToolCalls {
			a.truncated = true
			return nil
		}
		st = &streamToolState{name: name}
		a.toolStates[key] = st
		a.toolOrder = append(a.toolOrder, key)
	} else if st.name == "" && name != "" {
		st.name = name
	}
	return st
}

func (a *contentStreamAccumulator) appendToolArgs(key, name, delta string) {
	st := a.ensureTool(key, name)
	if st == nil || delta == "" {
		return
	}
	a.appendFiltered(&st.filter, &st.argsBuf, &st.argRunes, contentLogMaxToolArgRunes, delta, false)
}

func (a *contentStreamAccumulator) processLine(line string) {
	line = strings.TrimRight(line, "\r")
	if line == "" {
		a.currentEvent = ""
		return
	}
	if strings.HasPrefix(line, ":") {
		return
	}
	if strings.HasPrefix(line, "event:") {
		a.currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		return
	}
	if !strings.HasPrefix(line, "data:") {
		return
	}
	payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
	if payload == "" || payload == "[DONE]" {
		return
	}
	if a.currentEvent == "ping" {
		return
	}

	var obj map[string]any
	if err := common.UnmarshalJsonStr(payload, &obj); err != nil || obj == nil {
		return
	}
	a.seenDataFrame = true

	if errMsg := extractErrorEnvelopeMessage(obj); errMsg != "" {
		a.errorMessage = truncateRunesWithEllipsis(sanitizeInlineDataURIs(errMsg, a.ensureMediaMap()), 2048)
		return
	}

	switch a.protocol {
	case ContentLogProtocolClaudeMessages:
		a.processClaudeEvent(obj)
	case ContentLogProtocolOpenAIResponses:
		a.processResponsesEvent(obj)
	case ContentLogProtocolGemini:
		a.processGeminiChunk(obj)
	default:
		a.processOpenAIChunk(obj)
	}
}

func (a *contentStreamAccumulator) processOpenAIChunk(obj map[string]any) {
	choices, ok := obj["choices"].([]any)
	if !ok {
		return
	}
	for _, raw := range choices {
		choice, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if fr := strings.TrimSpace(asString(choice["finish_reason"])); fr != "" {
			a.finishReason = fr
		}
		if delta, ok := choice["delta"].(map[string]any); ok {
			if txt := asString(delta["content"]); txt != "" {
				a.appendText(txt)
			}
			if r := firstNonEmptyContent(asString(delta["reasoning_content"]), asString(delta["reasoning"])); r != "" {
				a.appendReasoning(r)
			}
			if rawCalls, ok := delta["tool_calls"].([]any); ok {
				for idx, rawCall := range rawCalls {
					callMap, ok := rawCall.(map[string]any)
					if !ok {
						continue
					}
					key := fmt.Sprintf("idx:%d", asIntWithDefault(callMap["index"], idx))
					name := ""
					args := ""
					if fn, ok := callMap["function"].(map[string]any); ok {
						name = strings.TrimSpace(asString(fn["name"]))
						args = asString(fn["arguments"])
					}
					if name != "" {
						a.ensureTool(key, name)
					}
					if args != "" {
						a.appendToolArgs(key, name, args)
					}
				}
			} else if fnCall, ok := delta["function_call"].(map[string]any); ok {
				name := strings.TrimSpace(asString(fnCall["name"]))
				args := asString(fnCall["arguments"])
				a.appendToolArgs("fn:0", name, args)
			}
		} else if txt := asString(choice["text"]); txt != "" {
			a.appendText(txt)
		}
	}
}

func (a *contentStreamAccumulator) processClaudeEvent(obj map[string]any) {
	eventType := firstNonEmptyContent(strings.TrimSpace(asString(obj["type"])), a.currentEvent)
	switch eventType {
	case "ping":
		return
	case "content_block_start":
		idx := asIntWithDefault(obj["index"], 0)
		if cb, ok := obj["content_block"].(map[string]any); ok {
			kind := strings.ToLower(strings.TrimSpace(asString(cb["type"])))
			a.claudeBlockKind[idx] = kind
			switch kind {
			case "text":
				if txt := asString(cb["text"]); txt != "" {
					a.appendText(txt)
				}
			case "thinking":
				if thinking := asString(cb["thinking"]); thinking != "" {
					a.appendReasoning(thinking)
				}
			case "tool_use":
				key := fmt.Sprintf("claude:%d", idx)
				name := strings.TrimSpace(asString(cb["name"]))
				a.ensureTool(key, name)
			}
		}
	case "content_block_delta":
		idx := asIntWithDefault(obj["index"], 0)
		if delta, ok := obj["delta"].(map[string]any); ok {
			switch strings.ToLower(strings.TrimSpace(asString(delta["type"]))) {
			case "text_delta":
				a.appendText(asString(delta["text"]))
			case "thinking_delta":
				a.appendReasoning(asString(delta["thinking"]))
			case "input_json_delta":
				key := fmt.Sprintf("claude:%d", idx)
				a.appendToolArgs(key, "", asString(delta["partial_json"]))
			}
		}
	case "message_delta":
		if delta, ok := obj["delta"].(map[string]any); ok {
			if sr := strings.TrimSpace(asString(delta["stop_reason"])); sr != "" {
				a.finishReason = sr
			}
		}
	}
}

func (a *contentStreamAccumulator) processResponsesEvent(obj map[string]any) {
	eventType := firstNonEmptyContent(strings.TrimSpace(asString(obj["type"])), a.currentEvent)
	switch eventType {
	case "response.output_text.delta":
		a.appendText(asString(obj["delta"]))
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		a.appendReasoning(asString(obj["delta"]))
	case "response.output_item.added", "response.output_item.done":
		item, ok := obj["item"].(map[string]any)
		if !ok {
			return
		}
		itemType := strings.ToLower(strings.TrimSpace(asString(item["type"])))
		if itemType == "function_call" || itemType == "custom_tool_call" {
			key := firstNonEmptyContent(strings.TrimSpace(asString(item["id"])), fmt.Sprintf("out:%d", asIntWithDefault(obj["output_index"], len(a.toolOrder))))
			name := strings.TrimSpace(asString(item["name"]))
			st := a.ensureTool(key, name)
			if eventType == "response.output_item.done" && st != nil && st.argRunes == 0 && st.filter.pending == "" {
				args := firstNonEmptyContent(asString(item["arguments"]), asString(item["input"]))
				if args != "" {
					a.appendToolArgs(key, name, args)
				}
			}
		}
	case "response.function_call_arguments.delta", "response.custom_tool_call_input.delta":
		key := firstNonEmptyContent(strings.TrimSpace(asString(obj["item_id"])), fmt.Sprintf("out:%d", asIntWithDefault(obj["output_index"], 0)))
		a.appendToolArgs(key, "", asString(obj["delta"]))
	case "response.completed", "response.incomplete", "response.failed":
		respObj, ok := obj["response"].(map[string]any)
		if !ok {
			return
		}
		if status := strings.TrimSpace(asString(respObj["status"])); status != "" {
			a.finishReason = status
		}
		if errMsg := extractErrorEnvelopeMessage(respObj); errMsg != "" {
			a.errorMessage = truncateRunesWithEllipsis(sanitizeInlineDataURIs(errMsg, a.ensureMediaMap()), 2048)
		}
		// Fallback if text/reasoning wasn't delivered via delta events.
		if a.textRunes == 0 && a.reasoningRunes == 0 && len(a.toolOrder) == 0 && a.textFilter.pending == "" && a.reasoningFilter.pending == "" {
			var fallback ExtractedResponseContent
			extractResponsesNonStreamResponse(respObj, ContentExtractOptions{
				MaxChars:         a.maxChars,
				IncludeReasoning: a.includeReasoning,
			}, &fallback, a.ensureMediaMap())
			if fallback.Text != "" {
				a.appendText(fallback.Text)
			}
			if fallback.Reasoning != "" {
				a.appendReasoning(fallback.Reasoning)
			}
			for i, tc := range fallback.ToolCalls {
				a.appendToolArgs(fmt.Sprintf("final:%d", i), tc.Name, tc.Arguments)
			}
		}
	}
}

func (a *contentStreamAccumulator) processGeminiChunk(obj map[string]any) {
	candidates, ok := obj["candidates"].([]any)
	if !ok {
		return
	}
	for _, raw := range candidates {
		cand, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if fr := firstNonEmptyContent(strings.TrimSpace(asString(cand["finishReason"])), strings.TrimSpace(asString(cand["finish_reason"]))); fr != "" {
			a.finishReason = fr
		}
		contentObj, ok := cand["content"].(map[string]any)
		if !ok {
			continue
		}
		parts, ok := contentObj["parts"].([]any)
		if !ok {
			continue
		}
		for _, pRaw := range parts {
			part, ok := pRaw.(map[string]any)
			if !ok {
				continue
			}
			if txt := asString(part["text"]); txt != "" {
				if isBoolTrue(part["thought"]) {
					a.appendReasoning(txt)
				} else {
					a.appendText(txt)
				}
			}
			for _, inlineKey := range []string{"inlineData", "inline_data"} {
				if inlineObj, ok := part[inlineKey].(map[string]any); ok {
					mimeType := firstNonEmptyContent(asString(inlineObj["mimeType"]), asString(inlineObj["mime_type"]))
					kind := mediaKindFromMime(mimeType)
					a.addMedia(kind)
				}
			}
			for _, fnKey := range []string{"functionCall", "function_call"} {
				if fnObj, ok := part[fnKey].(map[string]any); ok {
					name := strings.TrimSpace(asString(fnObj["name"]))
					args := compactMarshalValue(fnObj["args"], a.ensureMediaMap(), contentLogMaxToolArgRunes)
					a.appendToolArgs(fmt.Sprintf("gemini:%d", len(a.toolOrder)), name, args)
				}
			}
		}
	}
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func isBoolTrue(v any) bool {
	b, _ := v.(bool)
	return b
}

func asIntWithDefault(v any, def int) int {
	switch typed := v.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	default:
		return def
	}
}

func firstNonEmptyContent(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if len(s) <= maxRunes {
		return s
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return s[:i]
		}
		count++
	}
	return s
}

func truncateRunesWithEllipsis(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	if maxRunes <= 3 {
		return truncateRunes(s, maxRunes)
	}
	return truncateRunes(s, maxRunes-3) + "..."
}

func compactPreviewText(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	// A preview must not allocate a word list or retain a full history.
	var out strings.Builder
	remaining := maxRunes
	for word := range strings.FieldsSeq(s) {
		if out.Len() > 0 {
			out.WriteByte(' ')
			remaining--
		}
		for _, r := range word {
			out.WriteRune(r)
			remaining--
			if remaining < 0 {
				return truncateRunesWithEllipsis(out.String(), maxRunes)
			}
		}
	}
	return out.String()
}
