package model

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestCooldownCacheDoesNotCachePermissionOrErrors(t *testing.T) {
	setupContentSafetyViolationTestDB(t)
	id := createContentSafetyTestUser(t, "cold", common.RoleCommonUser).Id
	const now = int64(100)
	check := func(want int64) {
		t.Helper()
		got, err := GetActiveContentSafetyCooldown(id, now)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	check(0)
	// Simulate a different instance starting a cooldown without local invalidation.
	require.NoError(t, DB.Create(&ContentSafetyViolation{UserId: id, EventKey: "external", CooldownUntil: 200}).Error)
	check(200)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", id).Update("content_safety_whitelisted", true).Error)
	check(200)
	require.Eventually(t, func() bool {
		got, err := GetActiveContentSafetyCooldown(id, now)
		return err == nil && got == 0
	}, 3*time.Second, 10*time.Millisecond)

	require.NoError(t, DB.Migrator().DropTable(&ContentSafetyViolation{}))
	_, err := GetActiveContentSafetyCooldown(id, now)
	require.Error(t, err)
	require.NoError(t, DB.AutoMigrate(&ContentSafetyViolation{}))
	check(0)
}

func TestCooldownReadsBatchBeforeSelect(t *testing.T) {
	setupContentSafetyViolationTestDB(t)
	id := createContentSafetyTestUser(t, "queued", common.RoleCommonUser).Id
	key := cooldownKey{DB, id}
	var reads atomic.Int32
	require.NoError(t, DB.Callback().Row().Before("gorm:row").Register("test:count_cooldown", func(tx *gorm.DB) {
		if tx.Statement.Table == "content_safety_violations" {
			reads.Add(1)
		}
	}))
	synctest.Test(t, func(t *testing.T) {
		// An earlier in-flight SELECT returns no cooldown. A later batch
		// must use a fresh snapshot, not accept that old permission.
		first := &cooldownRead{done: make(chan struct{})}
		cooldowns.Lock()
		cooldowns.latest[key] = first
		cooldowns.Unlock()
		defer invalidateContentSafetyCooldown(id)
		const n = 64
		results := make(chan int64, n)
		for range n {
			go func() {
				got, err := GetActiveContentSafetyCooldown(id, 100)
				if err != nil {
					t.Error(err)
				}
				results <- got
			}()
		}
		synctest.Wait()
		require.Zero(t, reads.Load())
		require.NoError(t, DB.Create(&ContentSafetyViolation{UserId: id, EventKey: "external", CooldownUntil: 200}).Error)
		close(first.done)
		for range n {
			require.EqualValues(t, 200, <-results)
		}
		require.EqualValues(t, 1, reads.Load())
	})
}

func TestCooldownCommitDetachesStaleRead(t *testing.T) {
	setupContentSafetyViolationTestDB(t)
	id := createContentSafetyTestUser(t, "stale", common.RoleCommonUser).Id
	admin := createContentSafetyTestUser(t, "staff", common.RoleAdminUser)
	key := cooldownKey{DB, id}
	params := contentSafetyTestParams(id, 1, 100)
	params.BurstThreshold = 1
	result, err := RecordContentSafetyViolation(params)
	require.NoError(t, err)
	// Interleave a whitelist commit with a query that already read the old
	// cooldown. Its completion must not undo invalidation.
	stale := &cooldownRead{done: make(chan struct{}), until: result.Violation.CooldownUntil}
	cooldowns.Lock()
	cooldowns.latest[key] = stale
	cooldowns.Unlock()
	require.NoError(t, SetContentSafetyWhitelist(id, admin.Id, true))
	stale.finish(key, 100, time.Now().Add(time.Second))
	got, err := GetActiveContentSafetyCooldown(id, 100)
	require.NoError(t, err)
	require.Zero(t, got)
	require.NoError(t, SetContentSafetyWhitelist(id, admin.Id, false))
	got, err = GetActiveContentSafetyCooldown(id, 100)
	require.NoError(t, err)
	require.Equal(t, result.Violation.CooldownUntil, got)
}

func TestCooldownWhileAnotherBatchIsQueued(t *testing.T) {
	setupContentSafetyViolationTestDB(t)
	key := cooldownKey{DB, 42}
	defer invalidateContentSafetyCooldown(key.userID)
	current := &cooldownRead{done: make(chan struct{}), until: 200}
	queued := &cooldownRead{done: make(chan struct{}), previous: current}
	cooldowns.Lock()
	cooldowns.latest[key] = queued
	cooldowns.Unlock()
	current.finish(key, 100, time.Now().Add(time.Second))
	cached, ok := cooldowns.blocked.MustGet(key)
	require.True(t, ok)
	require.EqualValues(t, 200, cached)
	queued.finish(key, 100, time.Now().Add(time.Second))
	got, err := GetActiveContentSafetyCooldown(key.userID, 100)
	require.NoError(t, err)
	require.Zero(t, got)
}
