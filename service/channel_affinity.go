package service

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/cachex"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/samber/hot"
	"github.com/tidwall/gjson"
)

const (
	ginKeyChannelAffinityMeta       = "channel_affinity_meta"
	ginKeyChannelAffinityLogInfo    = "channel_affinity_log_info"
	ginKeyChannelAffinityDiag       = "channel_affinity_diag"
	ginKeyChannelAffinitySkipRetry  = "channel_affinity_skip_retry_on_failure"
	ginKeyChannelAffinityRetryIndex = "channel_affinity_retry_group_index"
	ginKeyResponsesResponseID       = "channel_affinity_responses_response_id"

	channelAffinityCacheNamespace           = "new-api:channel_affinity:v2"
	channelAffinityUsageCacheStatsNamespace = "new-api:channel_affinity_usage_cache_stats:v1"

	BuiltInAffinityRuleAutoSession    = "auto_session"
	BuiltInAffinityRuleResponsesChain = "responses_chain"

	provisionalAffinityMaxTTL = 120 * time.Second

	AffinityDiagNoRuleMatched        = "no_rule_matched"
	AffinityDiagKeyMissing           = "key_missing"
	AffinityDiagCacheMiss            = "cache_miss"
	AffinityDiagChannelExcluded      = "channel_excluded"
	AffinityDiagChannelDisabled      = "channel_disabled"
	AffinityDiagChannelUnauthorized  = "channel_unauthorized"
	AffinityDiagChannelUnavailable   = "channel_unavailable"
	AffinityDiagModelMismatch        = "model_mismatch"
	AffinityDiagModelCircuitOpen     = "model_circuit_open"
	AffinityDiagRouteHealthUnhealthy = "route_health_unhealthy"
	AffinityDiagRequestMismatch      = "request_mismatch"
	AffinityDiagCapacityDegraded     = "capacity_degraded"
	AffinityDiagReconciledReplaced   = "reconciled_replaced"
)

var (
	channelAffinityCacheOnce sync.Once
	channelAffinityCache     *cachex.HybridCache[affinityBinding]

	channelAffinityUsageCacheStatsOnce  sync.Once
	channelAffinityUsageCacheStatsCache *cachex.HybridCache[ChannelAffinityUsageCacheCounters]

	channelAffinityRegexCache sync.Map // map[string]*regexp.Regexp
)

// Every installation, including promotion on the same channel, gets a fresh
// revision. Failure cleanup compares the entire observed value atomically.
type affinityBinding struct {
	ChannelID   int    `json:"channel"`
	Revision    string `json:"revision"`
	Provisional bool   `json:"provisional,omitempty"`
	KeySlot     int    `json:"key_slot,omitempty"` // one-based, only for Responses IDs
}

type affinityBindingCodec struct{}

func (affinityBindingCodec) Encode(b affinityBinding) (string, error) {
	data, err := common.Marshal(b)
	return string(data), err
}

func (affinityBindingCodec) Decode(s string) (affinityBinding, error) {
	var b affinityBinding
	err := common.UnmarshalJsonStr(s, &b)
	return b, err
}

type channelAffinityMeta struct {
	BaseCacheKey     string
	CacheKey         string
	TTLSeconds       int
	RuleName         string
	SkipRetry        bool
	AffinityUsed     bool
	RecordSuppressed bool
	Binding          affinityBinding
	OwnsProvisional  bool
	KeySourceType    string
	KeySourceKey     string
	KeySourcePath    string
	KeyHint          string
	KeyFingerprint   string
	UsingGroup       string
	ModelName        string
	RequestPath      string
}

type ChannelAffinityStatsContext struct {
	RuleName       string
	UsingGroup     string
	KeyFingerprint string
	TTLSeconds     int64
}

const (
	cacheTokenRateModeCachedOverPrompt           = "cached_over_prompt"
	cacheTokenRateModeCachedOverPromptPlusCached = "cached_over_prompt_plus_cached"
	cacheTokenRateModeMixed                      = "mixed"
)

type ChannelAffinityCacheStats struct {
	Enabled       bool           `json:"enabled"`
	Total         int            `json:"total"`
	Unknown       int            `json:"unknown"`
	ByRuleName    map[string]int `json:"by_rule_name"`
	CacheCapacity int            `json:"cache_capacity"`
	CacheAlgo     string         `json:"cache_algo"`
}

func getChannelAffinityCache() *cachex.HybridCache[affinityBinding] {
	channelAffinityCacheOnce.Do(func() {
		setting := operation_setting.GetChannelAffinitySetting()
		capacity := setting.MaxEntries
		if capacity <= 0 {
			capacity = 100_000
		}
		defaultTTLSeconds := setting.DefaultTTLSeconds
		if defaultTTLSeconds <= 0 {
			defaultTTLSeconds = 3600
		}

		channelAffinityCache = cachex.NewHybridCache[affinityBinding](cachex.HybridCacheConfig[affinityBinding]{
			Namespace: cachex.Namespace(channelAffinityCacheNamespace),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: affinityBindingCodec{},
			Memory: func() *hot.HotCache[string, affinityBinding] {
				return hot.NewHotCache[string, affinityBinding](hot.LRU, capacity).
					WithTTL(time.Duration(defaultTTLSeconds) * time.Second).
					WithJanitor().
					Build()
			},
		})
	})
	return channelAffinityCache
}

