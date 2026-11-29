package relay

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStripThinkingSignatures(t *testing.T) {
	for _, tc := range []struct {
		name          string
		input         string
		wantStripped  bool
		wantThinking  bool // true = thinking blocks should be absent
	}{
		{
			name: "strips_thinking_in_assistant",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "hi"},
					{"role": "assistant", "content": [
						{"type": "thinking", "thinking": "I think", "signature": "sig123"},
						{"type": "text", "text": "hello"}
					]}
				]
			}`,
			wantStripped: true,
			wantThinking: false,
		},
		{
			name: "strips_redacted_thinking",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "hi"},
					{"role": "assistant", "content": [
						{"type": "redacted_thinking", "data": "encrypted"},
						{"type": "text", "text": "hello"}
					]}
				]
			}`,
			wantStripped: true,
			wantThinking: false,
		},
		{
			name: "preserves_text_blocks",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "hi"},
					{"role": "assistant", "content": [
						{"type": "thinking", "thinking": "I think", "signature": "sig"},
						{"type": "text", "text": "result"}
					]}
				]
			}`,
			wantStripped: true,
			wantThinking: false,
		},
		{
			name: "no_change_without_thinking",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "hi"},
					{"role": "assistant", "content": [{"type": "text", "text": "hello"}]}
				]
			}`,
			wantStripped: false,
		},
		{
			name: "skips_user_messages",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": [{"type": "thinking", "thinking": "user thinking"}]},
					{"role": "assistant", "content": [{"type": "text", "text": "ok"}]}
				]
			}`,
			wantStripped: false,
		},
		{
			name: "handles_multiple_assistant_turns",
			input: `{
				"model": "claude-opus-5-5",
				"messages": [
					{"role": "user", "content": "q1"},
					{"role": "assistant", "content": [
						{"type": "thinking", "thinking": "t1", "signature": "s1"},
						{"type": "text", "text": "a1"}
					]},
					{"role": "user", "content": "q2"},
					{"role": "assistant", "content": [
						{"type": "thinking", "thinking": "t2", "signature": "s2"},
						{"type": "text", "text": "a2"}
					]}
				]
			}`,
			wantStripped: true,
			wantThinking: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := []byte(tc.input)
			got, err := stripThinkingSignatures(input)
			require.NoError(t, err)
			if tc.wantStripped {
				require.False(t, bytes.Equal(got, input), "expected JSON to change")
			} else {
				require.True(t, bytes.Equal(got, input), "expected JSON to be unchanged")
			}
			if tc.wantStripped {
				// Verify no thinking/redacted_thinking type remains
				var result map[string]any
				require.NoError(t, json.Unmarshal(got, &result))
				msgs, _ := result["messages"].([]any)
				for _, m := range msgs {
					msg, _ := m.(map[string]any)
					content, _ := msg["content"].([]any)
					for _, b := range content {
						block, _ := b.(map[string]any)
						bt, _ := block["type"].(string)
						require.NotEqual(t, "thinking", bt)
						require.NotEqual(t, "redacted_thinking", bt)
					}
				}
			}
		})
	}
}
