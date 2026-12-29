package service

import (
	"iter"
	"math/rand"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

func healthRoutingActive() bool {
	return common.MemoryCacheEnabled && routeinsight.Enabled() && operation_setting.GetRouteRoutingSetting().HealthRoutingEnabled
}

const (
	routeProbeKey    = "route_health_probe"
	routeDeferredKey = "route_health_deferred_groups"
)

type routeProbe struct {
	model   string
	attempt int
	draw    float64
}

// The distributor and capacity admission create separate RetryParams. Only
// starting an upstream attempt advances use_channel, never capacity polling.
func routeProbeDraw(param *RetryParam) float64 {
	attempt := len(param.Ctx.GetStringSlice("use_channel"))
	prev, ok := common.GetContextKeyType[routeProbe](param.Ctx, routeProbeKey)
	if ok && prev.model == param.ModelName && prev.attempt == attempt {
		return prev.draw
	}
	draw := rand.Float64()
	param.Ctx.Set(routeProbeKey, routeProbe{model: param.ModelName, attempt: attempt, draw: draw})
	return draw
}

// LongMessageRoutingEnabled follows the same switches as capacity admission
// and ordered routing. Tracking can start while a fresh snapshot is loading.
func LongMessageRoutingEnabled() bool {
	return healthRoutingActive() && operation_setting.GetChannelConcurrencySetting().Enabled
}

// LongMessageLoadModel shares the probe draw with ordered health routing.
// Probes must retain the original odds even during prolonged pressure.
func (p *RetryParam) LongMessageLoadModel() string {
	if p == nil || !p.LongMessage || p.Ctx == nil || !LongMessageRoutingEnabled() {
		return ""
	}
	if _, _, fresh := routeinsight.SnapshotState(); !fresh || routeProbeDraw(p) < float64(operation_setting.GetRouteRoutingSetting().ProbePercent)/100 {
		return ""
	}
	return p.ModelName
}

type deferredRouteGroup struct {
	model, group string
}

func (p *RetryParam) wasHealthSkipped(group string) bool {
	deferred, _ := common.GetContextKeyType[map[deferredRouteGroup]bool](p.Ctx, routeDeferredKey)
	return deferred[deferredRouteGroup{p.ModelName, group}]
}

// Only a committed selection can defer groups. Candidate reads, including
// speculative retry checks, must not advance the request's routing state.
func (p *RetryParam) rememberHealthSkips(groups []string, start, selected int) {
	if len(p.healthSkipped) == 0 || selected <= start {
		return
	}
	deferred, _ := common.GetContextKeyType[map[deferredRouteGroup]bool](p.Ctx, routeDeferredKey)
	for _, group := range groups[start:selected] {
		if !p.healthSkipped[group] {
			continue
		}
		if deferred == nil {
			deferred = make(map[deferredRouteGroup]bool)
			p.Ctx.Set(routeDeferredKey, deferred)
		}
		deferred[deferredRouteGroup{p.ModelName, group}] = true
	}
}

// Exhaust the forward path before reconsidering groups skipped solely for
// health. Re-read the permitted order and apply the normal filters on both
// passes. Never rewind the retry cursor or replenish the attempt budget.
func (p *RetryParam) routeGroupOrder(groups []string, start int) iter.Seq[int] {
	return func(yield func(int) bool) {
		for i := start; i < len(groups); i++ {
			if !yield(i) {
				return
			}
		}
		deferred, ok := common.GetContextKeyType[map[deferredRouteGroup]bool](p.Ctx, routeDeferredKey)
		if !ok || !healthRoutingActive() {
			return
		}
		for i, group := range groups[:min(start, len(groups))] {
			if deferred[deferredRouteGroup{p.ModelName, group}] && !yield(i) {
				return
			}
		}
	}
}

// routeHealthAvoidSet lists channels the health router skips for this
// attempt. The token's group order, priorities and weights are kept; health
// only moves unhealthy channels behind the rest:
//   - inside a group, an unhealthy channel is skipped while that group still
//     has a non-unhealthy candidate for the model;
//   - a group with no non-unhealthy candidate is skipped entirely when one of
//     the token's later groups has one, so the request goes straight to the
//     next group instead of failing first (billed at the group actually used,
//     as with ordinary group fallback);
//   - if no group has a non-unhealthy candidate, nothing is skipped.
//
// Unknown routes are never skipped, and a won probe draw skips nothing, so an
// unhealthy route still receives a bounded trickle of traffic to recover.
// A channel shared by several groups is skipped only if every group holding
// it can do without it.
func routeHealthAvoidSet(param *RetryParam, base []model.ChannelFilter) map[int]bool {
	groups := RequestModelRoutingGroups(param.Ctx, param.TokenGroup, param.ModelName)
	unhealthy := map[int]bool{}
	slowOnly := map[int]bool{}
	groupsOf := map[int][]int{}
	healthyCount := make([]int, len(groups))
	remaining := make([]int, len(groups))
	for index, group := range groups {
		channels, ok := model.GetAllSatisfiedChannels(group, param.ModelName, param.AllowedChannels, param.ExcludeChannels, base...)
		if !ok {
			return nil
		}
		remaining[index] = len(channels)
		for _, channel := range channels {
			// A live signal can change between groups. Use one observation per
			// channel so a shared candidate cannot be both healthy and skipped.
			if len(groupsOf[channel.Id]) == 0 {
				h := routeinsight.Health(channel.Id, param.ModelName)
				if h.Status == routeinsight.StatusUnhealthy {
					unhealthy[channel.Id] = true
					if h.Reason == routeinsight.ReasonSlowTTFT {
						slowOnly[channel.Id] = true
					}
				}
			}
			groupsOf[channel.Id] = append(groupsOf[channel.Id], index)
			if !unhealthy[channel.Id] {
				healthyCount[index]++
			}
		}
	}
	if len(unhealthy) == 0 {
		return nil
	}
	if routeProbeDraw(param) < float64(operation_setting.GetRouteRoutingSetting().ProbePercent)/100 {
		// One probe attempt keeps every unhealthy route reachable.
		return nil
	}
	// When affinity left a failing channel and no normal healthy choice
	// remains, a slow first token alone is still preferable to a failure.
	// New sessions and recovery probes keep the ordinary selection policy.
	if len(slowOnly) > 0 && len(unhealthy) == len(groupsOf) {
		if meta, ok := getChannelAffinityMeta(param.Ctx); ok && unhealthy[meta.Binding.ChannelID] && !slowOnly[meta.Binding.ChannelID] {
			for id := range slowOnly {
				delete(unhealthy, id)
				for _, index := range groupsOf[id] {
					healthyCount[index]++
				}
			}
		}
	}
	// laterHealthy[i]: some group after i still has a non-unhealthy candidate.
	laterHealthy := make([]bool, len(groups))
	for index := len(groups) - 2; index >= 0; index-- {
		laterHealthy[index] = laterHealthy[index+1] || healthyCount[index+1] > 0
	}
	avoid := map[int]bool{}
	for id := range unhealthy {
		skippable := true
		for _, index := range groupsOf[id] {
			if healthyCount[index] == 0 && !laterHealthy[index] {
				skippable = false
				break
			}
		}
		if skippable {
			avoid[id] = true
			for _, index := range groupsOf[id] {
				remaining[index]--
				if remaining[index] == 0 {
					if param.healthSkipped == nil {
						param.healthSkipped = make(map[string]bool)
					}
					param.healthSkipped[groups[index]] = true
				}
			}
		}
	}
	return avoid
}

// RouteHealthAvoids is used by session affinity: a sticky channel that is now
// failing is released to normal selection, which applies the full rules.
// slow_ttft alone does not evict an established sticky session — switching
// channels mid-conversation breaks prompt caches and signed thinking history,
// while slow_ttft still steers new sessions away via routeHealthAvoidSet.
func RouteHealthAvoids(c *gin.Context, modelName string, channelID int) bool {
	if !healthRoutingActive() {
		return false
	}
	health := routeinsight.Health(channelID, modelName)
	return health.Status == routeinsight.StatusUnhealthy && health.Reason != routeinsight.ReasonSlowTTFT
}

// RouteHealthAvoidsAffinity checks whether a sticky channel should be evicted
// for route health. Unlike a raw health lookup, it only evicts when at least
// one authorized, eligible alternative channel is not failing (healthy,
// unknown, or slow_ttft only). During a provider-wide wobble where every
// candidate is failing, keeping the sticky channel avoids pointless bouncing
// that destroys prompt caches and signed thinking history.
func RouteHealthAvoidsAffinity(c *gin.Context, usingGroup, modelName string, channelID int, allowedChannels, excludeChannels []int) bool {
	if c == nil || !RouteHealthAvoids(c, modelName, channelID) {
		return false
	}
	groups := RequestModelRoutingGroups(c, usingGroup, modelName)
	if len(groups) == 0 {
		return false
	}
	// Capability filters can record a rejection. A probe must not leave
	// that error on an unrelated request attempt.
	probe := &RetryParam{
		Ctx:             c.Copy(),
		TokenGroup:      usingGroup,
		ModelName:       modelName,
		AllowedChannels: allowedChannels,
		ExcludeChannels: append(slices.Clone(excludeChannels), channelID),
	}
	base := buildBaseChannelSelectionFilters(probe)
	for _, group := range groups {
		channels, ok := model.GetAllSatisfiedChannels(group, modelName, probe.AllowedChannels, probe.ExcludeChannels, base...)
		if !ok {
			return false
		}
		for _, ch := range channels {
			if ch == nil || ch.Id == channelID {
				continue
			}
			if !RouteHealthAvoids(c, modelName, ch.Id) {
				return true
			}
		}
	}
	return false
}

// RecheckStreamRoute catches a new warning while a preselected request is
// preparing or queued. Reuse the ordinary probe draw and fallback rules,
// without marking a group as visited or excluding the only available route.
func (p *RetryParam) RecheckStreamRoute(channelID int) bool {
	if p == nil || p.Ctx == nil || !healthRoutingActive() {
		return false
	}
	if _, fixed := p.Ctx.Get("specific_channel_id"); fixed {
		return false
	}
	h := routeinsight.Health(channelID, p.ModelName)
	if h.Reason != routeinsight.ReasonStreamStallPressure && h.Reason != routeinsight.ReasonStreamTimeoutBurst {
		return false
	}
	check := *p
	check.healthSkipped = nil
	return routeHealthAvoidSet(&check, buildBaseChannelSelectionFilters(&check))[channelID]
}
