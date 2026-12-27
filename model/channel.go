package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/types"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var PostUpdateChannelUsedQuotaHook func(channelId, quotaDelta int)

type Channel struct {
	Id                 int     `json:"id"`
	Type               int     `json:"type" gorm:"default:0"`
	Key                string  `json:"key" gorm:"not null"`
	OpenAIOrganization *string `json:"openai_organization"`
	TestModel          *string `json:"test_model"`
	Status             int     `json:"status" gorm:"default:1;index:idx_channels_status"`
	Name               string  `json:"name" gorm:"index"`
	Weight             *uint   `json:"weight" gorm:"default:0"`
	CreatedTime        int64   `json:"created_time" gorm:"bigint"`
	TestTime           int64   `json:"test_time" gorm:"bigint"`
	ResponseTime       int     `json:"response_time"` // in milliseconds
	BaseURL            *string `json:"base_url" gorm:"column:base_url;default:''"`
	Other              string  `json:"other"`
	Balance            float64 `json:"balance"` // in USD
	BalanceUpdatedTime int64   `json:"balance_updated_time" gorm:"bigint"`
	Models             string  `json:"models"`
	ChannelVendor      *string `json:"channel_vendor" gorm:"column:channel_vendor;type:varchar(64);default:'auto';index:idx_channels_channel_vendor"`
	Group              string  `json:"group" gorm:"type:varchar(64);default:'default'"`
	UsedQuota          int64   `json:"used_quota" gorm:"bigint;default:0"`
	ModelMapping       *string `json:"model_mapping" gorm:"type:text"`
	//MaxInputTokens     *int    `json:"max_input_tokens" gorm:"default:0"`
	StatusCodeMapping *string `json:"status_code_mapping" gorm:"type:varchar(1024);default:''"`
	Priority          *int64  `json:"priority" gorm:"bigint;default:0"`
	AutoBan           *int    `json:"auto_ban" gorm:"default:1"`
	OtherInfo         string  `json:"other_info"`
	Tag               *string `json:"tag" gorm:"index"`
	Setting           *string `json:"setting" gorm:"type:text"` // 渠道额外设置
	ParamOverride     *string `json:"param_override" gorm:"type:text"`
	HeaderOverride    *string `json:"header_override" gorm:"type:text"`
	Remark            *string `json:"remark" gorm:"type:varchar(255)" validate:"max=255"`
	// add after v0.8.5
	ChannelInfo ChannelInfo `json:"channel_info" gorm:"type:json"`

	OtherSettings string `json:"settings" gorm:"column:settings"` // 其他设置，存储azure版本等不需要检索的信息，详见dto.ChannelOtherSettings
	CreatedBy     int    `json:"created_by" gorm:"default:0;index:idx_channels_created_by"`

	// cache info
	Keys []string `json:"-" gorm:"-"`

	// runtime-only creator metadata for list/detail APIs
	CreatedByUsername string `json:"created_by_username,omitempty" gorm:"-"`

	// runtime-only availability metadata for list/detail APIs
	EffectiveAvailable          bool   `json:"effective_available" gorm:"-"`
	PendingDisableUntil         int64  `json:"pending_disable_until,omitempty" gorm:"-"`
	PendingDisableReason        string `json:"pending_disable_reason,omitempty" gorm:"-"`
	MultiKeyPendingDisableCount int    `json:"multi_key_pending_disable_count,omitempty" gorm:"-"`
	MultiKeyCooldownKeyCount    int    `json:"multi_key_cooldown_key_count,omitempty" gorm:"-"`

	cachedSetting *channelSettingSnapshot
}

type ChannelInfo struct {
	IsMultiKey                   bool                  `json:"is_multi_key"`                               // 是否多Key模式
	MultiKeySize                 int                   `json:"multi_key_size"`                             // 多Key模式下的Key数量
	MultiKeyStatusList           map[int]int           `json:"multi_key_status_list"`                      // key状态列表，key index -> status
	MultiKeyDisabledReason       map[int]string        `json:"multi_key_disabled_reason,omitempty"`        // key禁用原因列表，key index -> reason
	MultiKeyDisabledTime         map[int]int64         `json:"multi_key_disabled_time,omitempty"`          // key禁用时间列表，key index -> time
	MultiKeyPendingDisableUntil  map[int]int64         `json:"multi_key_pending_disable_until,omitempty"`  // key待禁用确认到期时间
	MultiKeyPendingDisableReason map[int]string        `json:"multi_key_pending_disable_reason,omitempty"` // key待禁用确认原因
	MultiKeyPollingIndex         int                   `json:"multi_key_polling_index"`                    // 多Key模式下轮询的key索引
	MultiKeyMode                 constant.MultiKeyMode `json:"multi_key_mode"`
}

// Value implements driver.Valuer interface
func (c ChannelInfo) Value() (driver.Value, error) {
	data, err := common.Marshal(&c)
	if err != nil {
		return nil, err
	}
	// pgx simple protocol encodes []byte as bytea, which is invalid JSON.
	if common.UsingPostgreSQL {
		return string(data), nil
	}
	return data, nil
}

// Scan implements sql.Scanner interface
func (c *ChannelInfo) Scan(value interface{}) error {
	switch v := value.(type) {
	case []byte:
		return common.Unmarshal(v, c)
	case string:
		return common.UnmarshalJsonStr(v, c)
	case nil:
		*c = ChannelInfo{}
		return nil
	default:
		return fmt.Errorf("unsupported channel_info type %T", value)
	}
}

