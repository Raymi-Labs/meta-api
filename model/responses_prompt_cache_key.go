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
const (
	ResponsesPromptCacheKeyOption = "ResponsesPromptCacheKeyRules"
	ChatPromptCacheKeyOption      = "ChatPromptCacheKeyRules"
)

var promptCacheOptions = [...]string{ResponsesPromptCacheKeyOption, ChatPromptCacheKeyOption}

func isPromptCacheOption(key string) bool {
	return key == ResponsesPromptCacheKeyOption || key == ChatPromptCacheKeyOption
}

type promptCacheScope struct {
	TokenID, ChannelID int
	Group, Model       string
}

type promptCacheScopes map[promptCacheScope]struct{}

// Serialize an options snapshot with a Root write so a slow reload cannot undo
// a just-committed opt-out. Readers only take the options read lock.
var promptCacheRulesMu sync.Mutex
var promptCacheRules = make(map[string]promptCacheScopes)

func ResponsesPromptCacheKeyEnabled(tokenID, channelID int, group, model string) bool {
	return promptCacheKeyEnabled(ResponsesPromptCacheKeyOption, tokenID, channelID, group, model)
}

func ChatPromptCacheKeyEnabled(tokenID, channelID int, group, model string) bool {
	return promptCacheKeyEnabled(ChatPromptCacheKeyOption, tokenID, channelID, group, model)
}

func promptCacheKeyEnabled(key string, tokenID, channelID int, group, model string) bool {
	common.OptionMapRWMutex.RLock()
	_, ok := promptCacheRules[key][promptCacheScope{tokenID, channelID, group, model}]
	common.OptionMapRWMutex.RUnlock()
	return ok
}

func parsePromptCacheScopes(raw string) (promptCacheScopes, error) {
	var rules []struct {
		TokenID    int    `json:"token_id"`
		ChannelIDs []int  `json:"channel_ids"`
		Group      string `json:"group"`
		Model      string `json:"model"`
	}
	if len(raw) > 65536 || common.UnmarshalJsonStr(raw, &rules) != nil || rules == nil {
		return nil, errors.New("缓存键规则必须是 JSON 数组，使用 [] 关闭")
	}
	scopes := make(promptCacheScopes)
	for i, r := range rules {
		if r.TokenID <= 0 || len(r.ChannelIDs) == 0 || r.Group == "" || r.Model == "" ||
			r.Group != strings.TrimSpace(r.Group) || r.Model != strings.TrimSpace(r.Model) ||
			r.Group == "auto" || strings.ContainsAny(r.Group+r.Model, "*,\x00") {
			return nil, fmt.Errorf("第 %d 条 缓存键规则需要令牌 ID、渠道 ID、精确分组和模型", i+1)
		}
		for _, id := range r.ChannelIDs {
			if id <= 0 {
				return nil, fmt.Errorf("第 %d 条 缓存键规则的渠道 ID 无效", i+1)
			}
			scopes[promptCacheScope{r.TokenID, id, r.Group, r.Model}] = struct{}{}
		}
	}
	return scopes, nil
}

func publishPromptCacheScopes(key, raw string, scopes promptCacheScopes) {
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	changed := common.OptionMap[key] != raw
	common.OptionMap[key] = raw
	promptCacheRules[key] = scopes
	common.OptionMapRWMutex.Unlock()
	if changed && (raw != "[]" || len(scopes) != 0) {
		common.SysLog(fmt.Sprintf("%s prompt cache key scopes loaded: %d", strings.TrimSuffix(key, "PromptCacheKeyRules"), len(scopes)))
	}
}

func loadPromptCacheScopes(key string, options []*Option) {
	for _, o := range options {
		if o.Key != key {
			continue
		}
		scopes, err := parsePromptCacheScopes(o.Value)
		if err != nil {
			common.SysLog("invalid " + key + ", disabling injection")
			break
		}
		publishPromptCacheScopes(key, o.Value, scopes)
		return
	}
	publishPromptCacheScopes(key, "[]", nil)
}

func updatePromptCacheScopes(key, raw string) error {
	scopes, err := parsePromptCacheScopes(raw)
	if err != nil {
		return err
	}
	promptCacheRulesMu.Lock()
	defer promptCacheRulesMu.Unlock()
	option := Option{Key: key, Value: raw}
	if err := DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"key", "value"}),
	}).Create(&option).Error; err != nil {
		return err
	}
	publishPromptCacheScopes(key, raw, scopes)
	return nil
}
