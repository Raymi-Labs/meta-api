package grouphealth

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAdminGroupTotalsAcrossDatabases(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector = sqlite.Open(":memory:")
			if dialect == "mysql" {
				if os.Getenv("TEST_MYSQL_DSN") == "" {
					t.Skip("no disposable MySQL")
				}
				driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
			}
			if dialect == "postgres" {
				if os.Getenv("TEST_POSTGRES_DSN") == "" {
					t.Skip("no disposable PostgreSQL")
				}
				driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
			}
			previous := model.DB
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			model.DB = db
			t.Cleanup(func() { model.DB = previous })
			require.NoError(t, db.Migrator().DropTable(&model.GroupHealthMinuteMetric{}, &model.GroupHealthHalfHourMetric{}))
			require.NoError(t, db.AutoMigrate(&model.GroupHealthMinuteMetric{}, &model.GroupHealthHalfHourMetric{}))
			ctx := context.Background()
			now := time.Date(2026, 12, 23, 0, 10, 37, 0, time.UTC)
			ts := now.Unix() / HalfHourBucketSeconds * HalfHourBucketSeconds
			require.NoError(t, model.SaveGroupHealthHalfHourSnapshots(ctx, []model.GroupHealthMetric{
				{ID: "x1", GroupName: "x", ModelName: "m1", BucketTs: ts, RequestCount: 4, SuccessCount: 3, ServiceFailureCount: 1, UpdatedAt: 7},
				{ID: "x2", GroupName: "x", ModelName: "m2", BucketTs: ts - HalfHourBucketSeconds, RequestCount: 6, SuccessCount: 6, UpdatedAt: 9},
				{ID: "x-old", GroupName: "x", ModelName: "m1", BucketTs: ts - 24*3600, RequestCount: 50},
				{ID: "y", GroupName: "y", ModelName: "m1", BucketTs: ts, RequestCount: 20, SuccessCount: 10},
				{ID: "auto", GroupName: "auto", ModelName: "m1", BucketTs: ts, RequestCount: 99},
			}))
			testRollingGroupTotals(t, db, now)
			result, err := AdminGroupTotals(ctx, now, 24)
			require.NoError(t, err)
			require.Equal(t, ts-47*HalfHourBucketSeconds, result.StartTime)
			require.Equal(t, HalfHourBucketSeconds, result.BucketSeconds)
			require.Len(t, result.Groups, 2)
			require.Equal(t, "y", result.Groups[0].Group)
			x := result.Groups[1]
			require.EqualValues(t, 10, x.RequestCount)
			require.EqualValues(t, 9, x.SuccessCount)
			require.EqualValues(t, 1, x.ServiceFailureCount)
			require.EqualValues(t, 9, x.UpdatedAt)
			require.InDelta(t, 90.0, *x.SuccessRate, 0.001)
		})
	}
}

