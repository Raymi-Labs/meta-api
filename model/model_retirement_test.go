package model

import (
	"context"
	"strconv"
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

func TestRetirementBatchAtomicity(t *testing.T) {
	setupModelPermissionTestDB(t)
	require.NoError(t, DB.AutoMigrate(&ModelRetirement{}, &ModelRetirementEvent{}))
	for _, name := range []string{"first", "second", "untouched"} {
		created, err := ProposeRetirement(ModelRetirement{ModelName: name, Source: "fixture", OfficialDate: "2030-03-04"}, 8)
		require.NoError(t, err)
		require.True(t, created)
	}
	now := time.Now().Unix()
	decide := func(targets RetirementSelection, action string) error {
		return DecideRetirements(targets, 8, action, now+3600, now)
	}
	for _, bad := range []RetirementSelection{nil, {{1, 0}}, {{0, 1}}, {{1, 1}, {1, 1}}, {{1, 1}, {1, 2}}, {{1, 1}, {99, 2}}, make(RetirementSelection, MaxRetirementSelection+1)} {
		require.ErrorIs(t, decide(bad, "retire_now"), ErrRetirementConflict)
	}
	require.NoError(t, DecideRetirement(2, 1, 8, "ignore", 0, now))
	require.ErrorIs(t, decide(RetirementSelection{{1, 1}, {2, 2}}, "retire_now"), ErrRetirementConflict)
	require.NoError(t, DecideRetirement(2, 2, 8, "reopen", 0, now))
	require.ErrorIs(t, decide(RetirementSelection{{1, 1}, {2, 1}}, "ignore"), ErrRetirementConflict)
	// No updates of the first row or partial audit survive a failure on the second.
	var n int64
	require.NoError(t, DB.Model(&ModelRetirementEvent{}).Count(&n).Error)
	require.Equal(t, int64(5), n)
	require.NoError(t, decide(RetirementSelection{{2, 3}, {1, 1}}, "approve"))
	var rows []ModelRetirement
	require.NoError(t, DB.Order("id").Find(&rows).Error)
	for _, r := range rows[:2] {
		require.Equal(t, now+3600, r.EffectiveAt)
		require.Equal(t, RetirementScheduled, r.Status(now))
	}
	require.Equal(t, RetirementPending, rows[2].Review)
	require.NoError(t, decide(RetirementSelection{{1, 2}, {2, 4}}, "cancel"))
	require.NoError(t, decide(RetirementSelection{{1, 3}, {2, 5}}, "reopen"))
	require.NoError(t, decide(RetirementSelection{{1, 4}, {2, 6}}, "retire_now"))
	require.NoError(t, decide(RetirementSelection{{1, 5}, {2, 7}}, "restore"))
	require.NoError(t, DB.Model(&ModelRetirementEvent{}).Count(&n).Error)
	require.Equal(t, int64(15), n)
}

func TestRetirementSelectionLimit(t *testing.T) {
	setupModelPermissionTestDB(t)
	require.NoError(t, DB.AutoMigrate(&ModelRetirement{}, &ModelRetirementEvent{}))
	targets := make(RetirementSelection, MaxRetirementSelection)
	records := make([]ModelRetirement, len(targets))
	for i := range targets {
		targets[i] = RetirementTarget{ID: i + 1, Revision: 1}
		records[i] = ModelRetirement{ID: i + 1, ModelName: "model-" + strconv.Itoa(i), Review: RetirementPending, Revision: 1}
	}
	require.NoError(t, DB.CreateInBatches(&records, 50).Error)
	require.False(t, append(targets, RetirementTarget{ID: len(targets) + 1, Revision: 1}).Valid())
	require.NoError(t, DecideRetirements(targets, 7, "ignore", 0, time.Now().Unix()))
	var n int64
	require.NoError(t, DB.Model(&ModelRetirementEvent{}).Where("actor_id = ? AND action = ?", 7, "ignore").Count(&n).Error)
	require.Equal(t, int64(len(targets)), n)
}
