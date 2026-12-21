package types

import "strings"

var contentSafetyPolicyCodes = map[string]struct{}{
	"content_filter":                  {},
	"content_policy":                  {},
	"content_policy_violation":        {},
	"cyber_policy":                    {},
	"moderation_blocked":              {},
	"policy_violation":                {},
	"prompt_blocked":                  {},
	"prohibited_content":              {},
	"responsible_ai_policy_violation": {},
	"safety":                          {},
	"blocked_by_safety":               {},
	"safety_policy_violation":         {},
	"safety_violation":                {},
}

func IsContentSafetyPolicyCode(code string) bool {
	_, ok := contentSafetyPolicyCodes[strings.ToLower(strings.TrimSpace(code))]
	return ok
}
