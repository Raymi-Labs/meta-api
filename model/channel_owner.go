package model

import (
	"errors"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func GetChannelIDsByOwner(ownerID int) ([]int, error) {
	if ownerID <= 0 {
		return []int{}, nil
	}
	var ids []int
	err := DB.Model(&Channel{}).Where("created_by = ?", ownerID).Pluck("id", &ids).Error
	if err != nil {
		return nil, err
	}
	if ids == nil {
		return []int{}, nil
	}
	return ids, nil
}

func GetAllChannelsForOwner(ownerID int, selectAll bool) ([]*Channel, error) {
	if ownerID <= 0 {
		return []*Channel{}, nil
	}
	var channels []*Channel
	query := DB.Where("created_by = ?", ownerID).Order("priority desc")
	if !selectAll {
		query = query.Omit("key")
	}
	err := query.Find(&channels).Error
	return channels, err
}

// OwnedChannelIDs checks the primary database. A routing cache on another
// instance can still contain the previous owner after a transfer.
func OwnedChannelIDs(ids []int, ownerID int) (map[int]bool, error) {
	owned := make(map[int]bool)
	if ownerID <= 0 || len(ids) == 0 {
		return owned, nil
	}
	var matches []int
	if err := DB.Model(&Channel{}).Where("id IN ? AND created_by = ?", ids, ownerID).Pluck("id", &matches).Error; err != nil {
		return nil, err
	}
	for _, id := range matches {
		owned[id] = true
	}
	return owned, nil
}

func IsChannelOwnedByUser(channelID, userID int) bool {
	if channelID <= 0 || userID <= 0 {
		return false
	}
	owned, err := OwnedChannelIDs([]int{channelID}, userID)
	return err == nil && owned[channelID]
}

var ErrChannelScope = errors.New("渠道不存在或无权访问该渠道")

// lockChannelIDs validates every ID in the same transaction as the write.
// Lock in a consistent order for overlapping batches on MySQL and PostgreSQL.
func lockChannelIDs(tx *gorm.DB, ids []int, owner *int) error {
	if len(ids) == 0 || (owner != nil && *owner <= 0) {
		return ErrChannelScope
	}
	requested := make(map[int]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return ErrChannelScope
		}
		requested[id] = struct{}{}
	}
	var found []int
	q := applyChannelOwnerFilter(tx.Model(&Channel{}), owner)
	if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", ids).Order("id").Pluck("id", &found).Error; err != nil {
		return err
	}
	if len(requested) != len(found) {
		return ErrChannelScope
	}
	return nil
}

func CountTagChannelOwnership(tag string, ownerID int) (ownCount int64, otherCount int64, err error) {
	if err = DB.Model(&Channel{}).Where("tag = ? AND created_by = ?", tag, ownerID).Count(&ownCount).Error; err != nil {
		return 0, 0, err
	}
	if err = DB.Model(&Channel{}).Where("tag = ? AND created_by <> ?", tag, ownerID).Count(&otherCount).Error; err != nil {
		return 0, 0, err
	}
	return ownCount, otherCount, nil
}

func BatchUpdateChannelOwner(ids []int, ownerID int) (int64, error) {
	if ownerID < 0 {
		return 0, ErrChannelScope
	}
	var affected int64
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockChannelIDs(tx, ids, nil); err != nil {
			return err
		}
		res := tx.Model(&Channel{}).Where("id IN ? AND created_by <> ?", ids, ownerID).Update("created_by", ownerID)
		affected = res.RowsAffected
		return res.Error
	})
	return affected, err
}

func PopulateChannelCreatorUsernames(channels []*Channel) {
	if len(channels) == 0 || DB == nil {
		return
	}
	creatorIDs := make([]int, 0)
	seen := make(map[int]struct{})
	for _, ch := range channels {
		if ch == nil || ch.CreatedBy <= 0 {
			continue
		}
		if _, ok := seen[ch.CreatedBy]; ok {
			continue
		}
		seen[ch.CreatedBy] = struct{}{}
		creatorIDs = append(creatorIDs, ch.CreatedBy)
	}
	if len(creatorIDs) == 0 {
		return
	}
	var users []struct {
		Id       int
		Username string
	}
	if err := DB.Table("users").Select("id, username").Where("id IN ?", creatorIDs).Find(&users).Error; err != nil {
		return
	}
	byID := make(map[int]string, len(users))
	for _, u := range users {
		byID[u.Id] = u.Username
	}
	for _, ch := range channels {
		if ch == nil || ch.CreatedBy <= 0 {
			continue
		}
		if username, ok := byID[ch.CreatedBy]; ok {
			ch.CreatedByUsername = username
		}
	}
}

type ChannelOwnerOption struct {
	ID          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Assignable  bool   `json:"assignable"`
}

func CanOwnChannel(user *User) bool {
	if user == nil || user.Status != common.UserStatusEnabled || user.Role < common.RoleAdminUser {
		return false
	}
	return user.Role >= common.RoleRootUser || UserHasAnyAdminPermission(user.Id, constant.PermChannelRead, constant.PermChannelReadOwn)
}