func GetChannelAffinityCacheStats() ChannelAffinityCacheStats {
	setting := operation_setting.GetChannelAffinitySetting()
	if setting == nil {
		return ChannelAffinityCacheStats{
			Enabled:    false,
			Total:      0,
			Unknown:    0,
			ByRuleName: map[string]int{},
		}
	}

	cache := getChannelAffinityCache()
	mainCap, _ := cache.Capacity()
	mainAlgo, _ := cache.Algorithm()

	rules := setting.Rules
	ruleByName := make(map[string]operation_setting.ChannelAffinityRule, len(rules))
	for _, r := range rules {
		name := strings.TrimSpace(r.Name)
		if name == "" {
			continue
		}
		if !r.IncludeRuleName {
			continue
		}
		ruleByName[name] = r
	}

	byRuleName := make(map[string]int, len(ruleByName)+2)
	for name := range ruleByName {
		byRuleName[name] = 0
	}
	builtInRules := map[string]operation_setting.ChannelAffinityRule{
		BuiltInAffinityRuleAutoSession: {
			Name:              BuiltInAffinityRuleAutoSession,
			IncludeRuleName:   true,
			IncludeUsingGroup: true,
		},
		BuiltInAffinityRuleResponsesChain: {
			Name:              BuiltInAffinityRuleResponsesChain,
			IncludeRuleName:   true,
			IncludeUsingGroup: true,
		},
	}
	for name, rule := range builtInRules {
		if _, exists := ruleByName[name]; !exists {
			ruleByName[name] = rule
			if setting.AutoSessionFallbackEnabled {
				byRuleName[name] = 0
			}
		}
	}

	keys, err := cache.Keys()
	if err != nil {
		common.SysError(fmt.Sprintf("channel affinity cache list keys failed: err=%v", err))
		keys = nil
	}
	total := len(keys)
	unknown := 0
	for _, k := range keys {
		prefix := channelAffinityCacheNamespace + ":"
		if !strings.HasPrefix(k, prefix) {
			unknown++
			continue
		}
		rest := strings.TrimPrefix(k, prefix)
		parts := strings.Split(rest, ":")
		if len(parts) < 2 {
			unknown++
			continue
		}
		ruleName := parts[0]
		rule, ok := ruleByName[ruleName]
		if !ok {
			unknown++
			continue
		}
		if rule.IncludeUsingGroup {
			if len(parts) < 3 {
				unknown++
				continue
			}
		}
		byRuleName[ruleName]++
	}

	return ChannelAffinityCacheStats{
		Enabled:       setting.Enabled,
		Total:         total,
		Unknown:       unknown,
		ByRuleName:    byRuleName,
		CacheCapacity: mainCap,
		CacheAlgo:     mainAlgo,
	}
}

func ClearChannelAffinityCacheAll() int {
	cache := getChannelAffinityCache()
	keys, err := cache.Keys()
	if err != nil {
		common.SysError(fmt.Sprintf("channel affinity cache list keys failed: err=%v", err))
		keys = nil
	}
	if len(keys) > 0 {
		if _, err := cache.DeleteMany(keys); err != nil {
			common.SysError(fmt.Sprintf("channel affinity cache delete many failed: err=%v", err))
		}
	}
	return len(keys)
}

