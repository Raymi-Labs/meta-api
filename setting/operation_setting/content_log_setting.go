package operation_setting

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/setting/config"
)

const (
	ContentLogPrefix            = "content_log_setting."
	ContentLogBundleKey         = ContentLogPrefix + "bundle"
	ContentLogMinCharsLimit     = 1024
	ContentLogMaxCharsLimit     = 262144
	ContentLogDefaultCharsLimit = 32768
	ContentLogDefaultSampleRate = 100
	ContentLogDefaultUserCap    = 50
	ContentLogMaxUserCap        = 100000
	ContentLogDefaultRetention  = 14
	ContentLogMaxRetentionDays  = 365
	ContentLogMaxFilterTextLen  = 4096
)

// ContentLogSetting controls opt-in capture of readable request/response content
// for downstream user profiling and tagging. Disabled by default so upgrades
// never grow storage or capture conversation content unexpectedly.
type ContentLogSetting struct {
	Enabled                 bool   `json:"enabled"`
	SampleRate              int    `json:"sample_rate"`
	MaxRecordsPerUserPerDay int    `json:"max_records_per_user_per_day"`
	MaxRequestChars         int    `json:"max_request_chars"`
	MaxResponseChars        int    `json:"max_response_chars"`
	RetentionDays           int    `json:"retention_days"`
	RecordOnlySuccess       bool   `json:"record_only_success"`
	IncludeSystemPrompt     bool   `json:"include_system_prompt"`
	IncludeReasoning        bool   `json:"include_reasoning"`
	IncludeUsers            string `json:"include_users"`
	ExcludeUsers            string `json:"exclude_users"`
	IncludeGroups           string `json:"include_groups"`
	ExcludeGroups           string `json:"exclude_groups"`
	IncludeModels           string `json:"include_models"`
}

// ContentLogSettingSnapshot is an immutable, pre-parsed view safe for concurrent
// hot-path checks without locking or per-request allocations.
type ContentLogSettingSnapshot struct {
	ContentLogSetting
	includeUserIDs   map[int]struct{}
	includeUsernames map[string]struct{}
	excludeUserIDs   map[int]struct{}
	excludeUsernames map[string]struct{}
	includeGroups    map[string]struct{}
	excludeGroups    map[string]struct{}
	includeModels    []string
}

var (
	contentLogSetting = defaultContentLogSetting()
	contentLogMu      sync.RWMutex
	contentLogSnap    = buildContentLogSnapshot(contentLogSetting)
)

func defaultContentLogSetting() ContentLogSetting {
	return ContentLogSetting{
		Enabled:                 false,
		SampleRate:              ContentLogDefaultSampleRate,
		MaxRecordsPerUserPerDay: ContentLogDefaultUserCap,
		MaxRequestChars:         ContentLogDefaultCharsLimit,
		MaxResponseChars:        ContentLogDefaultCharsLimit,
		RetentionDays:           ContentLogDefaultRetention,
		RecordOnlySuccess:       true,
		IncludeSystemPrompt:     true,
		IncludeReasoning:        true,
	}
}

// ContentLogDefaults also defines the complete set of required fields on save.
func ContentLogDefaults() map[string]string {
	defaults, _ := config.ConfigToMap(defaultContentLogSetting())
	return defaults
}

func ParseContentLogSettings(fields map[string]string) (ContentLogSetting, error) {
	var result ContentLogSetting
	expected := ContentLogDefaults()
	if len(fields) != len(expected) {
		return result, fmt.Errorf("请完整提交内容日志设置")
	}
	for name := range expected {
		value, ok := fields[name]
		if !ok {
			return result, fmt.Errorf("缺少内容日志配置项 %s", name)
		}
		if err := ValidateContentLogOption(ContentLogPrefix+name, value); err != nil {
			return result, err
		}
	}
	if err := config.UpdateConfigFromMap(&result, fields); err != nil {
		return result, err
	}
	return result, nil
}