func (channel *Channel) GetKeys() []string {
	if channel.Key == "" {
		return []string{}
	}
	if len(channel.Keys) > 0 {
		return channel.Keys
	}
	trimmed := strings.TrimSpace(channel.Key)
	// If the key starts with '[', try to parse it as a JSON array (e.g., for Vertex AI scenarios)
	if strings.HasPrefix(trimmed, "[") {
		var arr []json.RawMessage
		if err := common.Unmarshal([]byte(trimmed), &arr); err == nil {
			res := make([]string, len(arr))
			for i, v := range arr {
				res[i] = string(v)
			}
			return res
		}
	}
	// Otherwise, fall back to splitting by newline
	keys := strings.Split(strings.Trim(channel.Key, "\n"), "\n")
	return keys
}

func (channel *Channel) GetNextEnabledKey() (string, int, *types.NewAPIError) {
	return channel.GetNextEnabledKeyForRequest(0, "")
}

func (channel *Channel) GetNextEnabledKeyForRequest(tokenId int, modelName string) (string, int, *types.NewAPIError) {
	// 单 key 直接返回。
	if !channel.ChannelInfo.IsMultiKey {
		return channel.Key, 0, nil
	}

	// 读取全部 key。
	keys := channel.GetKeys()
	if len(keys) == 0 {
		// 没有可用 key。
		return "", 0, types.NewError(errors.New("no keys available"), types.ErrorCodeChannelNoAvailableKey)
	}

	lock := GetChannelPollingLock(channel.Id)
	lock.Lock()
	defer lock.Unlock()

	statusList := channel.ChannelInfo.MultiKeyStatusList
	// 读取 key 状态，缺省视为启用。
	getStatus := func(idx int) int {
		if statusList == nil {
			return common.ChannelStatusEnabled
		}
		if status, ok := statusList[idx]; ok {
			return status
		}
		return common.ChannelStatusEnabled
	}

	// 只收集当前可用的 key（启用且不在冷却）。
	enabledIdx := make([]int, 0, len(keys))
	for i := range keys {
		if getStatus(i) == common.ChannelStatusEnabled && !IsMultiKeyInCooldown(channel.Id, i) && !channel.HasPendingDisableKey(i) {
			enabledIdx = append(enabledIdx, i)
		}
	}
	if len(enabledIdx) == 0 {
		return "", 0, types.NewError(errors.New("no enabled keys"), types.ErrorCodeChannelNoAvailableKey)
	}

	// 命中粘性 key 时优先使用。
	if common.QuotaStabilityEnabled && tokenId > 0 && common.MultiKeyStickySeconds > 0 {
		if stickyIdx, ok := GetMultiKeyStickyIndex(tokenId, channel.Id, modelName); ok {
			if stickyIdx >= 0 && stickyIdx < len(keys) && getStatus(stickyIdx) == common.ChannelStatusEnabled && !IsMultiKeyInCooldown(channel.Id, stickyIdx) && !channel.HasPendingDisableKey(stickyIdx) {
				return keys[stickyIdx], stickyIdx, nil
			}
		}
	}

	selectedIdx := enabledIdx[0]
	switch channel.ChannelInfo.MultiKeyMode {
	case constant.MultiKeyModeRandom:
		// 随机选择一个可用 key。
		selectedIdx = enabledIdx[rand.Intn(len(enabledIdx))]
	case constant.MultiKeyModePolling:
		channelInfo, err := CacheGetChannelInfo(channel.Id)
		if err != nil {
			return "", 0, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		defer func() {
			if common.DebugEnabled {
				println(fmt.Sprintf("channel %d polling index: %d", channel.Id, channel.ChannelInfo.MultiKeyPollingIndex))
			}
			if !common.MemoryCacheEnabled {
				_ = channel.SaveChannelInfo()
			} else {
				// CacheUpdateChannel(channel)
			}
		}()
		start := channelInfo.MultiKeyPollingIndex
		if start < 0 || start >= len(keys) {
			start = 0
		}
		for i := 0; i < len(keys); i++ {
			idx := (start + i) % len(keys)
			if getStatus(idx) == common.ChannelStatusEnabled && !IsMultiKeyInCooldown(channel.Id, idx) && !channel.HasPendingDisableKey(idx) {
				channel.ChannelInfo.MultiKeyPollingIndex = (idx + 1) % len(keys)
				selectedIdx = idx
				break
			}
		}
	default:
		selectedIdx = enabledIdx[0]
	}

	// 更新粘性 key。
	if common.QuotaStabilityEnabled && tokenId > 0 && common.MultiKeyStickySeconds > 0 {
		_ = SetMultiKeyStickyIndex(tokenId, channel.Id, modelName, selectedIdx, common.MultiKeyStickySeconds)
	}
	return keys[selectedIdx], selectedIdx, nil
}

func (channel *Channel) SaveChannelInfo() error {
	return DB.Model(channel).Update("channel_info", channel.ChannelInfo).Error
}

func (channel *Channel) GetModels() []string {
	if channel.Models == "" {
		return []string{}
	}
	return strings.Split(strings.Trim(channel.Models, ","), ",")
}

func (channel *Channel) GetGroups() []string {
	if channel.Group == "" {
		return []string{}
	}
	groups := strings.Split(strings.Trim(channel.Group, ","), ",")
	for i, group := range groups {
		groups[i] = strings.TrimSpace(group)
	}
	return groups
}

func (channel *Channel) GetOtherInfo() map[string]interface{} {
	otherInfo := make(map[string]interface{})
	if channel.OtherInfo != "" {
		err := common.Unmarshal([]byte(channel.OtherInfo), &otherInfo)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal other info: channel_id=%d, tag=%s, name=%s, error=%v", channel.Id, channel.GetTag(), channel.Name, err))
		}
	}
	return otherInfo
}