func testRollingGroupTotals(t *testing.T, db *gorm.DB, now time.Time) {
	t.Helper()
	ctx := t.Context()
	current := now.Truncate(time.Minute)
	cutoff := current.Add(-time.Hour)
	a := newCollector(model.SaveGroupHealthMinuteSnapshots, MinuteBucketSeconds)
	b := newCollector(model.SaveGroupHealthMinuteSnapshots, MinuteBucketSeconds)
	ttft, completion := int64(123), int64(987)
	a.record(Sample{Group: "x", Model: "m", At: cutoff, Outcome: OutcomeSuccess})
	a.record(Sample{Group: "x", Model: "m", At: cutoff.Add(time.Minute), Outcome: OutcomeServiceFailure})
	a.record(Sample{Group: "x", Model: "m", At: now, Outcome: OutcomeSuccess, TTFTMs: &ttft, CompletionMs: &completion})
	a.record(Sample{Group: "x", Model: "m", At: now, Probe: true, Outcome: OutcomeSuccess})
	a.record(Sample{Group: "x", Model: "m", At: current.Add(time.Minute), Outcome: OutcomeSuccess})
	require.NoError(t, a.flush(ctx, now))
	a.record(Sample{Group: "x", Model: "other", At: now, Outcome: OutcomeBadRequest})
	b.record(Sample{Group: "x", Model: "m", At: now, Outcome: OutcomeClientCanceled})
	require.NoError(t, a.flush(ctx, now))
	require.NoError(t, b.flush(ctx, now))

	var stored []model.GroupHealthMinuteMetric
	require.NoError(t, db.Where("bucket_ts = ?", current.Unix()).Find(&stored).Error)
	require.Len(t, stored, 2, "one row per group, replica and minute, even after updating another model")
	result, err := AdminGroupTotals(ctx, now, 1)
	require.NoError(t, err)
	require.Equal(t, now.Add(-time.Hour).Unix(), result.StartTime)
	require.Equal(t, now.Unix(), result.EndTime)
	require.EqualValues(t, 60, result.BucketSeconds)
	require.Len(t, result.Groups, 1)
	x := result.Groups[0]
	require.EqualValues(t, 3, x.RequestCount, "exclude the minute before the cutoff, probes, user errors and future minutes")
	require.EqualValues(t, 1, x.SuccessCount)
	require.EqualValues(t, 1, x.ServiceFailureCount)
	require.EqualValues(t, 1, x.ClientCanceledCount)
	require.EqualValues(t, 1, x.ExcludedUserErrorCount)
	require.Equal(t, now.Unix(), x.UpdatedAt)
	require.Equal(t, float64(ttft), *x.AvgTTFTMs)
	require.Equal(t, float64(completion), *x.AvgCompletionMs)

	atBoundary, err := AdminGroupTotals(ctx, current, 1)
	require.NoError(t, err)
	require.Len(t, atBoundary.Groups, 1)
	require.EqualValues(t, 4, atBoundary.Groups[0].RequestCount, "include both exact minute boundaries")
	require.NoError(t, model.DeleteExpiredGroupHealthMinuteMetrics(ctx, current.Add(2*time.Hour)))
	var count int64
	require.NoError(t, db.Model(&model.GroupHealthMinuteMetric{}).Count(&count).Error)
	require.EqualValues(t, 3, count, "keep the exact two-hour boundary and newer minutes")
}

func TestAdminGroupCollectionStatusFollowsSelectedWindow(t *testing.T) {
	previousDB, previousMinute, previousHalfHour := model.DB, minuteCollector, halfHourCollector
	t.Cleanup(func() {
		model.DB, minuteCollector, halfHourCollector = previousDB, previousMinute, previousHalfHour
	})
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	require.NoError(t, db.AutoMigrate(&model.GroupHealthMinuteMetric{}, &model.GroupHealthHalfHourMetric{}))
	minuteCollector = newCollector(model.SaveGroupHealthMinuteSnapshots, MinuteBucketSeconds)
	halfHourCollector = newCollector(model.SaveGroupHealthHalfHourSnapshots, HalfHourBucketSeconds)
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	incomplete := func(hours int) bool {
		t.Helper()
		result, err := AdminGroupTotals(t.Context(), now, hours)
		require.NoError(t, err)
		return result.CollectionIncomplete
	}
	halfHourCollector.persistFailed.Store(true)
	require.False(t, incomplete(1))
	require.True(t, incomplete(24))
	halfHourCollector.persistFailed.Store(false)
	minuteCollector.persistFailed.Store(true)
	require.True(t, incomplete(1))
	require.False(t, incomplete(24))
	minuteCollector.persistFailed.Store(false)
	minuteCollector.lastDrop.Store(now.Add(-time.Hour).Unix())
	require.True(t, incomplete(1))
	minuteCollector.lastDrop.Store(now.Add(-time.Hour - time.Second).Unix())
	require.False(t, incomplete(1))
}
