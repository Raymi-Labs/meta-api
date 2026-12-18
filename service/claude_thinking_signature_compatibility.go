package service

import (
	"regexp"
	"strconv"
)

const maxClaudeThinkingSignatureMessageLen = 512

// Match Anthropic's rejection when a historical thinking block carries a
// signature that the upstream can no longer verify, including relay-wrapped
// request IDs, domain-masked message indices (***.***), and Anthropic's
// block_binding prefix-mismatch hint:
//
//	messages.61.content.0: Invalid `signature` in `thinking` block
//	messages.21.content.0: Invalid `signature` in `thinking` block (request id: 20261218...)
//	***.***.content.0: Invalid `signature` in `thinking` block (request id: 20261218...)
var claudeInvalidThinkingSignaturePattern = regexp.MustCompile(
	`^(?:messages\.([0-9]{1,9})|\*\*\*\.\*\*\*)\.content\.([0-9]{1,9}): Invalid ` + "`" + `signature` + "`" + ` in ` + "`" + `thinking` + "`" + ` block(?:\. The block is bound to a different conversation\. Remove the block, or set ` + "`" + `thinking\.block_binding\.prefix_mismatch_behavior` + "`" + ` to "drop_block"\.)?(?: \(request id: [A-Za-z0-9_-]{1,128}\)){0,2}$`,
)

// ParseClaudeInvalidThinkingSignature parses an upstream invalid thinking
// signature message and returns the referenced message index (if unmasked) and
// content block index. Callers must separately verify the HTTP status, error
// envelope, and presence of a signed thinking block in request history.
func ParseClaudeInvalidThinkingSignature(message string) (msgIdx int, hasMsgIdx bool, contentIdx int, ok bool) {
	if len(message) == 0 || len(message) > maxClaudeThinkingSignatureMessageLen {
		return 0, false, 0, false
	}
	m := claudeInvalidThinkingSignaturePattern.FindStringSubmatch(message)
	if m == nil {
		return 0, false, 0, false
	}
	ci, err := strconv.Atoi(m[2])
	if err != nil {
		return 0, false, 0, false
	}
	if m[1] != "" {
		mi, err := strconv.Atoi(m[1])
		if err != nil {
			return 0, false, 0, false
		}
		return mi, true, ci, true
	}
	return 0, false, ci, true
}

// IsClaudeInvalidThinkingSignature reports whether the upstream error message
// is the specific rejection for an invalid thinking-block signature. Callers
// must separately verify the HTTP status and error envelope before acting.
func IsClaudeInvalidThinkingSignature(message string) bool {
	_, _, _, ok := ParseClaudeInvalidThinkingSignature(message)
	return ok
}