func (channel *Channel) SetOtherInfo(otherInfo map[string]interface{}) {
	otherInfoBytes, err := common.Marshal(otherInfo)
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to marshal other info: channel_id=%d, tag=%s, name=%s, error=%v", channel.Id, channel.GetTag(), channel.Name, err))
		return
	}
	channel.OtherInfo = string(otherInfoBytes)
}

func (channel *Channel) GetTag() string {
	if channel.Tag == nil {
		return ""
	}
	return *channel.Tag
}

func (channel *Channel) SetTag(tag string) {
	channel.Tag = &tag
}

func (channel *Channel) GetAutoBan() bool {
	if channel.AutoBan == nil {
		return false
	}
	return *channel.AutoBan == 1
}

func (channel *Channel) Save() error {
	if channel.Id == 0 {
		return DB.Create(channel).Error
	}
	return DB.Model(channel).Select("*").Omit("id", "created_by").Updates(channel).Error
}

func (channel *Channel) SaveWithoutKey() error {
	if channel.Id == 0 {
		return errors.New("channel ID is 0")
	}
	// Save() will fall back to Create() when an UPDATE affects 0 rows, which
	// breaks MySQL here because `key` is intentionally omitted.
	return DB.Model(&Channel{}).
		Where("id = ?", channel.Id).
		Select("*").
		Omit("id", "key", "created_by").
		Updates(channel).Error
}

func (channel *Channel) getMultiKeyStatus(index int) int {
	if channel == nil || channel.ChannelInfo.MultiKeyStatusList == nil {
		return common.ChannelStatusEnabled
	}
	if status, ok := channel.ChannelInfo.MultiKeyStatusList[index]; ok {
		return status
	}
	return common.ChannelStatusEnabled
}

func (channel *Channel) GetMultiKeyCooldownKeyCount() int {
	if channel == nil || !channel.ChannelInfo.IsMultiKey {
		return 0
	}
	size := channel.ChannelInfo.MultiKeySize
	if size <= 0 {
		size = len(channel.GetKeys())
	}
	if size <= 0 {
		return 0
	}
	count := 0
	for i := 0; i < size; i++ {
		if IsMultiKeyInCooldown(channel.Id, i) {
			count++
		}
	}
	return count
}

func (channel *Channel) GetMultiKeyPendingDisableCount() int {
	if channel == nil || !channel.ChannelInfo.IsMultiKey {
		return 0
	}
	return len(channel.GetPendingDisableKeyIndices())
}

func (channel *Channel) IsEffectivelyAvailable() bool {
	if channel == nil || channel.Status != common.ChannelStatusEnabled || channel.HasPendingDisable() {
		return false
	}
	if !channel.ChannelInfo.IsMultiKey {
		return true
	}

	size := channel.ChannelInfo.MultiKeySize
	if size <= 0 {
		size = len(channel.GetKeys())
	}
	if size <= 0 {
		return false
	}

	for i := 0; i < size; i++ {
		if channel.getMultiKeyStatus(i) != common.ChannelStatusEnabled {
			continue
		}
		if channel.HasPendingDisableKey(i) || IsMultiKeyInCooldown(channel.Id, i) {
			continue
		}
		return true
	}
	return false
}

func (channel *Channel) PopulateRuntimeAvailability() {
	if channel == nil {
		return
	}
	channel.PendingDisableUntil = channel.GetPendingDisableUntil()
	channel.PendingDisableReason = channel.GetPendingDisableReason()
	channel.MultiKeyPendingDisableCount = channel.GetMultiKeyPendingDisableCount()
	channel.MultiKeyCooldownKeyCount = channel.GetMultiKeyCooldownKeyCount()
	channel.EffectiveAvailable = channel.IsEffectivelyAvailable()
}

func GetAllChannels(startIdx int, num int, selectAll bool, idSort bool) ([]*Channel, error) {
	var channels []*Channel
	var err error
	order := "priority desc"
	if idSort {
		order = "id desc"
	}
	if selectAll {
		err = DB.Order(order).Find(&channels).Error
	} else {
		err = DB.Order(order).Limit(num).Offset(startIdx).Omit("key").Find(&channels).Error
	}
	return channels, err
}

func GetChannelsByTag(tag string, idSort bool, selectAll bool) ([]*Channel, error) {
	return GetChannelsByTagWithFilters(tag, idSort, selectAll, -1, -1)
}

func SearchChannels(keyword string, group string, model string, idSort bool) ([]*Channel, error) {
	return SearchChannelsWithFilters(keyword, group, model, idSort, -1, -1)
}

func GetChannelById(id int, selectAll bool) (*Channel, error) {
	channel := &Channel{Id: id}
	var err error = nil
	if selectAll {
		err = DB.First(channel, "id = ?", id).Error
	} else {
		err = DB.Omit("key").First(channel, "id = ?", id).Error
	}
	if err != nil {
		return nil, err
	}
	if channel == nil {
		return nil, errors.New("channel not found")
	}
	return channel, nil
}

