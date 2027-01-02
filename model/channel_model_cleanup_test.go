package model

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestCleanupUsageNotMissingOrZero(t *testing.T) {
	setupChannelQueryTestDB(t)
	original := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = original })
	logs, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := logs.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	LOG_DB = logs
	ctx := context.Background()
	ids := []int{1, 2}
	const now = 1700000000
	counts, err := CleanupSuccessCounts(ctx, ids, now)
	require.Error(t, err)
	require.Nil(t, counts)
	require.NoError(t, logs.AutoMigrate(&Log{}))
	require.NoError(t, logs.Create(&[]Log{
		{ChannelId: 1, ModelName: "a", CreatedAt: now - 7*86400, Type: LogTypeConsume},
		{ChannelId: 1, ModelName: "a", CreatedAt: now - 7*86400 - 1, Type: LogTypeConsume},
		{ChannelId: 1, ModelName: "a", CreatedAt: now, Type: LogTypeError},
		{ChannelId: 1, ModelName: "A", CreatedAt: now, Type: LogTypeConsume},
		{ChannelId: 1, ModelName: "A", CreatedAt: now, Type: LogTypeConsume},
		{ChannelId: 2, ModelName: "a", CreatedAt: now + 1, Type: LogTypeConsume},
		{ChannelId: 3, ModelName: "a", CreatedAt: now, Type: LogTypeConsume},
	}).Error)
	counts, err = CleanupSuccessCounts(ctx, ids, now)
	require.NoError(t, err)
	require.Equal(t, map[int]map[string]int64{1: {"a": 1, "A": 2}}, counts)
	common.LogConsumeEnabled = false
	counts, err = CleanupSuccessCounts(ctx, ids, now)
	require.NoError(t, err)
	require.Nil(t, counts)
}

func TestCleanupAtomicFailureAndCache(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := capabilitySyncTestDB(t, dialect)
			for range 2 {
				require.NoError(t, db.AutoMigrate(&Channel{}, &ChannelModelCleanup{}))
			}
			oldCache, oldGroups, oldChannels := common.MemoryCacheEnabled, group2model2channels, channelsIDM
			common.MemoryCacheEnabled = true
			t.Cleanup(func() {
				common.MemoryCacheEnabled = oldCache
				group2model2channels = oldGroups
				channelsIDM = oldChannels
			})
			for _, name := range []string{"one", "two"} {
				c := Channel{Name: name, CreatedBy: 42, Status: common.ChannelStatusEnabled, Models: "unchanged,cut,keep", Key: "fixture", Group: "standard,vip"}
				require.NoError(t, c.Insert())
			}
			var ids []int
			require.NoError(t, db.Model(&Channel{}).Order("id").Pluck("id", &ids).Error)
			ctx := context.Background()
			rows, err := CleanupChannels(ctx, ids, nil)
			require.NoError(t, err)
			targets := []CleanupTarget{}
			for _, c := range rows {
				targets = append(targets, CleanupTarget{ID: c.Id, Version: c.CleanupVersion(), Models: []string{"cut"}})
			}
			// Unrelated paused bindings must remain untouched. An inconsistent selected
			// binding on the second channel must roll back the first and the audit row.
			require.NoError(t, db.Model(&Ability{}).Where("model = ?", "unchanged").Update("enabled", false).Error)
			require.NoError(t, db.Model(&Ability{}).Where("model = ? AND channel_id = ?", "cut", ids[1]).Update("enabled", false).Error)
			risks, err := ReviewCleanup(ctx, rows, targets)
			require.NoError(t, err)
			require.Len(t, risks, 2)
			_, err = ApplyCleanup(ctx, 42, nil, "manual", common.GetUUID(), targets, risks)
			require.ErrorIs(t, err, ErrCleanupChanged)
			var n int64
			require.NoError(t, db.Model(&ChannelModelCleanup{}).Count(&n).Error)
			require.Zero(t, n)
			after, err := CleanupChannels(ctx, ids, nil)
			require.NoError(t, err)
			for i, c := range after {
				require.Equal(t, rows[i].Models, c.Models)
				require.Equal(t, rows[i].OtherSettings, c.OtherSettings)
			}
			require.NoError(t, db.Model(&Ability{}).Where("model = ?", "cut").Update("enabled", true).Error)
			batch, err := ApplyCleanup(ctx, 42, nil, "manual", common.GetUUID(), targets, risks)
			require.NoError(t, err)
			InitChannelCache()
			require.Empty(t, group2model2channels["vip"]["cut"])
			require.Len(t, group2model2channels["standard"]["keep"], 2)
			require.Empty(t, group2model2channels["standard"]["unchanged"])
			require.NoError(t, UndoCleanup(ctx, 42, nil, batch))
			InitChannelCache()
			require.Len(t, group2model2channels["vip"]["cut"], 2)
			require.Empty(t, group2model2channels["standard"]["unchanged"])
		})
	}
}
