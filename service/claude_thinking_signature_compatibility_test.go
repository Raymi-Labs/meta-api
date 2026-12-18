package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsClaudeInvalidThinkingSignature(t *testing.T) {
	const blockBindingHint = `. The block is bound to a different conversation. Remove the block, or set ` + "`thinking.block_binding.prefix_mismatch_behavior`" + ` to "drop_block".`
	for _, tc := range []struct {
		name           string
		input          string
		want           bool
		wantHasMsgIdx  bool
		wantMsgIdx     int
		wantContentIdx int
	}{
		{"match_basic", "messages.61.content.0: Invalid `signature` in `thinking` block", true, true, 61, 0},
		{"match_first_message", "messages.0.content.0: Invalid `signature` in `thinking` block", true, true, 0, 0},
		{"match_large_indices", "messages.100.content.5: Invalid `signature` in `thinking` block", true, true, 100, 5},
		{"match_relay_request_id", "messages.21.content.0: Invalid `signature` in `thinking` block (request id: synthetic-request-A001)", true, true, 21, 0},
		{"match_double_relay_request_id", "messages.21.content.0: Invalid `signature` in `thinking` block (request id: upstream-1) (request id: local-2)", true, true, 21, 0},
		{"match_masked_relay", "***.***.content.0: Invalid `signature` in `thinking` block (request id: synthetic-request-A001)", true, false, 0, 0},
		{"match_masked_bare", "***.***.content.2: Invalid `signature` in `thinking` block", true, false, 0, 2},
		{"match_block_binding_hint", "messages.1.content.0: Invalid `signature` in `thinking` block" + blockBindingHint, true, true, 1, 0},
		{"match_block_binding_hint_with_req_id", "messages.1.content.0: Invalid `signature` in `thinking` block" + blockBindingHint + " (request id: req-123)", true, true, 1, 0},
		{"mismatch_no_backticks", "messages.61.content.0: Invalid signature in thinking block", false, false, 0, 0},
		{"mismatch_wrong_field", "messages.61.content.0: Invalid `signature` in `text` block", false, false, 0, 0},
		{"mismatch_empty", "", false, false, 0, 0},
		{"mismatch_partial", "Invalid `signature` in `thinking` block", false, false, 0, 0},
		{"mismatch_extra_prefix", "error: messages.61.content.0: Invalid `signature` in `thinking` block", false, false, 0, 0},
		{"mismatch_extra_suffix", "messages.61.content.0: Invalid `signature` in `thinking` block.", false, false, 0, 0},
		{"mismatch_arbitrary_suffix", "messages.61.content.0: Invalid `signature` in `thinking` block; internal error", false, false, 0, 0},
		{"mismatch_three_request_ids", "messages.1.content.0: Invalid `signature` in `thinking` block (request id: a) (request id: b) (request id: c)", false, false, 0, 0},
		{"mismatch_non_numeric_index", "messages.abc.content.0: Invalid `signature` in `thinking` block", false, false, 0, 0},
		{"mismatch_oversized", "messages.1.content.0: Invalid `signature` in `thinking` block (request id: " + strings.Repeat("a", 500) + ")", false, false, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := IsClaudeInvalidThinkingSignature(tc.input)
			require.Equal(t, tc.want, got, "input=%q", tc.input)
			msgIdx, hasMsgIdx, contentIdx, ok := ParseClaudeInvalidThinkingSignature(tc.input)
			require.Equal(t, tc.want, ok)
			if tc.want {
				require.Equal(t, tc.wantHasMsgIdx, hasMsgIdx)
				require.Equal(t, tc.wantMsgIdx, msgIdx)
				require.Equal(t, tc.wantContentIdx, contentIdx)
			}
		})
	}
}