func BatchInsertChannels(channels []Channel) error {
	if len(channels) == 0 {
		return nil
	}
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	for _, chunk := range lo.Chunk(channels, 50) {
		if err := tx.Create(&chunk).Error; err != nil {
			tx.Rollback()
			return err
		}
		for _, channel_ := range chunk {
			if err := channel_.AddAbilities(tx); err != nil {
				tx.Rollback()
				return err
			}
		}
	}
	return tx.Commit().Error
}

func BatchDeleteChannels(ids []int) error {
	return BatchDeleteChannelsForOwner(ids, nil)
}

func BatchDeleteChannelsForOwner(ids []int, owner *int) error {
	if len(ids) == 0 {
		return nil
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if owner != nil {
			if err := lockChannelIDs(tx, ids, owner); err != nil {
				return err
			}
		}
		return deleteChannelsTx(tx, ids)
	})
}

func deleteChannelsTx(tx *gorm.DB, ids []int) error {
	for _, chunk := range lo.Chunk(ids, 200) {
		if err := tx.Where("id IN ?", chunk).Delete(&Channel{}).Error; err != nil {
			return err
		}
		if err := tx.Where("channel_id IN ?", chunk).Delete(&Ability{}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (channel *Channel) GetPriority() int64 {
	if channel.Priority == nil {
		return 0
	}
	return *channel.Priority
}

func (channel *Channel) GetWeight() int {
	if channel.Weight == nil {
		return 0
	}
	return int(*channel.Weight)
}

func (channel *Channel) GetBaseURL() string {
	if channel.BaseURL == nil {
		return ""
	}
	url := *channel.BaseURL
	if url == "" {
		url = constant.ChannelBaseURLs[channel.Type]
	}
	return url
}

func (channel *Channel) GetModelMapping() string {
	if channel.ModelMapping == nil {
		return ""
	}
	return *channel.ModelMapping
}

func (channel *Channel) GetStatusCodeMapping() string {
	if channel.StatusCodeMapping == nil {
		return ""
	}
	return *channel.StatusCodeMapping
}

func (channel *Channel) Insert() error {
	var err error
	err = DB.Create(channel).Error
	if err != nil {
		return err
	}
	err = channel.AddAbilities(nil)
	return err
}

func (channel *Channel) Update() error {
	return channel.UpdateForOwner(nil)
}

// UpdateForOwner rechecks ownership under the same lock as the write. A
// transfer may have completed while the controller validated the request.
func (channel *Channel) UpdateForOwner(owner *int) error {
	// If this is a multi-key channel, recalculate MultiKeySize based on the current key list to avoid inconsistency after editing keys
	if channel.ChannelInfo.IsMultiKey {
		var keyStr string
		if channel.Key != "" {
			keyStr = channel.Key
		} else {
			// If key is not provided, read the existing key from the database
			if existing, err := GetChannelById(channel.Id, true); err == nil {
				keyStr = existing.Key
			}
		}
		// Parse the key list (supports newline separation or JSON array)
		keys := []string{}
		if keyStr != "" {
			trimmed := strings.TrimSpace(keyStr)
			if strings.HasPrefix(trimmed, "[") {
				var arr []json.RawMessage
				if err := common.Unmarshal([]byte(trimmed), &arr); err == nil {
					keys = make([]string, len(arr))
					for i, v := range arr {
						keys[i] = string(v)
					}
				}
			}
			if len(keys) == 0 { // fallback to newline split
				keys = strings.Split(strings.Trim(keyStr, "\n"), "\n")
			}
		}
		channel.ChannelInfo.MultiKeySize = len(keys)
		// Clean up status data that exceeds the new key count to prevent index out of range
		if channel.ChannelInfo.MultiKeyStatusList != nil {
			for idx := range channel.ChannelInfo.MultiKeyStatusList {
				if idx >= channel.ChannelInfo.MultiKeySize {
					delete(channel.ChannelInfo.MultiKeyStatusList, idx)
				}
			}
		}
		if channel.ChannelInfo.MultiKeyPendingDisableUntil != nil {
			for idx := range channel.ChannelInfo.MultiKeyPendingDisableUntil {
				if idx >= channel.ChannelInfo.MultiKeySize {
					delete(channel.ChannelInfo.MultiKeyPendingDisableUntil, idx)
				}
			}
		}
		if channel.ChannelInfo.MultiKeyPendingDisableReason != nil {
			for idx := range channel.ChannelInfo.MultiKeyPendingDisableReason {
				if idx >= channel.ChannelInfo.MultiKeySize {
					delete(channel.ChannelInfo.MultiKeyPendingDisableReason, idx)
				}
			}
		}
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if owner != nil {
			if err := lockChannelIDs(tx, []int{channel.Id}, owner); err != nil {
				return err
			}
		}
		if err := tx.Model(channel).Omit("created_by").Updates(channel).Error; err != nil {
			return err
		}
		if err := tx.First(channel, "id = ?", channel.Id).Error; err != nil {
			return err
		}
		return channel.UpdateAbilities(tx)
	})
}

func (channel *Channel) UpdateResponseTime(responseTime int64) {
	err := DB.Model(channel).Where("created_by = ?", channel.CreatedBy).Select("response_time", "test_time").Updates(Channel{
		TestTime:     common.GetTimestamp(),
		ResponseTime: int(responseTime),
	}).Error
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to update response time: channel_id=%d, error=%v", channel.Id, err))
	}
}

func (channel *Channel) UpdateBalance(balance float64) {
	err := DB.Model(channel).Where("created_by = ?", channel.CreatedBy).Select("balance_updated_time", "balance").Updates(Channel{
		BalanceUpdatedTime: common.GetTimestamp(),
		Balance:            balance,
	}).Error
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to update balance: channel_id=%d, error=%v", channel.Id, err))
	}
}

