package model

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

// TestRouteInsightTablesAcrossDialects exercises the route insight tables on
// every configured database: AutoMigrate twice, UUID-row upserts, window
// queries and retention deletes.
func TestRouteInsightTablesAcrossDialects(t *testing.T) {
	oldPG, oldSQLite, oldMySQL, oldDB := common.UsingPostgreSQL, common.UsingSQLite, common.UsingMySQL, DB
	t.Cleanup(func() {
		common.UsingPostgreSQL, common.UsingSQLite, common.UsingMySQL, DB = oldPG, oldSQLite, oldMySQL, oldDB
		initCol()
	})
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var dsn string
			switch dialect {
			case "sqlite":
				dsn = "local"
				previousPath := common.SQLitePath
				common.SQLitePath = filepath.Join(t.TempDir(), "route.db")
				t.Cleanup(func() { common.SQLitePath = previousPath })
			case "mysql":
				dsn = os.Getenv("TEST_MYSQL_DSN")
			case "postgres":
				dsn = os.Getenv("TEST_POSTGRES_DSN")
			}
			if dsn == "" {
				t.Skip("test database DSN is not configured")
			}
			t.Setenv("ROUTE_INSIGHT_TEST_DSN", dsn)
			common.UsingPostgreSQL, common.UsingSQLite, common.UsingMySQL = false, false, false
			db, err := chooseDB("ROUTE_INSIGHT_TEST_DSN", false)
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { _ = sqlDB.Close() })
			DB = db
			initCol()
			for _, table := range []any{&RouteAttemptMetric{}, &RouteShadowMetric{}, &RouteShadowMinuteMetric{}} {
				_ = db.Migrator().DropTable(table)
			}
			t.Cleanup(func() {
				for _, table := range []any{&RouteAttemptMetric{}, &RouteShadowMetric{}, &RouteShadowMinuteMetric{}} {
					_ = db.Migrator().DropTable(table)
				}
			})
			for i := 0; i < 2; i++ {
				require.NoError(t, db.AutoMigrate(&RouteAttemptMetric{}, &RouteShadowMetric{}, &RouteShadowMinuteMetric{}))
			}

			// Upgrade an old table without provenance; existing rows remain real traffic.
			require.NoError(t, db.Migrator().DropColumn(&RouteAttemptMetric{}, "Probe"))
			require.NoError(t, db.Omit("Probe").Create(&RouteAttemptMetric{ID: "legacy", ChannelID: 9, GroupName: "g", ModelName: "old"}).Error)
			require.NoError(t, db.AutoMigrate(&RouteAttemptMetric{}))
			var legacy RouteAttemptMetric
			require.NoError(t, db.First(&legacy, "id = ?", "legacy").Error)
			require.False(t, legacy.Probe)
			require.NoError(t, db.Delete(&RouteAttemptMetric{}, "id = ?", "legacy").Error)
			ctx := context.Background()
			now := time.Now()
			ts := now.Unix() / 60 * 60
			rows := []RouteAttemptMetric{
				{ID: "00000000-0000-0000-0000-00000000000a", BucketTs: ts, ChannelID: 1, GroupName: "g", ModelName: "m", AttemptCount: 3, SuccessCount: 2, ServiceFailureCount: 1, TTFTHistogram: "[1,1,0,0,0,0,0,0,0,0,0,0,0]", UpdatedAt: now.Unix()},
				{ID: "00000000-0000-0000-0000-00000000000b", BucketTs: now.Add(-4 * 24 * time.Hour).Unix(), ChannelID: 1, GroupName: "g", ModelName: "m", AttemptCount: 9},
			}
			require.NoError(t, SaveRouteAttemptSnapshots(ctx, rows))
			rows[0].AttemptCount, rows[0].SuccessCount = 5, 4
			require.NoError(t, SaveRouteAttemptSnapshots(ctx, rows), "re-saving the same UUID overwrites totals")
			got, err := QueryRouteAttemptMetrics(ctx, now.Add(-time.Hour).Unix(), now.Unix(), "m")
			require.NoError(t, err)
			require.Len(t, got, 1)
			require.EqualValues(t, 5, got[0].AttemptCount)
			require.Equal(t, rows[0].TTFTHistogram, got[0].TTFTHistogram)

			require.NoError(t, SaveRouteAttemptSnapshots(ctx, []RouteAttemptMetric{{ID: "probe", BucketTs: ts, ChannelID: 1, GroupName: "g", ModelName: "m", Probe: true, AttemptCount: 10, SuccessCount: 10}}))
			historical, historyErr := QueryRouteAttemptHistory(ctx, now)
			require.NoError(t, historyErr)
			require.Equal(t, []RouteAttemptHistory{{
				ChannelID: 1, ModelName: "m", HourSuccess: 4, HourFailures: 1, DaySuccess: 4, DayFailures: 1,
			}}, historical, "exclude probes and expired rows in both windows")
			shadow := []RouteShadowMetric{{ID: "00000000-0000-0000-0000-00000000000c", BucketTs: now.Unix() / 3600 * 3600, ModelName: "m", RouteShadowCounters: RouteShadowCounters{DecisionCount: 2, DisagreeCount: 1}}}
			require.NoError(t, SaveRouteShadowSnapshots(ctx, shadow))
			shadow[0].DecisionCount = 3
			require.NoError(t, SaveRouteShadowSnapshots(ctx, shadow))
			shadows, err := QueryRouteShadowMetrics(ctx, now.Add(-2*time.Hour).Unix(), now.Unix(), "")
			require.NoError(t, err)
			require.Len(t, shadows, 1)
			require.EqualValues(t, 3, shadows[0].DecisionCount)
			minute := []RouteShadowMetric{
				{ID: "current-minute", ModelName: "m", BucketTs: ts, RouteShadowCounters: RouteShadowCounters{DecisionCount: 1}},
				{ID: "old-minute", ModelName: "m", BucketTs: ts - 3*3600, RouteShadowCounters: RouteShadowCounters{DecisionCount: 5}},
			}
			require.NoError(t, SaveRouteShadowMinuteSnapshots(ctx, minute))
			minute[0].DecisionCount++
			require.NoError(t, SaveRouteShadowMinuteSnapshots(ctx, minute))
			require.NoError(t, DeleteExpiredRouteInsightMetrics(ctx, now))
			kept, err := QueryRouteShadowMinuteMetrics(ctx, 0, now.Unix(), "m")
			require.NoError(t, err)
			require.Equal(t, minute[:1], kept)
			hourly, err := QueryRouteShadowMetrics(ctx, 0, now.Unix(), "m")
			require.NoError(t, err)
			require.Equal(t, shadow, hourly)
			all, err := QueryRouteAttemptMetrics(ctx, 0, now.Unix(), "")
			require.NoError(t, err)
			require.Len(t, all, 2, "attempt rows older than 3 days are removed")

			// Both cutoffs are inclusive. Merge groups/replicas by exact route,
			// retaining only the four outcomes that contribute to Window.Evidence.
			require.NoError(t, SaveRouteAttemptSnapshots(ctx, []RouteAttemptMetric{
				{ID: "hour", BucketTs: ts - 3600, ChannelID: 1, ModelName: "m", GroupName: "g", SuccessCount: 2, RateLimitedCount: 1},
				{ID: "replica", BucketTs: ts - 3600, ChannelID: 1, ModelName: "m", GroupName: "g", UnknownFailureCount: 2, UserErrorCount: 10},
				{ID: "earlier", BucketTs: ts - 3660, ChannelID: 1, ModelName: "m", GroupName: "other", ServiceFailureCount: 2, LocalDeliveryCount: 10},
				{ID: "day", BucketTs: ts - 86400, ChannelID: 1, ModelName: "m", GroupName: "other", SuccessCount: 3, ClientCanceledCount: 10, CapacityRejectedCount: 10},
				{ID: "expired", BucketTs: ts - 86460, ChannelID: 1, ModelName: "m", SuccessCount: 100},
				{ID: "future", BucketTs: ts + 60, ChannelID: 1, ModelName: "m", ServiceFailureCount: 100},
			}))
			historical, historyErr = QueryRouteAttemptHistory(ctx, time.Unix(ts, 0))
			require.NoError(t, historyErr)
			require.Equal(t, []RouteAttemptHistory{{
				ChannelID: 1, ModelName: "m", HourSuccess: 6, HourFailures: 4, DaySuccess: 9, DayFailures: 6,
			}}, historical)
		})
	}
}
