package model

import (
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

var group2model2channels map[string]map[string][]int // enabled channel
var channelsIDM map[int]*Channel                     // all channels include disabled
var channelSyncLock sync.RWMutex

type channelSettingSnapshot struct {
	raw   string
	value dto.ChannelSettings
}

// Only populate fresh, unpublished channels. Invalid JSON follows the usual
// GetSetting path on demand, without writing to the DB during cache loading.
func snapshotChannelSetting(raw *string) *channelSettingSnapshot {
	if raw == nil || *raw == "" {
		return nil
	}
	snapshot := &channelSettingSnapshot{raw: *raw}
	if common.UnmarshalJsonStr(snapshot.raw, &snapshot.value) != nil {
		return nil
	}
	return snapshot
}

// ChannelFilter is an optional filter function used during channel selection.
// Return true to keep the channel, false to skip it.
type ChannelFilter func(channel *Channel) bool

func InitChannelCache() {
	if !common.MemoryCacheEnabled {
		return
	}
	newChannelId2channel := make(map[int]*Channel)
	var channels []*Channel
	DB.Find(&channels)
	for _, channel := range channels {
		channel.cachedSetting = snapshotChannelSetting(channel.Setting)
		newChannelId2channel[channel.Id] = channel
	}
	var abilities []*Ability
	DB.Find(&abilities)
	groups := make(map[string]bool)
	for _, ability := range abilities {
		if !ability.Enabled {
			continue
		}
		groups[ability.Group] = true
	}
	newGroup2model2channels := make(map[string]map[string][]int)
	for group := range groups {
		newGroup2model2channels[group] = make(map[string][]int)
	}

	for _, ability := range abilities {
		if !ability.Enabled {
			continue
		}
		channel, ok := newChannelId2channel[ability.ChannelId]
		if !ok || channel == nil {
			continue
		}
		if channel.Status != common.ChannelStatusEnabled {
			continue
		}
		if _, ok := newGroup2model2channels[ability.Group]; !ok {
			newGroup2model2channels[ability.Group] = make(map[string][]int)
		}
		if !isChannelIDInList(newGroup2model2channels[ability.Group][ability.Model], ability.ChannelId) {
			newGroup2model2channels[ability.Group][ability.Model] = append(newGroup2model2channels[ability.Group][ability.Model], ability.ChannelId)
		}
	}

	// sort by priority
	for group, model2channels := range newGroup2model2channels {
		for model, channels := range model2channels {
			sort.Slice(channels, func(i, j int) bool {
				return newChannelId2channel[channels[i]].GetPriority() > newChannelId2channel[channels[j]].GetPriority()
			})
			newGroup2model2channels[group][model] = channels
		}
	}

	channelSyncLock.Lock()
	group2model2channels = newGroup2model2channels
	//channelsIDM = newChannelId2channel
	for i, channel := range newChannelId2channel {
		if channel.ChannelInfo.IsMultiKey {
			channel.Keys = channel.GetKeys()
			if channel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
				if oldChannel, ok := channelsIDM[i]; ok {
					// 存在旧的渠道，如果是多key且轮询，保留轮询索引信息
					if oldChannel.ChannelInfo.IsMultiKey && oldChannel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
						channel.ChannelInfo.MultiKeyPollingIndex = oldChannel.ChannelInfo.MultiKeyPollingIndex
					}
				}
			}
		}
	}
	channelsIDM = newChannelId2channel
	refreshPaidServiceTierRegistryLocked()
	channelSyncLock.Unlock()
	common.SysLog("channels synced from database")
}

func SyncChannelCache(frequency int) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		common.SysLog("syncing channels from database")
		InitChannelCache()
	}
}

func GetRandomSatisfiedChannel(group string, model string, retry int, allowedChannels []int, excludeChannels []int, filters ...ChannelFilter) (*Channel, error) {
	return getRandomSatisfiedChannelWithDraw(group, model, retry, allowedChannels, excludeChannels, rand.ExpFloat64, filters...)
}

func getRandomSatisfiedChannelWithDraw(group string, model string, retry int, allowedChannels []int, excludeChannels []int, draw func() float64, filters ...ChannelFilter) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return getChannelWithDraw(group, model, retry, allowedChannels, excludeChannels, draw, filters...)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	allowedSet := make(map[int]bool, len(allowedChannels))
	for _, id := range allowedChannels {
		allowedSet[id] = true
	}
	// 构建排除集合，用于 O(1) 查找
	excludeSet := make(map[int]bool, len(excludeChannels))
	for _, id := range excludeChannels {
		excludeSet[id] = true
	}

	// First, try to find channels with the exact model name.
	channels := group2model2channels[group][model]

	// If no channels found, try to find channels with the normalized model name.
	if len(channels) == 0 {
		normalizedModel := ratio_setting.FormatMatchingModelName(model)
		channels = group2model2channels[group][normalizedModel]
	}

	if len(channels) == 0 {
		return nil, nil
	}

	// 过滤掉已排除的渠道
	var filteredChannels []int
	for _, channelId := range channels {
		if len(allowedSet) > 0 && !allowedSet[channelId] {
			continue
		}
		if excludeSet[channelId] {
			continue
		}
		// Apply optional filters
		if len(filters) > 0 {
			channel, ok := channelsIDM[channelId]
			if !ok {
				continue
			}
			pass := true
			for _, f := range filters {
				if !f(channel) {
					pass = false
					break
				}
			}
			if !pass {
				continue
			}
		}
		filteredChannels = append(filteredChannels, channelId)
	}

	if len(filteredChannels) == 0 {
		return nil, nil
	}

	if len(filteredChannels) == 1 {
		if channel, ok := channelsIDM[filteredChannels[0]]; ok {
			return channel, nil
		}
		return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", filteredChannels[0])
	}

	uniquePriorities := make(map[int]bool)
	for _, channelId := range filteredChannels {
		if channel, ok := channelsIDM[channelId]; ok {
			uniquePriorities[int(channel.GetPriority())] = true
		} else {
			return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channelId)
		}
	}
	var sortedUniquePriorities []int
	for priority := range uniquePriorities {
		sortedUniquePriorities = append(sortedUniquePriorities, priority)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(sortedUniquePriorities)))

	if retry >= len(uniquePriorities) {
		retry = len(uniquePriorities) - 1
	}
	targetPriority := int64(sortedUniquePriorities[retry])

	// get the priority for the given retry number
	var targetChannels []*Channel
	for _, channelId := range filteredChannels {
		if channel, ok := channelsIDM[channelId]; ok {
			if channel.GetPriority() == targetPriority {
				targetChannels = append(targetChannels, channel)
			}
		} else {
			return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channelId)
		}
	}

	if len(targetChannels) == 0 {
		return nil, errors.New(fmt.Sprintf("no channel found, group: %s, model: %s, priority: %d", group, model, targetPriority))
	}

	weights := make([]uint, len(targetChannels))
	for index, channel := range targetChannels {
		if channel.Weight != nil {
			weights[index] = *channel.Weight
		}
	}
	selected := PickWeightedIndex(weights, draw)
	if selected < 0 {
		return nil, errors.New("channel not found")
	}
	return targetChannels[selected], nil
}