// GetContentLogSetting returns an immutable normalized snapshot.
func GetContentLogSetting() ContentLogSettingSnapshot {
	contentLogMu.RLock()
	snap := contentLogSnap
	contentLogMu.RUnlock()
	return snap
}

// SetContentLogSetting replaces the live setting (primarily used by tests).
func SetContentLogSetting(next ContentLogSetting) func() {
	contentLogMu.Lock()
	prev := contentLogSetting
	contentLogSetting = next
	contentLogSnap = buildContentLogSnapshot(next)
	contentLogMu.Unlock()
	return func() {
		contentLogMu.Lock()
		contentLogSetting = prev
		contentLogSnap = buildContentLogSnapshot(prev)
		contentLogMu.Unlock()
	}
}

func buildContentLogSnapshot(raw ContentLogSetting) ContentLogSettingSnapshot {
	normalized := raw
	if normalized.SampleRate < 1 || normalized.SampleRate > 100 {
		normalized.SampleRate = ContentLogDefaultSampleRate
	}
	if normalized.MaxRecordsPerUserPerDay < 0 {
		normalized.MaxRecordsPerUserPerDay = 0
	} else if normalized.MaxRecordsPerUserPerDay > ContentLogMaxUserCap {
		normalized.MaxRecordsPerUserPerDay = ContentLogMaxUserCap
	}
	normalized.MaxRequestChars = normalizeContentLogChars(raw.MaxRequestChars)
	normalized.MaxResponseChars = normalizeContentLogChars(raw.MaxResponseChars)
	if normalized.RetentionDays < 0 {
		normalized.RetentionDays = 0
	} else if normalized.RetentionDays > ContentLogMaxRetentionDays {
		normalized.RetentionDays = ContentLogMaxRetentionDays
	}

	incIDs, incNames := parseUserFilterTokens(normalized.IncludeUsers)
	excIDs, excNames := parseUserFilterTokens(normalized.ExcludeUsers)
	return ContentLogSettingSnapshot{
		ContentLogSetting: normalized,
		includeUserIDs:    incIDs,
		includeUsernames:  incNames,
		excludeUserIDs:    excIDs,
		excludeUsernames:  excNames,
		includeGroups:     parseLowerTokenSet(normalized.IncludeGroups),
		excludeGroups:     parseLowerTokenSet(normalized.ExcludeGroups),
		includeModels:     parseLowerTokenList(normalized.IncludeModels),
	}
}

// Only an explicit zero disables character trimming. Missing fields are
// rejected by ParseContentLogSettings before the snapshot is published.
func normalizeContentLogChars(limit int) int {
	if limit != 0 && limit < ContentLogMinCharsLimit {
		return ContentLogDefaultCharsLimit
	}
	return min(limit, ContentLogMaxCharsLimit)
}

func splitFilterTokens(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == '\n' || r == '\r' || r == ';' || r == '；'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseUserFilterTokens(raw string) (map[int]struct{}, map[string]struct{}) {
	tokens := splitFilterTokens(raw)
	if len(tokens) == 0 {
		return nil, nil
	}
	ids := make(map[int]struct{})
	names := make(map[string]struct{})
	for _, token := range tokens {
		if id, err := strconv.Atoi(token); err == nil && id > 0 {
			ids[id] = struct{}{}
			continue
		}
		names[strings.ToLower(token)] = struct{}{}
	}
	return ids, names
}

func parseLowerTokenSet(raw string) map[string]struct{} {
	tokens := splitFilterTokens(raw)
	if len(tokens) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		out[strings.ToLower(token)] = struct{}{}
	}
	return out
}

func parseLowerTokenList(raw string) []string {
	tokens := splitFilterTokens(raw)
	if len(tokens) == 0 {
		return nil
	}
	out := make([]string, 0, len(tokens))
	seen := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		lower := strings.ToLower(token)
		if _, ok := seen[lower]; ok {
			continue
		}
		seen[lower] = struct{}{}
		out = append(out, lower)
	}
	return out
}