// Existing creators remain filterable after losing access. Only managers
// need additional options for staff who do not own any channel yet.
func GetChannelOwnerOptions(includeAssignable bool) ([]ChannelOwnerOption, error) {
	owners := DB.Model(&Channel{}).Select("created_by").Where("created_by > 0")
	query := DB.Model(&User{}).Select("id, username, display_name, role, status").Where("id IN (?)", owners)
	eligible := map[int]bool{}
	if includeAssignable {
		var roles []AdminRole
		if err := DB.Select("id", "permissions").Where("enabled = ?", true).Find(&roles).Error; err != nil {
			return nil, err
		}
		var roleIDs []int
		for _, role := range roles {
			perms := parseRolePermissionsJSON(role.Permissions)
			if slices.Contains(perms, constant.PermChannelRead) || slices.Contains(perms, constant.PermChannelReadOwn) {
				roleIDs = append(roleIDs, role.Id)
			}
		}
		var userIDs []int
		if len(roleIDs) > 0 {
			if err := DB.Model(&UserAdminRole{}).Where("role_id IN ?", roleIDs).Distinct("user_id").Pluck("user_id", &userIDs).Error; err != nil {
				return nil, err
			}
		}
		for _, id := range userIDs {
			eligible[id] = true
		}
		query = query.Or("status = ? AND role >= ? AND (role >= ? OR id IN ?)", common.UserStatusEnabled, common.RoleAdminUser, common.RoleRootUser, userIDs)
	}
	var users []User
	if err := query.Order("id").Find(&users).Error; err != nil {
		return nil, err
	}
	options := make([]ChannelOwnerOption, 0, len(users))
	for _, user := range users {
		assignable := includeAssignable && user.Status == common.UserStatusEnabled && user.Role >= common.RoleAdminUser && (user.Role >= common.RoleRootUser || eligible[user.Id])
		options = append(options, ChannelOwnerOption{ID: user.Id, Username: user.Username, DisplayName: user.DisplayName, Assignable: assignable})
	}
	return options, nil
}

// An upstream call can outlive a transfer. Lock the current row only after
// the call returns, so a pending probe or OAuth exchange never blocks a transfer.
func (channel *Channel) saveUpstreamResult(updates map[string]any, refreshAbilities bool, before *Channel) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var current Channel
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Omit("key").
			Where("id = ? AND created_by = ?", channel.Id, channel.CreatedBy).First(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrChannelScope
		}
		if err != nil {
			return err
		}
		// A scheduled check may finish after a batch cleanup. Never put back
		// its old models or overwrite the newly added sync exclusions.
		if before != nil && (current.Models != before.Models || current.OtherSettings != before.OtherSettings || current.GetModelMapping() != before.GetModelMapping()) {
			return ErrCleanupChanged
		}
		if err := tx.Model(&current).Updates(updates).Error; err != nil {
			return err
		}
		if refreshAbilities {
			current.Models = channel.Models
			return current.UpdateAbilities(tx)
		}
		return nil
	})
}

func (channel *Channel) SaveUpstreamModels(updateModels bool) error {
	return channel.SaveUpstreamModelsIfUnchanged(updateModels, nil)
}

func (channel *Channel) SaveUpstreamModelsIfUnchanged(updateModels bool, before *Channel) error {
	updates := map[string]any{"settings": channel.OtherSettings}
	if updateModels {
		updates["models"] = channel.Models
	}
	return channel.saveUpstreamResult(updates, updateModels, before)
}

func (channel *Channel) SaveUpstreamKey(key string) error {
	return channel.saveUpstreamResult(map[string]any{"key": key}, false, nil)
}

// ChannelModelGroup is a pair, not a grant for every model in the group.
type ChannelModelGroup struct {
	Model string
	Group string
}

// Check the current owner in the database so a transfer immediately removes
// private associations even when the shared pricing snapshot is still fresh.
func EnabledChannelModelGroupsForOwner(ownerID int) (map[ChannelModelGroup]bool, error) {
	if ownerID <= 0 {
		return nil, ErrChannelScope
	}
	return enabledChannelModelGroups(&ownerID)
}

func enabledChannelModelGroups(ownerID *int) (map[ChannelModelGroup]bool, error) {
	channels := DB.Model(&Channel{}).Select("id").Where("status = ?", common.ChannelStatusEnabled)
	if ownerID != nil {
		channels = channels.Where("created_by = ?", *ownerID)
	}
	var pairs []ChannelModelGroup
	// Preserve the exact configured spelling even on case-insensitive databases.
	err := DB.Model(&Ability{}).Select("model", "group").
		Where("enabled = ? AND channel_id IN (?)", true, channels).Find(&pairs).Error
	if err != nil {
		return nil, err
	}
	set := make(map[ChannelModelGroup]bool, len(pairs))
	for _, pair := range pairs {
		if pair.Model != "" && pair.Group != "" && pair.Group != "auto" {
			set[pair] = true
		}
	}
	return set, nil
}
