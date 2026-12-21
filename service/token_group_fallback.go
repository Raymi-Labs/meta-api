package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// TokenRoutingGroups keeps a concrete preferred group first. Backup groups use
// the existing ordered, user-permitted auto catalog; auto itself grants no access.
func TokenRoutingGroups(userGroup, preferredGroup string, fallback bool) []string {
	if preferredGroup == "" {
		preferredGroup = ResolveTokenGroup(userGroup, preferredGroup)
	}
	if preferredGroup == "auto" {
		return GetUserAutoGroup(userGroup)
	}
	groups := []string{preferredGroup}
	if !fallback {
		return groups
	}
	seen := map[string]bool{preferredGroup: true, "": true, "auto": true}
	for _, group := range GetUserAutoGroup(userGroup) {
		if !seen[group] {
			groups = append(groups, group)
			seen[group] = true
		}
	}
	return groups
}

func UsesPreferredGroupFallback(c *gin.Context, group string) bool {
	return HasTokenRoutingConfig(c) || (group != "auto" && common.GetContextKeyBool(c, constant.ContextKeyTokenAutoGroupFallback))
}

func RequestRoutingGroups(c *gin.Context, preferredGroup string) []string {
	return RequestModelRoutingGroups(c, preferredGroup, c.GetString("original_model"))
}

// Candidate discovery must not advance the request's group state: capacity
// polling needs to revisit a group if its temporary exclusions are removed.
func preferredGroupCandidates(param *RetryParam, filters []model.ChannelFilter) ([]*model.Channel, string, error) {
	groups := RequestModelRoutingGroups(param.Ctx, param.TokenGroup, param.ModelName)
	start := max(0, common.GetContextKeyInt(param.Ctx, constant.ContextKeyAutoGroupIndex))
	for index := range param.routeGroupOrder(groups, start) {
		priorityRetry := 0
		if index == start {
			priorityRetry = param.GetRetry() - common.GetContextKeyInt(param.Ctx, constant.ContextKeyAutoGroupRetryIndex)
			if priorityRetry < 0 {
				priorityRetry = 0
			}
		}
		channels, err := param.candidatesInGroup(groups[index], param.priorityRetry(index, priorityRetry), filters)
		if err != nil || len(channels) > 0 {
			return channels, groups[index], err
		}
	}
	return nil, param.TokenGroup, nil
}

func commitPreferredGroupSelection(param *RetryParam, group string) {
	groups := RequestModelRoutingGroups(param.Ctx, param.TokenGroup, param.ModelName)
	start := max(0, common.GetContextKeyInt(param.Ctx, constant.ContextKeyAutoGroupIndex))
	for index, candidate := range groups {
		if candidate != group {
			continue
		}
		common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroup, group)
		if index < start && param.wasHealthSkipped(group) {
			return
		}
		if index != start {
			param.rememberHealthSkips(groups, start, index)
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupRetryIndex, param.GetRetry())
		}
		common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, index)
		return
	}
}
