package service

import "testing"

func TestIsClaudeInvalidThinkingSignature(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		want  bool
	}{
		{"match_basic", "messages.61.content.0: Invalid `signature` in `thinking` block", true},
		{"match_first_message", "messages.0.content.0: Invalid `signature` in `thinking` block", true},
		{"match_large_indices", "messages.100.content.5: Invalid `signature` in `thinking` block", true},
		{"mismatch_no_backticks", "messages.61.content.0: Invalid signature in thinking block", false},
		{"mismatch_wrong_field", "messages.61.content.0: Invalid `signature` in `text` block", false},
		{"mismatch_empty", "", false},
		{"mismatch_partial", "Invalid `signature` in `thinking` block", false},
		{"mismatch_extra_prefix", "error: messages.61.content.0: Invalid `signature` in `thinking` block", false},
		{"mismatch_extra_suffix", "messages.61.content.0: Invalid `signature` in `thinking` block.", false},
		{"mismatch_non_numeric_index", "messages.abc.content.0: Invalid `signature` in `thinking` block", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := IsClaudeInvalidThinkingSignature(tc.input)
			if got != tc.want {
				t.Errorf("IsClaudeInvalidThinkingSignature(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}
