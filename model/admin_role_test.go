package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// A ban written directly to the users table (redemption/content-safety review
// paths) must revoke cached admin permissions immediately, not after the TTL.
func TestAdminAccessRevokedWhenStatusSyncedDirectly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	oldDB, oldRedis := DB, common.RedisEnabled
	DB, common.RedisEnabled = db, false
	ResetAdminRBACCache()
	t.Cleanup(func() {
		DB, common.RedisEnabled = oldDB, oldRedis
		ResetAdminRBACCache()
		_ = sqlDB.Close()
	})

	require.NoError(t, db.AutoMigrate(&User{}, &Option{}))
	staff := &User{Username: "rbac_staff", Password: "password1234", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AffCode: "rbacstaff01"}
	require.NoError(t, db.Create(staff).Error)
	require.NoError(t, MigrateAdminRBAC(db))

	access, err := ResolveUserAdminAccess(staff.Id, common.RoleAdminUser)
	require.NoError(t, err)
	require.True(t, access.HasPermission(constant.PermTicketRead), "legacy admin backfilled with full staff access")

	// Same write pattern as ResolveRedemptionReviewCase: direct column update + cache sync.
	require.NoError(t, db.Model(&User{}).Where("id = ?", staff.Id).Update("status", common.UserStatusDisabled).Error)
	require.NoError(t, syncUserCacheByID(staff.Id))

	after, err := ResolveUserAdminAccess(staff.Id, common.RoleAdminUser)
	require.NoError(t, err)
	require.False(t, after.IsActive)
	require.False(t, after.HasPermission(constant.PermTicketRead))
}
