package model

import (
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// CHANNEL_OWNER_TEST_DSN optionally points to an empty disposable MySQL or
// PostgreSQL database. Use the production migration dialects for those runs.
func TestChannelOwnerMigrationAndTransfer(t *testing.T) {
	oldDB := DB
	oldSQLite, oldMySQL, oldPG := common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL
	common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL = false, false, false
	t.Cleanup(func() {
		DB = oldDB
		common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL = oldSQLite, oldMySQL, oldPG
		initCol()
		ResetAdminRBACCache()
	})
	var err error
	if os.Getenv("CHANNEL_OWNER_TEST_DSN") == "" {
		common.UsingSQLite = true
		initCol()
		DB, err = gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	} else {
		DB, err = chooseDB("CHANNEL_OWNER_TEST_DSN", false)
	}
	require.NoError(t, err)
	sqlDB, err := DB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	tables, err := DB.Migrator().GetTables()
	require.NoError(t, err)
	require.Empty(t, tables, "requires an empty disposable database")
	type legacyChannel struct {
		Id   int
		Key  string `gorm:"not null"`
		Name string `gorm:"index"`
	}
	require.NoError(t, DB.Table("channels").AutoMigrate(&legacyChannel{}))
	prior := &legacyChannel{Key: "old-key", Name: "original"}
	require.NoError(t, DB.Table("channels").Create(prior).Error)
	require.NoError(t, DB.AutoMigrate(&Option{}, &User{}, &AdminRole{}, &UserAdminRole{}, &Ability{}))
	perms, err := constant.NormalizeAdminPermissions(constant.LegacyChannelOpsTemplatePermissions())
	require.NoError(t, err)
	raw, err := encodeRolePermissionsJSON(perms)
	require.NoError(t, err)
	role := &AdminRole{Code: constant.AdminRoleCodeChannelOps, Name: "渠道运维", Permissions: raw, IsSystem: true, Enabled: true}
	require.NoError(t, DB.Create(role).Error)
	for attempt := 0; attempt < 2; attempt++ {
		require.NoError(t, DB.AutoMigrate(&Channel{}))
		require.NoError(t, ensureChannelColumnsSQLite())
		require.NoError(t, MigrateAdminRBAC(DB))
		require.True(t, DB.Migrator().HasIndex(&Channel{}, "idx_channels_created_by"))
		ch, err := GetChannelById(prior.Id, true)
		require.NoError(t, err)
		require.Zero(t, ch.CreatedBy)
		require.Equal(t, prior.Key, ch.Key)
		var migrated AdminRole
		require.NoError(t, DB.First(&migrated, role.Id).Error)
		require.Contains(t, parseRolePermissionsJSON(migrated.Permissions), constant.PermChannelReadOwn)
		require.NotContains(t, parseRolePermissionsJSON(migrated.Permissions), constant.PermChannelRead)
	}
	staff := &User{Username: "operator", Role: common.RoleAdminUser, Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(staff).Error)
	require.NoError(t, DB.Create(&UserAdminRole{UserId: staff.Id, RoleId: role.Id}).Error)
	options, err := GetChannelOwnerOptions(true)
	require.NoError(t, err)
	require.Len(t, options, 1)
	require.True(t, options[0].Assignable)
	n, err := BatchUpdateChannelOwner([]int{prior.Id}, staff.Id)
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	own, err := SearchChannelsWithFiltersForOwner("original", "", "", true, -1, -1, &staff.Id)
	require.NoError(t, err)
	require.Len(t, own, 1)
	tag := "private"
	require.NoError(t, BatchSetChannelTagForOwner([]int{prior.Id}, &tag, &staff.Id))
	wrong := staff.Id + 1
	other := &Channel{CreatedBy: wrong, Name: "other", Tag: &tag, Key: "other-key", Status: common.ChannelStatusManuallyDisabled}
	require.NoError(t, DB.Create(other).Error)
	require.NoError(t, DisableChannelByTagForOwner(tag, &staff.Id))
	require.ErrorIs(t, RecoverChannelForOwner(prior.Id, nil, &wrong), ErrChannelScope)
	require.NoError(t, EnableChannelByTagForOwner(tag, &staff.Id))
	var result Channel
	require.NoError(t, DB.First(&result, prior.Id).Error)
	require.Equal(t, common.ChannelStatusEnabled, result.Status)
	require.Equal(t, prior.Key, result.Key)
	require.NoError(t, DB.First(other, other.Id).Error)
	require.Equal(t, common.ChannelStatusManuallyDisabled, other.Status)
	result.Name = "changed"
	result.Group = "shared,internal"
	result.Models = "example"
	require.ErrorIs(t, result.UpdateForOwner(&wrong), ErrChannelScope)
	require.NoError(t, result.UpdateForOwner(&staff.Id))
	require.Equal(t, "changed", result.Name)
	pairs, err := EnabledChannelModelGroupsForOwner(staff.Id)
	require.NoError(t, err)
	require.Equal(t, map[ChannelModelGroup]bool{
		{Model: "example", Group: "shared"}:   true,
		{Model: "example", Group: "internal"}: true,
	}, pairs)
	others, err := EnabledChannelModelGroupsForOwner(wrong)
	require.NoError(t, err)
	require.Empty(t, others)
	all, err := enabledChannelModelGroups(nil)
	require.NoError(t, err)
	require.Equal(t, pairs, all)
	require.NoError(t, DisableChannelByTagForOwner(tag, &staff.Id))
	all, err = enabledChannelModelGroups(nil)
	require.NoError(t, err)
	require.Empty(t, all)
	require.NoError(t, EnableChannelByTagForOwner(tag, &staff.Id))
	require.ErrorIs(t, BatchDeleteChannelsForOwner([]int{prior.Id}, &wrong), ErrChannelScope)
	require.True(t, IsChannelOwnedByUser(prior.Id, staff.Id))
	require.NoError(t, BatchDeleteChannelsForOwner([]int{prior.Id}, &staff.Id))
}
