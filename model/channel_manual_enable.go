package model

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

func getMultiKeySizeForRecovery(channel *Channel) int {
	if channel == nil {
		return 0
	}
	size := channel.ChannelInfo.MultiKeySize
	if size <= 0 {
		size = len(channel.GetKeys())
	}
	return size
}

func clearChannelStatusMetadata(channel *Channel) {
	if channel == nil {
		return
	}
	info := channel.GetOtherInfo()
	delete(info, "status_reason")
	delete(info, "status_time")
	channel.SetOtherInfo(info)
}

func RecoverChannelForManualEnable(channelId int) error {
	return RecoverChannelForOwner(channelId, nil, nil)
}

func RecoverChannelKeyForManualEnable(channelId int, keyIndex int) error {
	return RecoverChannelForOwner(channelId, &keyIndex, nil)
}

func RecoverChannelForOwner(channelID int, keyIndex, owner *int) error {
	ids := []int{channelID}
	var channels []*Channel
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockChannelIDs(tx, ids, owner); err != nil {
			return err
		}
		var err error
		channels, err = recoverLockedChannels(tx, ids, keyIndex)
		return err
	})
	if err != nil {
		return err
	}
	return clearRecoveredCooldowns(channels, keyIndex)
}

func RecoverChannelsByTagForManualEnable(tag string) error {
	return RecoverChannelsByTagForManualEnableForOwner(tag, nil)
}

func RecoverChannelsByTagForManualEnableForOwner(tag string, createdBy *int) error {
	var channels []*Channel
	err := withTagChannels(tag, createdBy, func(tx *gorm.DB, ids []int) error {
		var err error
		channels, err = recoverLockedChannels(tx, ids, nil)
		return err
	})
	if err != nil {
		return err
	}
	return clearRecoveredCooldowns(channels, nil)
}

// Update only recovery fields and the corresponding abilities, using the
// same locked IDs even if someone concurrently renames or transfers a tag.
func recoverLockedChannels(tx *gorm.DB, ids []int, keyIndex *int) ([]*Channel, error) {
	channels, err := getChannelsByIDsWithDB(tx, ids)
	if err != nil {
		return nil, err
	}
	for _, channel := range channels {
		channel.Status = common.ChannelStatusEnabled
		clearChannelStatusMetadata(channel)
		ClearPeriodQuotaMeta(channel)
		channel.ClearPendingDisable()
		info := &channel.ChannelInfo
		if info.IsMultiKey {
			if keyIndex == nil {
				info.MultiKeyStatusList = make(map[int]int)
				info.MultiKeyDisabledReason = make(map[int]string)
				info.MultiKeyDisabledTime = make(map[int]int64)
				info.MultiKeyPendingDisableUntil = make(map[int]int64)
				info.MultiKeyPendingDisableReason = make(map[int]string)
			} else {
				if *keyIndex < 0 || *keyIndex >= getMultiKeySizeForRecovery(channel) {
					return nil, fmt.Errorf("key index out of range")
				}
				delete(info.MultiKeyStatusList, *keyIndex)
				delete(info.MultiKeyDisabledTime, *keyIndex)
				delete(info.MultiKeyDisabledReason, *keyIndex)
				delete(info.MultiKeyPendingDisableUntil, *keyIndex)
				delete(info.MultiKeyPendingDisableReason, *keyIndex)
			}
		}
		if err := tx.Model(channel).Select("status", "other_info", "channel_info").Updates(channel).Error; err != nil {
			return nil, err
		}
	}
	err = tx.Model(&Ability{}).Where("channel_id IN ?", ids).Update("enabled", true).Error
	return channels, err
}

// Redis operations must not hold database locks.
func clearRecoveredCooldowns(channels []*Channel, keyIndex *int) error {
	for _, channel := range channels {
		if !channel.ChannelInfo.IsMultiKey {
			continue
		}
		if keyIndex != nil {
			return ClearMultiKeyCooldown(channel.Id, *keyIndex)
		}
		if err := ClearAllMultiKeyCooldown(channel.Id, getMultiKeySizeForRecovery(channel)); err != nil {
			return err
		}
	}
	return nil
}
