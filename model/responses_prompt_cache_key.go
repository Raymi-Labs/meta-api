package model

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm/clause"
)

// The Root option contains IDs only. No API key or prompt is part of a rule.
// Keep the allowlist separate from affinity: it changes the upstream payload.
const ResponsesPromptCacheKeyOption = "ResponsesPromptCacheKeyRules"

type responsesCacheScope struct {
	TokenID, ChannelID int
	Group, Model       string
}

type responsesCacheScopes map[responsesCacheScope]struct{}

// Serialize an options snapshot with a Root write so a slow reload cannot undo
// a just-committed opt-out. Readers only take the options read lock.
var responsesCacheRulesMu sync.Mutex
var responsesCacheRules responsesCacheScopes

func ResponsesPromptCacheKeyEnabled(tokenID, channelID int, group, model string) bool {
	common.OptionMapRWMutex.RLock()
	_, ok := responsesCacheRules[responsesCacheScope{tokenID, channelID, group, model}]
	common.OptionMapRWMutex.RUnlock()
	return ok
}

func parseResponsesCacheScopes(raw string) (responsesCacheScopes, error) {
	var rules []struct {
		TokenID    int    `json:"token_id"`
		ChannelIDs []int  `json:"channel_ids"`
		Group      string `json:"group"`
		Model      string `json:"model"`
	}
	if len(raw) > 65536 || common.UnmarshalJsonStr(raw, &rules) != nil || rules == nil {
		return nil, errors.New("Responses 缓存键规则必须是 JSON 数组，使用 [] 关闭")
	}
	scopes := make(responsesCacheScopes)
	for i, r := range rules {
		if r.TokenID <= 0 || len(r.ChannelIDs) == 0 || r.Group == "" || r.Model == "" ||
			r.Group != strings.TrimSpace(r.Group) || r.Model != strings.TrimSpace(r.Model) ||
			r.Group == "auto" || strings.ContainsAny(r.Group+r.Model, "*,\x00") {
			return nil, fmt.Errorf("第 %d 条 Responses 缓存键规则需要令牌 ID、渠道 ID、精确分组和模型", i+1)
		}
		for _, id := range r.ChannelIDs {
			if id <= 0 {
				return nil, fmt.Errorf("第 %d 条 Responses 缓存键规则的渠道 ID 无效", i+1)
			}
			scopes[responsesCacheScope{r.TokenID, id, r.Group, r.Model}] = struct{}{}
		}
	}
	return scopes, nil
}

func publishResponsesCacheScopes(raw string, scopes responsesCacheScopes) {
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	changed := common.OptionMap[ResponsesPromptCacheKeyOption] != raw
	common.OptionMap[ResponsesPromptCacheKeyOption] = raw
	responsesCacheRules = scopes
	common.OptionMapRWMutex.Unlock()
	if changed && (raw != "[]" || len(scopes) != 0) {
		common.SysLog(fmt.Sprintf("Responses prompt cache key scopes loaded: %d", len(scopes)))
	}
}

func loadResponsesCacheScopes(options []*Option) {
	for _, o := range options {
		if o.Key != ResponsesPromptCacheKeyOption {
			continue
		}
		scopes, err := parseResponsesCacheScopes(o.Value)
		if err != nil {
			common.SysLog("invalid Responses prompt cache key rules, disabling injection")
			break
		}
		publishResponsesCacheScopes(o.Value, scopes)
		return
	}
	publishResponsesCacheScopes("[]", nil)
}

func updateResponsesCacheScopes(raw string) error {
	scopes, err := parseResponsesCacheScopes(raw)
	if err != nil {
		return err
	}
	responsesCacheRulesMu.Lock()
	defer responsesCacheRulesMu.Unlock()
	option := Option{Key: ResponsesPromptCacheKeyOption, Value: raw}
	if err := DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"key", "value"}),
	}).Create(&option).Error; err != nil {
		return err
	}
	publishResponsesCacheScopes(raw, scopes)
	return nil
}