func (s ContentLogSettingSnapshot) MatchesUser(userID int, username string) bool {
	lowerName := strings.ToLower(strings.TrimSpace(username))
	if _, excluded := s.excludeUserIDs[userID]; excluded && userID > 0 {
		return false
	}
	if lowerName != "" {
		if _, excluded := s.excludeUsernames[lowerName]; excluded {
			return false
		}
	}
	if len(s.includeUserIDs) == 0 && len(s.includeUsernames) == 0 {
		return true
	}
	if _, ok := s.includeUserIDs[userID]; ok && userID > 0 {
		return true
	}
	if lowerName != "" {
		if _, ok := s.includeUsernames[lowerName]; ok {
			return true
		}
	}
	return false
}

func (s ContentLogSettingSnapshot) MatchesGroup(group string) bool {
	lowerGroup := strings.ToLower(strings.TrimSpace(group))
	if _, excluded := s.excludeGroups[lowerGroup]; excluded && lowerGroup != "" {
		return false
	}
	if len(s.includeGroups) == 0 {
		return true
	}
	_, ok := s.includeGroups[lowerGroup]
	return ok
}

func (s ContentLogSettingSnapshot) MatchesModel(modelName string) bool {
	if len(s.includeModels) == 0 {
		return true
	}
	lowerModel := strings.ToLower(strings.TrimSpace(modelName))
	if lowerModel == "" {
		return false
	}
	for _, pattern := range s.includeModels {
		if strings.HasSuffix(pattern, "*") {
			prefix := strings.TrimSuffix(pattern, "*")
			if prefix == "" || strings.HasPrefix(lowerModel, prefix) {
				return true
			}
			continue
		}
		if lowerModel == pattern {
			return true
		}
	}
	return false
}

// ValidateContentLogOption validates /api/option/ writes for content_log_setting.*.
func ValidateContentLogOption(key, value string) error {
	switch key {
	case "content_log_setting.enabled",
		"content_log_setting.record_only_success",
		"content_log_setting.include_system_prompt",
		"content_log_setting.include_reasoning":
		if value != "true" && value != "false" {
			return fmt.Errorf("%s 必须是布尔值", key)
		}
		return nil
	case "content_log_setting.sample_rate":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 100 {
			return fmt.Errorf("采样率必须是 1 到 100 之间的整数")
		}
		return nil
	case "content_log_setting.max_records_per_user_per_day":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > ContentLogMaxUserCap {
			return fmt.Errorf("单用户每日上限必须是 0 到 %d 之间的整数", ContentLogMaxUserCap)
		}
		return nil
	case "content_log_setting.max_request_chars", "content_log_setting.max_response_chars":
		if value == "0" {
			return nil
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < ContentLogMinCharsLimit || n > ContentLogMaxCharsLimit {
			return fmt.Errorf("单侧内容长度上限必须为 0（不限）或 %d 到 %d 之间的整数", ContentLogMinCharsLimit, ContentLogMaxCharsLimit)
		}
		return nil
	case "content_log_setting.retention_days":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > ContentLogMaxRetentionDays {
			return fmt.Errorf("内容日志保留天数必须是 0 到 %d 之间的整数", ContentLogMaxRetentionDays)
		}
		return nil
	case "content_log_setting.include_users",
		"content_log_setting.exclude_users",
		"content_log_setting.include_groups",
		"content_log_setting.exclude_groups",
		"content_log_setting.include_models":
		if len(value) > ContentLogMaxFilterTextLen {
			return fmt.Errorf("%s 长度不能超过 %d 字节", key, ContentLogMaxFilterTextLen)
		}
		return nil
	default:
		return fmt.Errorf("未知的内容日志配置项: %s", key)
	}
}
