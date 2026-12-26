package model

import (
	"context"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestRetirementScheduleSafety(t *testing.T) {
	setupModelPermissionTestDB(t)
	old := retirementRules.Load()
	t.Cleanup(func() { retirementRules.Store(old) })
	ctx := context.Background()
	require.NoError(t, DB.AutoMigrate(&ModelRetirement{}, &ModelRetirementEvent{}, &Channel{}))
	mapping := `{"one":"hop","hop":"anthropic/old-1","mixed":"old-1"}`
	require.NoError(t, DB.Create(&Channel{Name: "one", Key: "fixture", Models: "one,mixed,old-1", ModelMapping: &mapping}).Error)
	other := `{"mixed":"active"}`
	require.NoError(t, DB.Create(&Channel{Name: "two", Key: "fixture", Models: "mixed", ModelMapping: &other}).Error)
	require.NoError(t, (&ModelPermission{ModelName: "old-1", CallScope: ModelPermissionScopeAdminOnly}).Insert())
	row := ModelRetirement{ModelName: "old-1", Source: "https://platform.claude.com/docs/en/about-claude/model-deprecations", OfficialDate: "2026-12-01", Review: RetirementApproved, EffectiveAt: 1}
	yes, err := ProposeRetirement(row, 0)
	require.NoError(t, err)
	require.True(t, yes)
	var stored ModelRetirement
	require.NoError(t, DB.First(&stored).Error)
	require.Equal(t, RetirementPending, stored.Review)
	require.NoError(t, RefreshRetirements(ctx))
	require.False(t, ModelRetired("old-1"))
	now := time.Now().Unix()
	decide := func(version int, action string, at int64) error {
		return DecideRetirement(stored.ID, version, 7, action, at, now)
	}
	require.ErrorIs(t, decide(1, "approve", now-1), ErrRetirementConflict)
	require.NoError(t, decide(1, "approve", now+86400))
	require.NoError(t, RefreshRetirements(ctx))
	require.False(t, ModelRetired("old-1"))
	require.Equal(t, now+86400, RetirementTime("one"))
	require.ErrorIs(t, decide(1, "retire_now", 0), ErrRetirementConflict)
	require.ErrorIs(t, decide(2, "restore", 0), ErrRetirementConflict)
	require.NoError(t, decide(2, "cancel", 0))
	require.NoError(t, decide(3, "reopen", 0))
	require.NoError(t, decide(4, "retire_now", 0))
	require.NoError(t, RefreshRetirements(ctx))
	for _, name := range []string{"old-1", "old-1-openai-compact", "anthropic/old-1", "one"} {
		require.True(t, ModelRetired(name), name)
		require.False(t, IsModelCallableByRole(name, common.RoleRootUser))
		require.False(t, IsModelVisibleToRole(name, common.RoleCommonUser))
	}
	require.False(t, ModelRetired("mixed"))
	require.False(t, ModelRetired("old-10"))
	require.False(t, ModelRetired("unknown/old-1"))
	require.True(t, ChannelModelRetired(&Channel{ModelMapping: &mapping}, "mixed"))
	require.False(t, ChannelModelRetired(&Channel{ModelMapping: &other}, "mixed"))
	require.Equal(t, []string{"mixed"}, FilterModelsByVisibility([]string{"old-1", "mixed"}, common.RoleRootUser))
	require.Empty(t, FilterPricingByVisibility([]Pricing{{ModelName: "one"}}, common.RoleRootUser))
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.Error(t, RefreshRetirements(canceled))
	require.True(t, ModelRetired("old-1"))
	require.ErrorIs(t, decide(5, "cancel", 0), ErrRetirementConflict)
	require.NoError(t, decide(5, "restore", 0))
	require.NoError(t, RefreshRetirements(ctx))
	require.False(t, ModelRetired("one"))
	require.False(t, IsModelCallableByRole("old-1", common.RoleCommonUser))
	require.True(t, IsModelCallableByRole("old-1", common.RoleRootUser))
	yes, err = ProposeRetirement(row, 0)
	require.NoError(t, err)
	require.False(t, yes)
	var n int64
	require.NoError(t, DB.Model(&ModelRetirementEvent{}).Count(&n).Error)
	require.Equal(t, int64(6), n)
	require.NoError(t, DB.Migrator().DropTable(&ModelRetirementEvent{}))
	require.Error(t, decide(6, "reopen", 0))
	require.NoError(t, DB.First(&stored).Error)
	require.Equal(t, RetirementIgnored, stored.Review)
}

func TestRetirementCutoffWithoutRefresh(t *testing.T) {
	now := time.Now().Unix()
	plan := ModelRetirement{Review: RetirementApproved, EffectiveAt: now + 1}
	require.Equal(t, RetirementScheduled, plan.Status(now))
	require.Equal(t, RetirementActive, plan.Status(now+1))
	old := retirementRules.Load()
	t.Cleanup(func() { retirementRules.Store(old) })
	retirementRules.Store(&retirementSchedule{models: map[string]int64{"cutoff": now + 1}})
	require.Eventually(t, func() bool { return ModelRetired("cutoff") }, 2*time.Second, 20*time.Millisecond)
	require.True(t, ChannelModelRetired(&Channel{ModelMapping: common.GetPointer(`{"alias":"cutoff"}`)}, "alias"))
	require.False(t, ModelRetired("cutoff-new"))
}