func (channel *Channel) Delete() error {
	var err error
	err = DB.Delete(channel).Error
	if err != nil {
		return err
	}
	err = channel.DeleteAbilities()
	return err
}

var channelStatusLock sync.Mutex

// channelPollingLocks stores locks for each channel.id to ensure thread-safe polling
var channelPollingLocks sync.Map

// GetChannelPollingLock returns or creates a mutex for the given channel ID
func GetChannelPollingLock(channelId int) *sync.Mutex {
	if lock, exists := channelPollingLocks.Load(channelId); exists {
		return lock.(*sync.Mutex)
	}
	// Create new lock for this channel
	newLock := &sync.Mutex{}
	actual, _ := channelPollingLocks.LoadOrStore(channelId, newLock)
	return actual.(*sync.Mutex)
}

// CleanupChannelPollingLocks removes locks for channels that no longer exist
// This is optional and can be called periodically to prevent memory leaks
func CleanupChannelPollingLocks() {
	var activeChannelIds []int
	DB.Model(&Channel{}).Pluck("id", &activeChannelIds)

	activeChannelSet := make(map[int]bool)
	for _, id := range activeChannelIds {
		activeChannelSet[id] = true
	}

	channelPollingLocks.Range(func(key, value interface{}) bool {
		channelId := key.(int)
		if !activeChannelSet[channelId] {
			channelPollingLocks.Delete(channelId)
		}
		return true
	})
}

func handlerMultiKeyUpdate(channel *Channel, usingKey string, status int, reason string) {
	keys := channel.GetKeys()
	if len(keys) == 0 {
		channel.Status = status
	} else {
		keyIndex := -1
		for i, key := range keys {
			if key == usingKey {
				keyIndex = i
				break
			}
		}
		if keyIndex < 0 {
			if usingKey != "" {
				common.SysLog(fmt.Sprintf("failed to update multi-key status: channel_id=%d, using key not found", channel.Id))
				return
			}
			channel.Status = status
			info := channel.GetOtherInfo()
			info["status_reason"] = reason
			info["status_time"] = common.GetTimestamp()
			channel.SetOtherInfo(info)
			return
		}
		if channel.ChannelInfo.MultiKeyStatusList == nil {
			channel.ChannelInfo.MultiKeyStatusList = make(map[int]int)
		}
		if status == common.ChannelStatusEnabled {
			delete(channel.ChannelInfo.MultiKeyStatusList, keyIndex)
		} else {
			channel.ChannelInfo.MultiKeyStatusList[keyIndex] = status
			if channel.ChannelInfo.MultiKeyDisabledReason == nil {
				channel.ChannelInfo.MultiKeyDisabledReason = make(map[int]string)
			}
			if channel.ChannelInfo.MultiKeyDisabledTime == nil {
				channel.ChannelInfo.MultiKeyDisabledTime = make(map[int]int64)
			}
			channel.ChannelInfo.MultiKeyDisabledReason[keyIndex] = reason
			channel.ChannelInfo.MultiKeyDisabledTime[keyIndex] = common.GetTimestamp()
		}
		if !hasEnabledMultiKey(keys, channel.ChannelInfo.MultiKeyStatusList) {
			channel.Status = common.ChannelStatusAutoDisabled
			info := channel.GetOtherInfo()
			info["status_reason"] = "All keys are disabled"
			info["status_time"] = common.GetTimestamp()
			channel.SetOtherInfo(info)
		} else if status == common.ChannelStatusEnabled {
			channel.Status = common.ChannelStatusEnabled
		}
	}
}

func hasEnabledMultiKey(keys []string, statusList map[int]int) bool {
	for i := range keys {
		if statusList == nil {
			return true
		}
		status, ok := statusList[i]
		if !ok || status == common.ChannelStatusEnabled {
			return true
		}
	}
	return false
}

