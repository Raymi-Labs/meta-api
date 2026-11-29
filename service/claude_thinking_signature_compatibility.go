package service

import "regexp"

// Match Anthropic's rejection when a historical thinking block carries a
// signature that the upstream can no longer verify. The pattern covers all
// valid message-index / content-index combinations, e.g.:
//   messages.61.content.0: Invalid `signature` in `thinking` block
//   messages.3.content.2: Invalid `signature` in `thinking` block
var claudeInvalidThinkingSignaturePattern = regexp.MustCompile(
	`^messages\.\d+\.content\.\d+: Invalid ` + "`" + `signature` + "`" + ` in ` + "`" + `thinking` + "`" + ` block$`,
)

// IsClaudeInvalidThinkingSignature reports whether the upstream error message
// is the specific rejection for an invalid thinking-block signature. Callers
// must separately verify the HTTP status (400) and error type
// (invalid_request_error) before acting on this.
func IsClaudeInvalidThinkingSignature(message string) bool {
	return claudeInvalidThinkingSignaturePattern.MatchString(message)
}