// GetSatisfiedChannelCandidates 返回当前重试层级下、同一目标优先级的全部候选渠道。
// 开启内存缓存时直接从渠道缓存读取；关闭时回退数据库实现。
func GetSatisfiedChannelCandidates(group string, modelName string, retry int, allowedChannels []int, excludeChannels []int, filters ...ChannelFilter) ([]*Channel, error) {
	if !common.MemoryCacheEnabled {
		return GetSatisfiedChannels(group, modelName, retry, allowedChannels, excludeChannels, filters...)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	allowedSet := make(map[int]bool, len(allowedChannels))
	for _, id := range allowedChannels {
		allowedSet[id] = true
	}
	excludeSet := make(map[int]bool, len(excludeChannels))
	for _, id := range excludeChannels {
		excludeSet[id] = true
	}

	channelIDs := group2model2channels[group][modelName]
	if len(channelIDs) == 0 {
		normalizedModel := ratio_setting.FormatMatchingModelName(modelName)
		channelIDs = group2model2channels[group][normalizedModel]
	}
	if len(channelIDs) == 0 {
		return nil, nil
	}

	filteredChannels := make([]*Channel, 0, len(channelIDs))
	for _, channelID := range channelIDs {
		if len(allowedSet) > 0 && !allowedSet[channelID] {
			continue
		}
		if excludeSet[channelID] {
			continue
		}
		channel, ok := channelsIDM[channelID]
		if !ok || channel == nil {
			continue
		}
		pass := true
		for _, filter := range filters {
			if !filter(channel) {
				pass = false
				break
			}
		}
		if pass {
			filteredChannels = append(filteredChannels, channel)
		}
	}
	if len(filteredChannels) == 0 {
		return nil, nil
	}

	uniquePriorities := make(map[int64]struct{})
	for _, channel := range filteredChannels {
		uniquePriorities[channel.GetPriority()] = struct{}{}
	}
	priorities := make([]int64, 0, len(uniquePriorities))
	for priority := range uniquePriorities {
		priorities = append(priorities, priority)
	}
	sort.Slice(priorities, func(i, j int) bool { return priorities[i] > priorities[j] })
	if retry >= len(priorities) {
		retry = len(priorities) - 1
	}
	targetPriority := priorities[retry]

	candidates := make([]*Channel, 0, len(filteredChannels))
	for _, channel := range filteredChannels {
		if channel.GetPriority() == targetPriority {
			candidates = append(candidates, channel)
		}
	}
	return candidates, nil
}

func CacheGetChannel(id int) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return GetChannelById(id, true)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("渠道# %d，已不存在", id)
	}
	return c, nil
}

func CacheGetChannelInfo(id int) (*ChannelInfo, error) {
	if !common.MemoryCacheEnabled {
		channel, err := GetChannelById(id, true)
		if err != nil {
			return nil, err
		}
		return &channel.ChannelInfo, nil
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("渠道# %d，已不存在", id)
	}
	return &c.ChannelInfo, nil
}

func CacheUpdateChannelStatus(id int, status int) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel, ok := channelsIDM[id]; ok {
		channel.Status = status
	}
	if status != common.ChannelStatusEnabled {
		// delete the channel from group2model2channels
		for group, model2channels := range group2model2channels {
			for model, channels := range model2channels {
				for i, channelId := range channels {
					if channelId == id {
						// remove the channel from the slice
						group2model2channels[group][model] = append(channels[:i], channels[i+1:]...)
						break
					}
				}
			}
		}
	}
}

func CacheUpdateChannel(channel *Channel) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel == nil {
		return
	}

	println("CacheUpdateChannel:", channel.Id, channel.Name, channel.Status, channel.ChannelInfo.MultiKeyPollingIndex)

	println("before:", channelsIDM[channel.Id].ChannelInfo.MultiKeyPollingIndex)
	channelsIDM[channel.Id] = channel
	refreshPaidServiceTierRegistryLocked()
	println("after :", channelsIDM[channel.Id].ChannelInfo.MultiKeyPollingIndex)
}
