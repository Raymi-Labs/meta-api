package openai

import (
	"bytes"
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
)

type openAIStreamOutputProbe struct {
	Type    string `json:"type"`
	Choices []struct {
		Text  json.RawMessage `json:"text"`
		Delta struct {
			Content          json.RawMessage `json:"content"`
			ReasoningContent json.RawMessage `json:"reasoning_content"`
			Reasoning        json.RawMessage `json:"reasoning"`
			ReasoningDetails json.RawMessage `json:"reasoning_details"`
			Refusal          json.RawMessage `json:"refusal"`
			ToolCalls        json.RawMessage `json:"tool_calls"`
			FunctionCall     json.RawMessage `json:"function_call"`
			Audio            json.RawMessage `json:"audio"`
			Annotations      json.RawMessage `json:"annotations"`
			Images           json.RawMessage `json:"images"`
		} `json:"delta"`
	} `json:"choices"`
}

func hasNonEmptyJSONValue(raw json.RawMessage) bool {
	b := bytes.TrimSpace(raw)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) || bytes.Equal(b, []byte(`""`)) {
		return false
	}
	if len(b) >= 2 && ((b[0] == '[' && b[len(b)-1] == ']') || (b[0] == '{' && b[len(b)-1] == '}')) {
		return len(bytes.TrimSpace(b[1:len(b)-1])) > 0
	}
	return true
}

// hasOpenAIStreamOutput reports whether an OpenAI Chat Completions or
// Completions SSE data payload carries generated output rather than role-only,
// empty-content, keepalive, or usage-only metadata.
func hasOpenAIStreamOutput(data string) bool {
	return openAIStreamHasOutput(data, hasNonEmptyJSONValue)
}

// First-response timing historically includes tool announcements and annotation
// envelopes. Only payload-bearing deltas count as progress for the watchdog.
func hasOpenAIStreamProgress(data string) bool {
	return openAIStreamHasOutput(data, hasGeneratedPayload)
}

func hasGeneratedPayload(raw json.RawMessage) bool {
	if !hasNonEmptyJSONValue(raw) {
		return false
	}
	if bytes.TrimSpace(raw)[0] == '"' {
		return true
	}
	var nested any
	return common.Unmarshal(raw, &nested) == nil && containsGeneratedPayload(nested)
}

func containsGeneratedPayload(value any) bool {
	switch v := value.(type) {
	case string:
		return v != ""
	case []any:
		for _, part := range v {
			if containsGeneratedPayload(part) {
				return true
			}
		}
	case map[string]any:
		for field, part := range v {
			switch field {
			case "text", "content", "reasoning", "summary", "refusal", "data", "transcript", "image_url", "url", "url_citation", "title", "function", "name", "arguments", "custom", "input":
				if containsGeneratedPayload(part) {
					return true
				}
			}
		}
	}
	return false
}

func openAIStreamHasOutput(data string, hasValue func(json.RawMessage) bool) bool {
	var chunk openAIStreamOutputProbe
	if err := common.UnmarshalJsonStr(data, &chunk); err != nil || chunk.Type == "ping" || chunk.Type == "heartbeat" {
		return false
	}
	for _, choice := range chunk.Choices {
		if hasValue(choice.Text) ||
			hasValue(choice.Delta.Content) ||
			hasValue(choice.Delta.ReasoningContent) ||
			hasValue(choice.Delta.Reasoning) ||
			hasValue(choice.Delta.ReasoningDetails) ||
			hasValue(choice.Delta.Refusal) ||
			hasValue(choice.Delta.ToolCalls) ||
			hasValue(choice.Delta.FunctionCall) ||
			hasValue(choice.Delta.Audio) ||
			hasValue(choice.Delta.Annotations) ||
			hasValue(choice.Delta.Images) {
			return true
		}
	}
	return false
}