func UpdateChannelStatus(channelId int, usingKey string, status int, reason string) bool {
	// Check persisted manual decisions before mutating a potentially stale
	// cached multi-key map. The later read still protects non-cached callers.
	if status == common.ChannelStatusAutoDisabled {
		stored, err := GetChannelById(channelId, false)
		if err != nil {
			return false
		}
		if stored.Status == common.ChannelStatusManuallyDisabled {
			CacheUpdateChannelStatus(channelId, stored.Status)
			return false
		}
	}
	if common.MemoryCacheEnabled {
		channelStatusLock.Lock()
		defer channelStatusLock.Unlock()

		channelCache, _ := CacheGetChannel(channelId)
		if channelCache == nil {
			return false
		}
		// A request that started before an operator disabled the channel must
		// not turn that manual decision into an automatically recoverable state.
		if status == common.ChannelStatusAutoDisabled && channelCache.Status == common.ChannelStatusManuallyDisabled {
			return false
		}
		if channelCache.ChannelInfo.IsMultiKey {
			// Use per-channel lock to prevent concurrent map read/write with GetNextEnabledKey
			beforeStatus := channelCache.Status
			pollingLock := GetChannelPollingLock(channelId)
			pollingLock.Lock()
			// 如果是多Key模式，更新缓存中的状态
			handlerMultiKeyUpdate(channelCache, usingKey, status, reason)
			pollingLock.Unlock()
			if beforeStatus != channelCache.Status {
				CacheUpdateChannelStatus(channelId, channelCache.Status)
			}
			//CacheUpdateChannel(channelCache)
			//return true
		} else {
			// 如果缓存渠道存在，且状态已是目标状态，直接返回
			if channelCache.Status == status {
				return false
			}
			CacheUpdateChannelStatus(channelId, status)
		}
	}

	shouldUpdateAbilities := false
	defer func() {
		if shouldUpdateAbilities {
			err := UpdateAbilityStatus(channelId, status == common.ChannelStatusEnabled)
			if err != nil {
				common.SysLog(fmt.Sprintf("failed to update ability status: channel_id=%d, error=%v", channelId, err))
			}
		}
	}()
	channel, err := GetChannelById(channelId, true)
	if err != nil {
		return false
	} else {
		if status == common.ChannelStatusAutoDisabled && channel.Status == common.ChannelStatusManuallyDisabled {
			CacheUpdateChannelStatus(channelId, channel.Status)
			return false
		}
		if channel.Status == status {
			return false
		}

		if channel.ChannelInfo.IsMultiKey {
			beforeStatus := channel.Status
			// Protect map writes with the same per-channel lock used by readers
			pollingLock := GetChannelPollingLock(channelId)
			pollingLock.Lock()
			handlerMultiKeyUpdate(channel, usingKey, status, reason)
			pollingLock.Unlock()
			if beforeStatus != channel.Status {
				shouldUpdateAbilities = true
			}
		} else {
			info := channel.GetOtherInfo()
			info["status_reason"] = reason
			info["status_time"] = common.GetTimestamp()
			channel.SetOtherInfo(info)
			channel.Status = status
			shouldUpdateAbilities = true
		}
		err = channel.SaveWithoutKey()
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to update channel status: channel_id=%d, status=%d, error=%v", channel.Id, status, err))
			return false
		}
	}
	return true
}

func EnableChannelByTag(tag string) error {
	return RecoverChannelsByTagForManualEnable(tag)
}

func EnableChannelByTagForOwner(tag string, createdBy *int) error {
	return RecoverChannelsByTagForManualEnableForOwner(tag, createdBy)
}

func DisableChannelByTag(tag string) error {
	return DisableChannelByTagForOwner(tag, nil)
}

// Keep the same locked channel set for the channel and ability writes.
// A tag may belong to several people and can be renamed while editing.
func withTagChannels(tag string, createdBy *int, write func(*gorm.DB, []int) error) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var ids []int
		q := applyChannelOwnerFilter(tx.Model(&Channel{}), createdBy)
		if err := q.Where("tag = ?", tag).Clauses(clause.Locking{Strength: "UPDATE"}).Order("id").Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			if createdBy != nil {
				return ErrChannelScope
			}
			return nil
		}
		return write(tx, ids)
	})
}

func DisableChannelByTagForOwner(tag string, createdBy *int) error {
	return withTagChannels(tag, createdBy, func(tx *gorm.DB, ids []int) error {
		if err := tx.Model(&Channel{}).Where("id IN ?", ids).Update("status", common.ChannelStatusManuallyDisabled).Error; err != nil {
			return err
		}
		return tx.Model(&Ability{}).Where("channel_id IN ?", ids).Update("enabled", false).Error
	})
}

func AutoDisableChannelsByTagWithReason(tag, reason string, periodEnd int64) error {
	channels, err := GetChannelsByTag(tag, false, true)
	if err != nil {
		return err
	}
	for _, channel := range channels {
		if channel == nil {
			continue
		}
		if err := AutoDisableChannelForPeriodQuota(channel.Id, "tag", tag, periodEnd, reason); err != nil {
			return err
		}
	}
	return nil
}

func EditChannelByTag(tag string, newTag *string, modelMapping *string, models *string, group *string, priority *int64, weight *uint, autoBan *int, paramOverride *string, headerOverride *string, baseURL *string) error {
	return EditChannelByTagForOwner(tag, nil, newTag, modelMapping, models, group, priority, weight, autoBan, paramOverride, headerOverride, baseURL, nil, nil)
}

func EditChannelByTagForOwner(tag string, createdBy *int, newTag *string, modelMapping *string, models *string, group *string, priority *int64, weight *uint, autoBan *int, paramOverride *string, headerOverride *string, baseURL *string, mode *string, clients []string) error {
	updateData := Channel{}
	shouldReCreateAbilities := false
	// 如果 newTag 不为空且不等于 tag，则更新 tag
	if newTag != nil && *newTag != tag {
		updateData.Tag = newTag
	}
	if modelMapping != nil {
		updateData.ModelMapping = modelMapping
	}
	if models != nil && *models != "" {
		shouldReCreateAbilities = true
		updateData.Models = *models
	}
	if group != nil && *group != "" {
		shouldReCreateAbilities = true
		updateData.Group = *group
	}
	if priority != nil {
		updateData.Priority = priority
	}
	if weight != nil {
		updateData.Weight = weight
	}
	if autoBan != nil {
		updateData.AutoBan = autoBan
	}
	if paramOverride != nil {
		updateData.ParamOverride = paramOverride
	}
	if headerOverride != nil {
		updateData.HeaderOverride = headerOverride
	}
	if baseURL != nil {
		updateData.BaseURL = baseURL
	}

	return withTagChannels(tag, createdBy, func(tx *gorm.DB, ids []int) error {
		if err := tx.Model(&Channel{}).Where("id IN ?", ids).Updates(updateData).Error; err != nil {
			return err
		}
		if mode != nil {
			if err := updateChannelClientRestrictions(tx, ids, mode, clients); err != nil {
				return err
			}
		}
		if shouldReCreateAbilities {
			channels, err := getChannelsByIDsWithDB(tx, ids)
			if err != nil {
				return err
			}
			return replaceAbilitiesForChannels(tx, channels)
		}
		updates := map[string]any{}
		if newTag != nil {
			updates["tag"] = *newTag
		}
		if priority != nil {
			updates["priority"] = *priority
		}
		if weight != nil {
			updates["weight"] = *weight
		}
		if len(updates) == 0 {
			return nil
		}
		return tx.Model(&Ability{}).Where("channel_id IN ?", ids).Updates(updates).Error
	})
}