func ClearChannelAffinityCacheByRuleName(ruleName string) (int, error) {
	ruleName = strings.TrimSpace(ruleName)
	if ruleName == "" {
		return 0, fmt.Errorf("rule_name 不能为空")
	}

	setting := operation_setting.GetChannelAffinitySetting()
	if setting == nil {
		return 0, fmt.Errorf("channel_affinity_setting 未初始化")
	}

	var matchedRule *operation_setting.ChannelAffinityRule
	for i := range setting.Rules {
		r := &setting.Rules[i]
		if strings.TrimSpace(r.Name) != ruleName {
			continue
		}
		matchedRule = r
		break
	}
	if matchedRule == nil {
		if ruleName == BuiltInAffinityRuleAutoSession || ruleName == BuiltInAffinityRuleResponsesChain {
			matchedRule = &operation_setting.ChannelAffinityRule{
				Name:              ruleName,
				IncludeRuleName:   true,
				IncludeUsingGroup: true,
			}
		} else {
			return 0, fmt.Errorf("未知规则名称")
		}
	}
	if !matchedRule.IncludeRuleName {
		return 0, fmt.Errorf("该规则未启用 include_rule_name，无法按规则清空缓存")
	}

	cache := getChannelAffinityCache()
	deleted, err := cache.DeleteByPrefix(ruleName)
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

func matchAnyRegexCached(patterns []string, s string) bool {
	if len(patterns) == 0 || s == "" {
		return false
	}
	for _, pattern := range patterns {
		if pattern == "" {
			continue
		}
		re, ok := channelAffinityRegexCache.Load(pattern)
		if !ok {
			compiled, err := regexp.Compile(pattern)
			if err != nil {
				continue
			}
			re = compiled
			channelAffinityRegexCache.Store(pattern, re)
		}
		if re.(*regexp.Regexp).MatchString(s) {
			return true
		}
	}
	return false
}

func matchAnyIncludeFold(patterns []string, s string) bool {
	if len(patterns) == 0 || s == "" {
		return false
	}
	sLower := strings.ToLower(s)
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.Contains(sLower, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

func extractChannelAffinityValue(c *gin.Context, src operation_setting.ChannelAffinityKeySource, readBody func() []byte) string {
	switch src.Type {
	case "context_int":
		if src.Key == "" {
			return ""
		}
		v := c.GetInt(src.Key)
		if v <= 0 {
			return ""
		}
		return strconv.Itoa(v)
	case "context_string":
		if src.Key == "" {
			return ""
		}
		return strings.TrimSpace(c.GetString(src.Key))
	case "header":
		headerName := strings.TrimSpace(src.Key)
		if headerName == "" {
			headerName = strings.TrimSpace(src.Path)
		}
		return extractHeaderAffinityValue(c, headerName)
	case "gjson":
		if src.Path == "" {
			return ""
		}
		body := readBody()
		if len(body) == 0 {
			return ""
		}
		res := gjson.GetBytes(body, src.Path)
		if !res.Exists() {
			return ""
		}
		if src.Path == "metadata.user_id" {
			return extractMetadataUserIDValue(res)
		}
		if slices.Contains(sessionBodyFields, src.Path) && res.Type != gjson.String && res.Type != gjson.Number {
			return ""
		}
		switch res.Type {
		case gjson.String, gjson.Number, gjson.True, gjson.False:
			return strings.TrimSpace(res.String())
		default:
			return strings.TrimSpace(res.Raw)
		}
	default:
		return ""
	}
}

func buildChannelAffinityCacheKeySuffix(rule operation_setting.ChannelAffinityRule, usingGroup string, affinityValue string) string {
	parts := make([]string, 0, 3)
	if rule.IncludeRuleName && rule.Name != "" {
		parts = append(parts, rule.Name)
	}
	if rule.IncludeUsingGroup && usingGroup != "" {
		parts = append(parts, usingGroup)
	}
	parts = append(parts, affinityValue)
	return strings.Join(parts, ":")
}

func setChannelAffinityContext(c *gin.Context, meta channelAffinityMeta) {
	c.Set(ginKeyChannelAffinityMeta, meta)
}

func getChannelAffinityMeta(c *gin.Context) (channelAffinityMeta, bool) {
	if c == nil {
		return channelAffinityMeta{}, false
	}
	anyMeta, ok := c.Get(ginKeyChannelAffinityMeta)
	if !ok {
		return channelAffinityMeta{}, false
	}
	meta, ok := anyMeta.(channelAffinityMeta)
	if !ok {
		return channelAffinityMeta{}, false
	}
	return meta, true
}

func GetChannelAffinityStatsContext(c *gin.Context) (ChannelAffinityStatsContext, bool) {
	if c == nil {
		return ChannelAffinityStatsContext{}, false
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok {
		return ChannelAffinityStatsContext{}, false
	}
	ruleName := strings.TrimSpace(meta.RuleName)
	keyFp := strings.TrimSpace(meta.KeyFingerprint)
	usingGroup := strings.TrimSpace(meta.UsingGroup)
	if ruleName == "" || keyFp == "" {
		return ChannelAffinityStatsContext{}, false
	}
	ttlSeconds := int64(meta.TTLSeconds)
	if ttlSeconds <= 0 {
		return ChannelAffinityStatsContext{}, false
	}
	return ChannelAffinityStatsContext{
		RuleName:       ruleName,
		UsingGroup:     usingGroup,
		KeyFingerprint: keyFp,
		TTLSeconds:     ttlSeconds,
	}, true
}

func affinityFingerprint(s string) string {
	if s == "" {
		return ""
	}
	hex := common.Sha1([]byte(s))
	if len(hex) >= 8 {
		return hex[:8]
	}
	return hex
}

func buildChannelAffinityKeyHint(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if len(s) <= 12 {
		return s
	}
	return s[:4] + "..." + s[len(s)-4:]
}

func buildResponsesChainCacheKey(c *gin.Context, usingGroup string, responseID string) string {
	responseID = strings.TrimSpace(responseID)
	if responseID == "" {
		return ""
	}
	scope := scopedSessionValue(c, responseID)
	if scope == "" {
		return ""
	}
	rule := operation_setting.ChannelAffinityRule{
		Name:              BuiltInAffinityRuleResponsesChain,
		IncludeRuleName:   true,
		IncludeUsingGroup: true,
	}
	suffix := buildChannelAffinityCacheKeySuffix(rule, usingGroup, scope)
	return channelAffinityCacheNamespace + ":" + suffix
}

func SetChannelAffinityResponsesResponseID(c *gin.Context, responseID string) {
	if c == nil {
		return
	}
	responseID = strings.TrimSpace(responseID)
	if responseID == "" {
		return
	}
	c.Set(ginKeyResponsesResponseID, responseID)
}

func RecordChannelAffinityDiagnostic(c *gin.Context, reason string, boundChannelID int, ruleNameOpt ...string) {
	if c == nil || strings.TrimSpace(reason) == "" {
		return
	}
	diag := map[string]interface{}{
		"reason": strings.TrimSpace(reason),
	}
	if boundChannelID > 0 {
		diag["bound_channel_id"] = boundChannelID
	}
	if meta, ok := getChannelAffinityMeta(c); ok {
		if meta.RuleName != "" {
			diag["rule_name"] = meta.RuleName
		}
		if meta.UsingGroup != "" {
			diag["using_group"] = meta.UsingGroup
		}
		if meta.KeySourceType != "" {
			diag["key_source"] = meta.KeySourceType
		}
		if meta.KeySourceKey != "" {
			diag["key_key"] = meta.KeySourceKey
		}
		if meta.KeySourcePath != "" {
			diag["key_path"] = meta.KeySourcePath
		}
		if meta.KeyFingerprint != "" {
			diag["key_fp"] = meta.KeyFingerprint
		}
	}
	if len(ruleNameOpt) > 0 && strings.TrimSpace(ruleNameOpt[0]) != "" {
		diag["rule_name"] = strings.TrimSpace(ruleNameOpt[0])
	}
	c.Set(ginKeyChannelAffinityDiag, diag)
}

func clearChannelAffinityDiagnostic(c *gin.Context) {
	if c == nil {
		return
	}
	c.Set(ginKeyChannelAffinityDiag, nil)
}

func resolveAffinityTTLSeconds(ruleTTL int, setting *operation_setting.ChannelAffinitySetting) int {
	if ruleTTL > 0 {
		return ruleTTL
	}
	if setting != nil && setting.DefaultTTLSeconds > 0 {
		return setting.DefaultTTLSeconds
	}
	return 3600
}

func lookupAffinityKey(
	c *gin.Context,
	rule operation_setting.ChannelAffinityRule,
	setting *operation_setting.ChannelAffinitySetting,
	usingGroup string,
	modelName string,
	path string,
	affinityValue string,
	usedSource operation_setting.ChannelAffinityKeySource,
	skipRetry bool,
) (int, bool) {
	if usedSource.Type == "header" || (usedSource.Type == "gjson" && slices.Contains(sessionBodyFields, usedSource.Path)) {
		affinityValue = scopedSessionValue(c, affinityValue)
		if affinityValue == "" {
			RecordChannelAffinityDiagnostic(c, AffinityDiagKeyMissing, 0, rule.Name)
			return 0, false
		}
	}
	ttlSeconds := resolveAffinityTTLSeconds(rule.TTLSeconds, setting)
	cacheKeySuffix := buildChannelAffinityCacheKeySuffix(rule, usingGroup, affinityValue)
	cache := getChannelAffinityCache()
	// Treat the entire suffix as opaque, even when a session begins with the namespace.
	cacheKey := channelAffinityCacheNamespace + ":" + cacheKeySuffix
	meta := channelAffinityMeta{
		BaseCacheKey:     cacheKey,
		CacheKey:         cacheKey,
		TTLSeconds:       ttlSeconds,
		RuleName:         rule.Name,
		SkipRetry:        skipRetry,
		RecordSuppressed: false,
		KeySourceType:    strings.TrimSpace(usedSource.Type),
		KeySourceKey:     strings.TrimSpace(usedSource.Key),
		KeySourcePath:    strings.TrimSpace(usedSource.Path),
		KeyHint:          buildChannelAffinityKeyHint(affinityValue),
		KeyFingerprint:   affinityFingerprint(affinityValue),
		UsingGroup:       usingGroup,
		ModelName:        modelName,
		RequestPath:      path,
	}
	setChannelAffinityContext(c, meta)

	binding, found, err := cache.Get(cacheKey)
	if err != nil {
		common.SysError(fmt.Sprintf("channel affinity cache get failed: err=%v", err))
		RecordChannelAffinityDiagnostic(c, AffinityDiagCacheMiss, 0)
		return 0, false
	}
	if found && binding.ChannelID > 0 {
		meta.Binding = binding
		setChannelAffinityContext(c, meta)
		return binding.ChannelID, true
	}
	RecordChannelAffinityDiagnostic(c, AffinityDiagCacheMiss, 0)
	return 0, false
}

func GetPreferredChannelByAffinity(c *gin.Context, modelName string, usingGroup string) (int, bool) {
	setting := operation_setting.GetChannelAffinitySetting()
	if c == nil || setting == nil || !setting.Enabled {
		return 0, false
	}
	// Disk-backed requests must not be read into memory separately for each
	// configured source. Keep the bytes only for the duration of this lookup.
	readBody := sync.OnceValue(func() []byte { return readAffinityBodyBytes(c) })
	path := ""
	if c != nil && c.Request != nil && c.Request.URL != nil {
		path = c.Request.URL.Path
	}
	// Counting does not populate a prompt cache or own a generation session.
	if path == relayconstant.ClaudeCountTokensPath {
		return 0, false
	}
	userAgent := ""
	if c != nil && c.Request != nil {
		userAgent = c.Request.UserAgent()
	}

	// Stateful OpenAI Responses requests carrying previous_response_id must land
	// on the channel that owns the prior response whenever we recorded it.
	autoSession := setting.AutoSessionFallbackEnabled && isAutoSessionFallbackPath(path)
	if autoSession && isResponsesAffinityPath(path) {
		previous := gjson.GetBytes(readBody(), "previous_response_id")
		if prevRespID := strings.TrimSpace(previous.String()); previous.Type == gjson.String && prevRespID != "" {
			if chainKey := buildResponsesChainCacheKey(c, usingGroup, prevRespID); chainKey != "" {
				cache := getChannelAffinityCache()
				if binding, found, err := cache.Get(chainKey); err == nil && found && binding.ChannelID > 0 {
					ttlSeconds := resolveAffinityTTLSeconds(0, setting)
					setChannelAffinityContext(c, channelAffinityMeta{
						BaseCacheKey:     chainKey,
						CacheKey:         chainKey,
						TTLSeconds:       ttlSeconds,
						RuleName:         BuiltInAffinityRuleResponsesChain,
						SkipRetry:        false,
						RecordSuppressed: true, // A previous response always belongs to its creator.
						Binding:          binding,
						KeySourceType:    "previous_response_id",
						KeySourcePath:    "previous_response_id",
						KeyHint:          buildChannelAffinityKeyHint(scopedSessionValue(c, prevRespID)),
						KeyFingerprint:   affinityFingerprint(scopedSessionValue(c, prevRespID)),
						UsingGroup:       usingGroup,
						ModelName:        modelName,
						RequestPath:      path,
					})
					return binding.ChannelID, true
				}
			}
		}
	}

	var firstMatchedRule, firstMatchedFallbackRule, prefixRule *operation_setting.ChannelAffinityRule
	valueRejected := false
	for i := range setting.Rules {
		rule := setting.Rules[i]
		if !matchAnyRegexCached(rule.ModelRegex, modelName) {
			continue
		}
		if len(rule.PathRegex) > 0 && !matchAnyRegexCached(rule.PathRegex, path) {
			continue
		}
		if len(rule.UserAgentInclude) > 0 && !matchAnyIncludeFold(rule.UserAgentInclude, userAgent) {
			continue
		}
		if firstMatchedRule == nil {
			firstMatchedRule = &setting.Rules[i]
		}
		if firstMatchedFallbackRule == nil && strings.TrimSpace(rule.ValueRegex) == "" {
			firstMatchedFallbackRule = &setting.Rules[i]
		}
		var affinityValue string
		var usedSource operation_setting.ChannelAffinityKeySource
		smartClaude := false
		if strings.HasPrefix(modelName, "claude-") && healthRoutingActive() {
			_, _, smartClaude = routeinsight.SnapshotState()
		}
		missingClaudeSession := false
		for _, src := range rule.KeySources {
			// A shared account can carry many concurrent conversations. Only
			// bypass the account fallback after a missing Claude session key;
			// an explicit account-first rule still takes precedence.
			if missingClaudeSession && src.Type == "context_int" && src.Key == string(constant.ContextKeyUserId) {
				continue
			}
			// A fingerprint is weaker than any explicit session identifier,
			// including headers handled by automatic fallback for older rules.
			if src.Type == "prompt_prefix" {
				if prefixRule == nil {
					prefixRule = &setting.Rules[i]
				}
				continue
			}
			sessionID := (smartClaude || autoSession) && strings.HasPrefix(modelName, "claude-") && src.Type == "gjson" && src.Path == "metadata.user_id"
			affinityValue = extractChannelAffinityValue(c, src, readBody)
			if affinityValue != "" {
				usedSource = src
				break
			}
			if sessionID {
				missingClaudeSession = true
			}
		}
		if affinityValue == "" {
			continue
		}
		if rule.ValueRegex != "" && !matchAnyRegexCached([]string{rule.ValueRegex}, affinityValue) {
			valueRejected = true
			continue
		}
		return lookupAffinityKey(c, rule, setting, usingGroup, modelName, path, affinityValue, usedSource, rule.SkipRetryOnFailure)
	}

	// An explicit value rejected by a rule is not a missing session key.
	// Do not let automatic extraction re-introduce the rejected value.
	if !valueRejected {
		fallbackRule := operation_setting.ChannelAffinityRule{
			Name: BuiltInAffinityRuleAutoSession, IncludeRuleName: true, IncludeUsingGroup: true,
		}
		if firstMatchedFallbackRule != nil {
			fallbackRule = *firstMatchedFallbackRule
		}
		if autoSession {
			if value, src := extractAutoSessionFallback(c, readBody); value != "" {
				return lookupAffinityKey(c, fallbackRule, setting, usingGroup, modelName, path, value, src, fallbackRule.SkipRetryOnFailure)
			}
		}
		if prefixRule != nil || autoSession {
			if prefixRule != nil {
				fallbackRule = *prefixRule
			}
			value := promptPrefixFingerprint(affinityIdentityScope(c), readBody())
			if value != "" && (fallbackRule.ValueRegex == "" || matchAnyRegexCached([]string{fallbackRule.ValueRegex}, value)) {
				return lookupAffinityKey(c, fallbackRule, setting, usingGroup, modelName, path, value, operation_setting.ChannelAffinityKeySource{Type: "prompt_prefix"}, false)
			}
		}
	}

	if firstMatchedRule != nil {
		RecordChannelAffinityDiagnostic(c, AffinityDiagKeyMissing, 0, firstMatchedRule.Name)
	} else {
		RecordChannelAffinityDiagnostic(c, AffinityDiagNoRuleMatched, 0)
	}
	return 0, false
}

// GetChannelAffinityKeyStickyScope returns a session-scoped key and TTL for
// multi-key channels so key stickiness aligns with channel affinity instead of
// rotating keys every 60 seconds across active conversations.
func GetChannelAffinityKeyStickyScope(c *gin.Context) (string, int, bool) {
	if c == nil {
		return "", 0, false
	}
	setting := operation_setting.GetChannelAffinitySetting()
	if setting == nil || !setting.Enabled {
		return "", 0, false
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok || strings.TrimSpace(meta.CacheKey) == "" {
		return "", 0, false
	}
	return meta.CacheKey, resolveAffinityTTLSeconds(meta.TTLSeconds, setting), true
}

func ShouldSkipRetryAfterChannelAffinityFailure(c *gin.Context, errOpt ...*types.NewAPIError) bool {
	if c == nil {
		return false
	}

	shouldSkip := false
	if v, ok := c.Get(ginKeyChannelAffinitySkipRetry); ok {
		if b, ok := v.(bool); ok {
			shouldSkip = b
		}
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok {
		return shouldSkip
	}
	if !shouldSkip {
		shouldSkip = meta.AffinityUsed && meta.SkipRetry
	}
	if !shouldSkip {
		return false
	}

	var err *types.NewAPIError
	if len(errOpt) > 0 {
		err = errOpt[0]
	}
	if !meta.AffinityUsed || err == nil || !IsTemporaryUpstreamError(err) {
		return true
	}

	if common.DebugEnabled {
		common.SysLog(fmt.Sprintf(
			"channel affinity retry skip bypassed: rule=%s status=%d error_code=%s",
			meta.RuleName,
			err.StatusCode,
			err.GetErrorCode(),
		))
	}
	return false
}

func MarkChannelAffinityUsed(c *gin.Context, selectedGroup string, channelID int) {
	if c == nil || channelID <= 0 {
		return
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok {
		return
	}
	meta.AffinityUsed = true
	setChannelAffinityContext(c, meta)
	clearChannelAffinityDiagnostic(c)
	c.Set(ginKeyChannelAffinitySkipRetry, meta.SkipRetry)
	// The affinity attempt consumes budget, but visits no normal priority tier.
	// Store index+1 to distinguish the first group from an absent marker. Legacy
	// auto affinity can bind a later group without advancing normal group selection.
	c.Set(ginKeyChannelAffinityRetryIndex, common.GetContextKeyInt(c, constant.ContextKeyAutoGroupIndex)+1)
	info := map[string]interface{}{
		"reason":         meta.RuleName,
		"rule_name":      meta.RuleName,
		"using_group":    meta.UsingGroup,
		"selected_group": selectedGroup,
		"model":          meta.ModelName,
		"request_path":   meta.RequestPath,
		"channel_id":     channelID,
		"key_source":     meta.KeySourceType,
		"key_key":        meta.KeySourceKey,
		"key_path":       meta.KeySourcePath,
		"key_hint":       meta.KeyHint,
		"key_fp":         meta.KeyFingerprint,
	}
	c.Set(ginKeyChannelAffinityLogInfo, info)
}

// ReconcilePreselectedAffinity runs before the first real upstream attempt.
// A channel changed during admission did not consume an affinity attempt.
// Keep the binding key so a successful replacement can still be recorded.
func ReconcilePreselectedAffinity(c *gin.Context, channelID int) {
	log := c.GetStringMap(ginKeyChannelAffinityLogInfo)
	if log == nil || log["channel_id"] == channelID {
		return
	}
	prevChannelID, _ := log["channel_id"].(int)
	if meta, ok := getChannelAffinityMeta(c); ok {
		meta.AffinityUsed = false
		setChannelAffinityContext(c, meta)
	}
	c.Set(ginKeyChannelAffinityLogInfo, nil)
	c.Set(ginKeyChannelAffinitySkipRetry, false)
	c.Set(ginKeyChannelAffinityRetryIndex, 0)
	if existingDiag, ok := c.Get(ginKeyChannelAffinityDiag); !ok || existingDiag == nil {
		RecordChannelAffinityDiagnostic(c, AffinityDiagReconciledReplaced, prevChannelID)
	}
}

func AppendChannelAffinityAdminInfo(c *gin.Context, adminInfo map[string]interface{}) {
	if c == nil || adminInfo == nil {
		return
	}
	if anyInfo, ok := c.Get(ginKeyChannelAffinityLogInfo); ok && anyInfo != nil {
		adminInfo["channel_affinity"] = anyInfo
		return
	}
	if anyDiag, ok := c.Get(ginKeyChannelAffinityDiag); ok && anyDiag != nil {
		adminInfo["channel_affinity_miss"] = anyDiag
	}
}

// Failed upstream attempts release only the current session. Client disconnects,
// local delivery failures and pre-execution capacity refusals retain affinity.
func ShouldReleaseChannelAffinityOnFailure(info *relaycommon.RelayInfo, err *types.NewAPIError) bool {
	if err != nil && (types.ClassifyFailure(err) == types.FailureClientCanceled || RelayErrorSource(err) == "local") {
		return false
	}
	if info != nil && info.StreamStatus != nil {
		status := info.StreamStatus
		switch status.EndReason {
		case relaycommon.StreamEndReasonClientGone, relaycommon.StreamEndReasonPingFail:
			return false
		case relaycommon.StreamEndReasonTimeout, relaycommon.StreamEndReasonScannerErr, relaycommon.StreamEndReasonEOF:
			if !status.IsSuccessful() || err != nil {
				return true
			}
		}
	}
	return IsGatewayFailure(err)
}

// SwitchChannelAffinityToModelScope isolates the current request onto a
// model-scoped secondary key under the same rule/group/session prefix so an
// auxiliary model (e.g. haiku) or retired model never overwrites a healthy
// session binding held for other models, while still keeping stickiness for
// this model.
func SwitchChannelAffinityToModelScope(c *gin.Context, modelName string) (int, bool) {
	if c == nil {
		return 0, false
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok {
		return 0, false
	}
	if meta.RecordSuppressed {
		return 0, false
	}
	baseKey := meta.BaseCacheKey
	if baseKey == "" {
		baseKey = meta.CacheKey
	}
	model := strings.TrimSpace(modelName)
	if baseKey == "" || model == "" {
		return 0, false
	}
	modelKey := baseKey + ":model:" + model
	meta.BaseCacheKey = baseKey
	meta.CacheKey = modelKey
	meta.AffinityUsed = false
	meta.RecordSuppressed = false
	meta.Binding = affinityBinding{}
	meta.OwnsProvisional = false
	setChannelAffinityContext(c, meta)

	binding, found, err := getChannelAffinityCache().Get(modelKey)
	if err != nil {
		common.SysError(fmt.Sprintf("channel affinity model-scope cache get failed: err=%v", err))
		return 0, false
	}
	if found && binding.ChannelID > 0 {
		meta.Binding = binding
		setChannelAffinityContext(c, meta)
		return binding.ChannelID, true
	}
	return 0, false
}

// SuppressChannelAffinityRecord prevents a single-turn capability/tier fallback
// from overwriting or releasing an existing healthy session affinity binding.
func SuppressChannelAffinityRecord(c *gin.Context) {
	if c == nil {
		return
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok {
		return
	}
	meta.RecordSuppressed = true
	setChannelAffinityContext(c, meta)
}

// ResponsesAffinityKeySlot exposes the recorded key only to the owning
// channel. The normal key selector still checks cooldown and disabled keys.
func ResponsesAffinityKeySlot(c *gin.Context, channelID int) int {
	meta, ok := getChannelAffinityMeta(c)
	if !ok || meta.Binding.ChannelID != channelID {
		return 0
	}
	return meta.Binding.KeySlot
}

// BindChannelAffinityProvisional returns true only if another request won
// the first-turn race. The caller must revalidate that winner before use.
func BindChannelAffinityProvisional(c *gin.Context, channelID int) bool {
	if c == nil || channelID <= 0 {
		return false
	}
	setting := operation_setting.GetChannelAffinitySetting()
	if setting == nil || !setting.Enabled {
		return false
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok || meta.CacheKey == "" || meta.RecordSuppressed || meta.Binding.ChannelID > 0 {
		return false
	}
	ttl := min(time.Duration(resolveAffinityTTLSeconds(meta.TTLSeconds, setting))*time.Second, provisionalAffinityMaxTTL)
	binding := affinityBinding{ChannelID: channelID, Revision: common.GetUUID(), Provisional: true}
	installed, err := getChannelAffinityCache().SetNXWithTTL(meta.CacheKey, binding, ttl)
	if err != nil {
		common.SysError(fmt.Sprintf("channel affinity provisional bind failed: err=%v", err))
		return false
	}
	if installed {
		meta.Binding = binding
		meta.OwnsProvisional = true
		setChannelAffinityContext(c, meta)
	}
	return !installed
}

func ReleaseProvisionalChannelAffinity(c *gin.Context, channelID int) {
	if c == nil {
		return
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok || !meta.OwnsProvisional || (channelID > 0 && meta.Binding.ChannelID != channelID) {
		return
	}
	releaseAffinityBinding(c, meta)
}

func releaseAffinityBinding(c *gin.Context, meta channelAffinityMeta) {
	if _, err := cachex.DeleteIfEqual(getChannelAffinityCache(), meta.CacheKey, meta.Binding); err != nil {
		common.SysError(fmt.Sprintf("channel affinity cache release failed: err=%v", err))
	}
	meta.Binding = affinityBinding{}
	meta.OwnsProvisional = false
	setChannelAffinityContext(c, meta)
}

// A late failure may only release the exact binding this request observed.
// A sibling following a provisional binding never owns its cleanup.
func ReleaseChannelAffinityOnFailure(c *gin.Context, channelID int) {
	if c == nil || channelID <= 0 {
		return
	}
	meta, ok := getChannelAffinityMeta(c)
	if !ok || meta.RecordSuppressed || meta.Binding.ChannelID != channelID || (meta.Binding.Provisional && !meta.OwnsProvisional) {
		return
	}
	releaseAffinityBinding(c, meta)
}

func RecordChannelAffinity(c *gin.Context, channelID int) {
	if channelID <= 0 || c == nil || c.Writer == nil || !RequestSucceeded(c) {
		return
	}
	setting := operation_setting.GetChannelAffinitySetting()
	if setting == nil || !setting.Enabled {
		return
	}
	if successChannelID := common.GetContextKeyInt(c, constant.ContextKeyChannelId); successChannelID > 0 {
		channelID = successChannelID
	}
	meta, hasMeta := getChannelAffinityMeta(c)
	if setting.AutoSessionFallbackEnabled && c.Request != nil && c.Request.URL != nil && isResponsesAffinityPath(c.Request.URL.Path) {
		if respID := c.GetString(ginKeyResponsesResponseID); respID != "" {
			usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
			if meta.UsingGroup != "" {
				usingGroup = meta.UsingGroup
			}
			if chainKey := buildResponsesChainCacheKey(c, usingGroup, respID); chainKey != "" {
				ttl := time.Duration(resolveAffinityTTLSeconds(0, setting)) * time.Second
				owner := affinityBinding{ChannelID: channelID, Revision: common.GetUUID()}
				if common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey) {
					if idx, ok := common.GetContextKeyType[int](c, constant.ContextKeyChannelMultiKeyIndex); ok && idx >= 0 {
						owner.KeySlot = idx + 1
					}
				}
				if _, err := getChannelAffinityCache().SetNXWithTTL(chainKey, owner, ttl); err != nil {
					common.SysError(fmt.Sprintf("channel affinity responses chain set failed: err=%v", err))
				}
			}
		}
	}
	if !hasMeta || meta.RecordSuppressed || meta.CacheKey == "" {
		return
	}
	next := affinityBinding{ChannelID: channelID, Revision: common.GetUUID()}
	ttl := time.Duration(resolveAffinityTTLSeconds(meta.TTLSeconds, setting)) * time.Second
	cache := getChannelAffinityCache()
	var err error
	saved := true
	if setting.SwitchOnSuccess {
		err = cache.SetWithTTL(meta.CacheKey, next, ttl)
	} else if meta.Binding.ChannelID == channelID {
		saved, err = cachex.SetIfAbsentOrEqualWithTTL(cache, meta.CacheKey, meta.Binding, next, ttl)
	} else {
		saved, err = cache.SetNXWithTTL(meta.CacheKey, next, ttl)
	}
	if err != nil {
		common.SysError(fmt.Sprintf("channel affinity cache set failed: err=%v", err))
		return
	}
	if saved {
		meta.Binding = next
		meta.OwnsProvisional = false
		setChannelAffinityContext(c, meta)
	}
}

type ChannelAffinityUsageCacheStats struct {
	RuleName            string `json:"rule_name"`
	UsingGroup          string `json:"using_group"`
	KeyFingerprint      string `json:"key_fp"`
	CachedTokenRateMode string `json:"cached_token_rate_mode"`

	Hit           int64 `json:"hit"`
	Total         int64 `json:"total"`
	WindowSeconds int64 `json:"window_seconds"`

	PromptTokens         int64 `json:"prompt_tokens"`
	CompletionTokens     int64 `json:"completion_tokens"`
	TotalTokens          int64 `json:"total_tokens"`
	CachedTokens         int64 `json:"cached_tokens"`
	PromptCacheHitTokens int64 `json:"prompt_cache_hit_tokens"`
	LastSeenAt           int64 `json:"last_seen_at"`
}

type ChannelAffinityUsageCacheCounters struct {
	CachedTokenRateMode string `json:"cached_token_rate_mode"`

	Hit           int64 `json:"hit"`
	Total         int64 `json:"total"`
	WindowSeconds int64 `json:"window_seconds"`

	PromptTokens         int64 `json:"prompt_tokens"`
	CompletionTokens     int64 `json:"completion_tokens"`
	TotalTokens          int64 `json:"total_tokens"`
	CachedTokens         int64 `json:"cached_tokens"`
	PromptCacheHitTokens int64 `json:"prompt_cache_hit_tokens"`
	LastSeenAt           int64 `json:"last_seen_at"`
}

var channelAffinityUsageCacheStatsLocks [64]sync.Mutex

// ObserveChannelAffinityUsageCacheByRelayFormat records usage cache stats with a stable rate mode derived from relay format.
func ObserveChannelAffinityUsageCacheByRelayFormat(c *gin.Context, usage *dto.Usage, relayFormat types.RelayFormat) {
	ObserveChannelAffinityUsageCacheFromContext(c, usage, cachedTokenRateModeByRelayFormat(relayFormat))
}

func ObserveChannelAffinityUsageCacheByRelayInfo(c *gin.Context, usage *dto.Usage, info *relaycommon.RelayInfo) {
	format := info.GetFinalRequestRelayFormat()
	if IsClaudeUsageSemantic(info, usage) {
		format = types.RelayFormatClaude
	} else if format == types.RelayFormatClaude {
		format = types.RelayFormatOpenAI
	}
	ObserveChannelAffinityUsageCacheByRelayFormat(c, usage, format)
}

func ObserveChannelAffinityUsageCacheFromContext(c *gin.Context, usage *dto.Usage, cachedTokenRateMode string) {
	statsCtx, ok := GetChannelAffinityStatsContext(c)
	if !ok {
		return
	}
	observeChannelAffinityUsageCache(statsCtx, usage, cachedTokenRateMode)
}

func GetChannelAffinityUsageCacheStats(ruleName, usingGroup, keyFp string) ChannelAffinityUsageCacheStats {
	ruleName = strings.TrimSpace(ruleName)
	usingGroup = strings.TrimSpace(usingGroup)
	keyFp = strings.TrimSpace(keyFp)

	entryKey := channelAffinityUsageCacheEntryKey(ruleName, usingGroup, keyFp)
	if entryKey == "" {
		return ChannelAffinityUsageCacheStats{
			RuleName:       ruleName,
			UsingGroup:     usingGroup,
			KeyFingerprint: keyFp,
		}
	}

	cache := getChannelAffinityUsageCacheStatsCache()
	v, found, err := cache.Get(entryKey)
	if err != nil || !found {
		return ChannelAffinityUsageCacheStats{
			RuleName:       ruleName,
			UsingGroup:     usingGroup,
			KeyFingerprint: keyFp,
		}
	}
	return ChannelAffinityUsageCacheStats{
		CachedTokenRateMode:  v.CachedTokenRateMode,
		RuleName:             ruleName,
		UsingGroup:           usingGroup,
		KeyFingerprint:       keyFp,
		Hit:                  v.Hit,
		Total:                v.Total,
		WindowSeconds:        v.WindowSeconds,
		PromptTokens:         v.PromptTokens,
		CompletionTokens:     v.CompletionTokens,
		TotalTokens:          v.TotalTokens,
		CachedTokens:         v.CachedTokens,
		PromptCacheHitTokens: v.PromptCacheHitTokens,
		LastSeenAt:           v.LastSeenAt,
	}
}

func observeChannelAffinityUsageCache(statsCtx ChannelAffinityStatsContext, usage *dto.Usage, cachedTokenRateMode string) {
	entryKey := channelAffinityUsageCacheEntryKey(statsCtx.RuleName, statsCtx.UsingGroup, statsCtx.KeyFingerprint)
	if entryKey == "" {
		return
	}

	windowSeconds := statsCtx.TTLSeconds
	if windowSeconds <= 0 {
		return
	}

	cache := getChannelAffinityUsageCacheStatsCache()
	ttl := time.Duration(windowSeconds) * time.Second

	lock := channelAffinityUsageCacheStatsLock(entryKey)
	lock.Lock()
	defer lock.Unlock()

	prev, found, err := cache.Get(entryKey)
	if err != nil {
		return
	}
	next := prev
	if !found {
		next = ChannelAffinityUsageCacheCounters{}
	}
	currentMode := normalizeCachedTokenRateMode(cachedTokenRateMode)
	if currentMode != "" {
		if next.CachedTokenRateMode == "" {
			next.CachedTokenRateMode = currentMode
		} else if next.CachedTokenRateMode != currentMode && next.CachedTokenRateMode != cacheTokenRateModeMixed {
			next.CachedTokenRateMode = cacheTokenRateModeMixed
		}
	}
	next.Total++
	hit, cachedTokens, promptCacheHitTokens := usageCacheSignals(usage)
	if hit {
		next.Hit++
	}
	next.WindowSeconds = windowSeconds
	next.LastSeenAt = time.Now().Unix()
	next.CachedTokens += cachedTokens
	next.PromptCacheHitTokens += promptCacheHitTokens
	next.PromptTokens += int64(usagePromptTokens(usage))
	next.CompletionTokens += int64(usageCompletionTokens(usage))
	next.TotalTokens += int64(usageTotalTokens(usage))
	_ = cache.SetWithTTL(entryKey, next, ttl)
}

func normalizeCachedTokenRateMode(mode string) string {
	switch mode {
	case cacheTokenRateModeCachedOverPrompt:
		return cacheTokenRateModeCachedOverPrompt
	case cacheTokenRateModeCachedOverPromptPlusCached:
		return cacheTokenRateModeCachedOverPromptPlusCached
	case cacheTokenRateModeMixed:
		return cacheTokenRateModeMixed
	default:
		return ""
	}
}

func cachedTokenRateModeByRelayFormat(relayFormat types.RelayFormat) string {
	switch relayFormat {
	case types.RelayFormatOpenAI, types.RelayFormatOpenAIResponses, types.RelayFormatOpenAIResponsesCompaction:
		return cacheTokenRateModeCachedOverPrompt
	case types.RelayFormatClaude:
		return cacheTokenRateModeCachedOverPromptPlusCached
	default:
		return ""
	}
}

func channelAffinityUsageCacheEntryKey(ruleName, usingGroup, keyFp string) string {
	ruleName = strings.TrimSpace(ruleName)
	usingGroup = strings.TrimSpace(usingGroup)
	keyFp = strings.TrimSpace(keyFp)
	if ruleName == "" || keyFp == "" {
		return ""
	}
	return ruleName + "\n" + usingGroup + "\n" + keyFp
}

func usageCacheSignals(usage *dto.Usage) (hit bool, cachedTokens int64, promptCacheHitTokens int64) {
	if usage == nil {
		return false, 0, 0
	}

	cached := int64(0)
	if usage.PromptTokensDetails.CachedTokens > 0 {
		cached = int64(usage.PromptTokensDetails.CachedTokens)
	} else if usage.InputTokensDetails != nil && usage.InputTokensDetails.CachedTokens > 0 {
		cached = int64(usage.InputTokensDetails.CachedTokens)
	}
	pcht := int64(0)
	if usage.PromptCacheHitTokens > 0 {
		pcht = int64(usage.PromptCacheHitTokens)
	}
	return cached > 0 || pcht > 0, cached, pcht
}

func usagePromptTokens(usage *dto.Usage) int {
	if usage == nil {
		return 0
	}
	if usage.PromptTokens > 0 {
		return usage.PromptTokens
	}
	return usage.InputTokens
}

func usageCompletionTokens(usage *dto.Usage) int {
	if usage == nil {
		return 0
	}
	if usage.CompletionTokens > 0 {
		return usage.CompletionTokens
	}
	return usage.OutputTokens
}

func usageTotalTokens(usage *dto.Usage) int {
	if usage == nil {
		return 0
	}
	if usage.TotalTokens > 0 {
		return usage.TotalTokens
	}
	pt := usagePromptTokens(usage)
	ct := usageCompletionTokens(usage)
	if pt > 0 || ct > 0 {
		return pt + ct
	}
	return 0
}

func getChannelAffinityUsageCacheStatsCache() *cachex.HybridCache[ChannelAffinityUsageCacheCounters] {
	channelAffinityUsageCacheStatsOnce.Do(func() {
		setting := operation_setting.GetChannelAffinitySetting()
		capacity := 100_000
		defaultTTLSeconds := 3600
		if setting != nil {
			if setting.MaxEntries > 0 {
				capacity = setting.MaxEntries
			}
			if setting.DefaultTTLSeconds > 0 {
				defaultTTLSeconds = setting.DefaultTTLSeconds
			}
		}

		channelAffinityUsageCacheStatsCache = cachex.NewHybridCache[ChannelAffinityUsageCacheCounters](cachex.HybridCacheConfig[ChannelAffinityUsageCacheCounters]{
			Namespace: cachex.Namespace(channelAffinityUsageCacheStatsNamespace),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.JSONCodec[ChannelAffinityUsageCacheCounters]{},
			Memory: func() *hot.HotCache[string, ChannelAffinityUsageCacheCounters] {
				return hot.NewHotCache[string, ChannelAffinityUsageCacheCounters](hot.LRU, capacity).
					WithTTL(time.Duration(defaultTTLSeconds) * time.Second).
					WithJanitor().
					Build()
			},
		})
	})
	return channelAffinityUsageCacheStatsCache
}

func resetChannelAffinityUsageCacheStatsForTest() {
	if channelAffinityUsageCacheStatsCache != nil {
		_ = channelAffinityUsageCacheStatsCache.Purge()
	}
	channelAffinityUsageCacheStatsCache = nil
	channelAffinityUsageCacheStatsOnce = sync.Once{}
}

func channelAffinityUsageCacheStatsLock(key string) *sync.Mutex {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	idx := h.Sum32() % uint32(len(channelAffinityUsageCacheStatsLocks))
	return &channelAffinityUsageCacheStatsLocks[idx]
}