// UpdateChannelClientRestrictionByTag merges client settings into an existing tag.
func UpdateChannelClientRestrictionByTag(tag string, newTag *string, mode *string, clients []string) error {
	if newTag != nil {
		tag = *newTag
	}
	return withTagChannels(tag, nil, func(tx *gorm.DB, ids []int) error {
		return updateChannelClientRestrictions(tx, ids, mode, clients)
	})
}

func updateChannelClientRestrictions(tx *gorm.DB, ids []int, mode *string, clients []string) error {
	var channels []*Channel
	if err := tx.Select("id", "setting").Where("id IN ?", ids).Find(&channels).Error; err != nil {
		return err
	}
	normalizedClients := dto.NormalizeClientRestrictionClients(clients)
	for _, chunk := range lo.Chunk(channels, 100) {
		updates := make(map[int]string, len(chunk))
		for _, channel := range chunk {
			settingStr, err := mergeChannelClientRestrictionSetting(channel, mode, normalizedClients)
			if err != nil {
				return err
			}
			updates[channel.Id] = settingStr
		}
		expr, args, ids := buildBatchStringCaseExpr("id", "setting", updates)
		if err := tx.Model(&Channel{}).
			Where("id IN ?", ids).
			Update("setting", gorm.Expr(expr, args...)).Error; err != nil {
			return err
		}
	}
	return nil
}

func mergeChannelClientRestrictionSetting(channel *Channel, mode *string, clients []string) (string, error) {
	settings := dto.ChannelSettings{}
	if channel.Setting != nil && *channel.Setting != "" {
		if err := common.Unmarshal([]byte(*channel.Setting), &settings); err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal setting, rewriting with merged client restriction: channel_id=%d, error=%v", channel.Id, err))
		}
	}
	if mode != nil {
		settings.ClientRestrictionMode = dto.ClientRestrictionMode(*mode)
	}
	settings.ClientRestrictionClients = clients
	settingBytes, err := common.Marshal(settings)
	if err != nil {
		return "", fmt.Errorf("failed to marshal setting: channel_id=%d, error=%v", channel.Id, err)
	}
	return string(settingBytes), nil
}

func UpdateChannelUsedQuota(id int, quota int) {
	if common.BatchUpdateEnabled {
		addNewRecord(BatchUpdateTypeChannelUsedQuota, id, quota)
		if PostUpdateChannelUsedQuotaHook != nil {
			PostUpdateChannelUsedQuotaHook(id, quota)
		}
		return
	}
	updateChannelUsedQuota(id, quota)
}

func updateChannelUsedQuota(id int, quota int) {
	err := DB.Model(&Channel{}).Where("id = ?", id).Update("used_quota", gorm.Expr("used_quota + ?", quota)).Error
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to update channel used quota: channel_id=%d, delta_quota=%d, error=%v", id, quota, err))
	}
	if PostUpdateChannelUsedQuotaHook != nil {
		PostUpdateChannelUsedQuotaHook(id, quota)
	}
}

func DeleteChannelByStatus(status int64) (int64, error) {
	result := DB.Where("status = ?", status).Delete(&Channel{})
	return result.RowsAffected, result.Error
}

func DeleteDisabledChannel() (int64, error) {
	return DeleteDisabledChannelForOwner(nil)
}

func DeleteDisabledChannelForOwner(createdBy *int) (int64, error) {
	var ids []int
	err := DB.Transaction(func(tx *gorm.DB) error {
		query := applyChannelOwnerFilter(tx.Model(&Channel{}), createdBy).
			Where("status IN ?", []int{common.ChannelStatusAutoDisabled, common.ChannelStatusManuallyDisabled})
		if err := query.Clauses(clause.Locking{Strength: "UPDATE"}).Order("id").Pluck("id", &ids).Error; err != nil {
			return err
		}
		return deleteChannelsTx(tx, ids)
	})
	return int64(len(ids)), err
}

func GetPaginatedTags(offset int, limit int) ([]*string, error) {
	return GetPaginatedTagsWithFilters(offset, limit, -1, -1)
}

func SearchTags(keyword string, group string, model string, idSort bool) ([]*string, error) {
	return SearchTagsWithFilters(keyword, group, model, idSort, -1, -1)
}

func (channel *Channel) ValidateSettings() error {
	if err := ValidatePaidServiceTierSettings(channel); err != nil {
		return err
	}
	channelParams := &dto.ChannelSettings{}
	if channel.Setting != nil && *channel.Setting != "" {
		err := common.Unmarshal([]byte(*channel.Setting), channelParams)
		if err != nil {
			return err
		}
	}
	if err := channelParams.Validate(); err != nil {
		return err
	}
	if channelParams.CRSAutoManage {
		if _, err := GetCRSSiteByID(channelParams.CRSSiteID); err != nil {
			return err
		}
	}
	return nil
}

func (channel *Channel) GetSetting() dto.ChannelSettings {
	// Channel copies can be edited or have their Setting cleared. Never use
	// cached permissions, limits or transport options for a different value.
	if cached := channel.cachedSetting; cached != nil && channel.Setting != nil && *channel.Setting == cached.raw {
		return cached.value.Clone()
	}
	setting := dto.ChannelSettings{}
	if channel.Setting != nil && *channel.Setting != "" {
		err := common.Unmarshal([]byte(*channel.Setting), &setting)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal setting: channel_id=%d, error=%v", channel.Id, err))
			// A read may operate on a partial projection or untrusted draft.
			// Never persist it as a side effect of parsing settings.
			return dto.ChannelSettings{}
		}
	}
	return setting
}

func (channel *Channel) SetSetting(setting dto.ChannelSettings) {
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to marshal setting: channel_id=%d, error=%v", channel.Id, err))
		return
	}
	channel.Setting = common.GetPointer[string](string(settingBytes))
}

func (channel *Channel) GetOtherSettings() dto.ChannelOtherSettings {
	setting := dto.ChannelOtherSettings{}
	if channel.OtherSettings != "" {
		err := common.UnmarshalJsonStr(channel.OtherSettings, &setting)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal setting: channel_id=%d, error=%v", channel.Id, err))
			return dto.ChannelOtherSettings{}
		}
	}
	return setting
}

func (channel *Channel) SetOtherSettings(setting dto.ChannelOtherSettings) {
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		common.SysLog(fmt.Sprintf("failed to marshal setting: channel_id=%d, error=%v", channel.Id, err))
		return
	}
	channel.OtherSettings = string(settingBytes)
}

func (channel *Channel) GetParamOverride() map[string]interface{} {
	paramOverride := make(map[string]interface{})
	if channel.ParamOverride != nil && *channel.ParamOverride != "" {
		err := common.Unmarshal([]byte(*channel.ParamOverride), &paramOverride)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal param override: channel_id=%d, error=%v", channel.Id, err))
		}
	}
	return paramOverride
}

func (channel *Channel) GetHeaderOverride() map[string]interface{} {
	headerOverride := make(map[string]interface{})
	if channel.HeaderOverride != nil && *channel.HeaderOverride != "" {
		err := common.Unmarshal([]byte(*channel.HeaderOverride), &headerOverride)
		if err != nil {
			common.SysLog(fmt.Sprintf("failed to unmarshal header override: channel_id=%d, error=%v", channel.Id, err))
		}
	}
	return headerOverride
}

func GetChannelsByIds(ids []int) ([]*Channel, error) {
	return getChannelsByIDsWithDB(DB, ids)
}

func getChannelsByIDsWithDB(db *gorm.DB, ids []int) ([]*Channel, error) {
	var channels []*Channel
	err := db.Where("id IN ?", ids).Find(&channels).Error
	return channels, err
}

func BatchSetChannelTag(ids []int, tag *string) error {
	return BatchSetChannelTagForOwner(ids, tag, nil)
}

func BatchSetChannelTagForOwner(ids []int, tag *string, owner *int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if owner != nil {
			if err := lockChannelIDs(tx, ids, owner); err != nil {
				return err
			}
		}
		if err := tx.Model(&Channel{}).Where("id IN ?", ids).Update("tag", tag).Error; err != nil {
			return err
		}
		channels, err := getChannelsByIDsWithDB(tx, ids)
		if err != nil {
			return err
		}
		return replaceAbilitiesForChannels(tx, channels)
	})
}

// CountAllChannels returns total channels in DB
func CountAllChannels() (int64, error) {
	var total int64
	err := DB.Model(&Channel{}).Count(&total).Error
	return total, err
}

// CountAllTags returns number of non-empty distinct tags
func CountAllTags() (int64, error) {
	return CountAllTagsWithFilters(-1, -1)
}

// Get channels of specified type with pagination
func GetChannelsByType(startIdx int, num int, idSort bool, channelType int) ([]*Channel, error) {
	var channels []*Channel
	order := "priority desc"
	if idSort {
		order = "id desc"
	}
	err := DB.Where("type = ?", channelType).Order(order).Limit(num).Offset(startIdx).Omit("key").Find(&channels).Error
	return channels, err
}

// Count channels of specific type
func CountChannelsByType(channelType int) (int64, error) {
	var count int64
	err := DB.Model(&Channel{}).Where("type = ?", channelType).Count(&count).Error
	return count, err
}

// Return map[type]count for all channels
func CountChannelsGroupByType() (map[int64]int64, error) {
	type result struct {
		Type  int64 `gorm:"column:type"`
		Count int64 `gorm:"column:count"`
	}
	var results []result
	err := DB.Model(&Channel{}).Select("type, count(*) as count").Group("type").Find(&results).Error
	if err != nil {
		return nil, err
	}
	counts := make(map[int64]int64)
	for _, r := range results {
		counts[r.Type] = r.Count
	}
	return counts, nil
}
