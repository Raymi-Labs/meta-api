package grouphealth

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestVideoTaskTiming(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { checkVideoTiming(t, sqlite.Open(":memory:")) })
	if dsn := os.Getenv("TEST_MYSQL_DSN"); dsn != "" {
		t.Run("mysql", func(t *testing.T) { checkVideoTiming(t, mysql.Open(dsn)) })
	}
	if dsn := os.Getenv("TEST_POSTGRES_DSN"); dsn != "" {
		t.Run("postgres", func(t *testing.T) { checkVideoTiming(t, postgres.Open(dsn)) })
	}
}

func checkVideoTiming(t *testing.T, driver gorm.Dialector) {
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	// Roll back fixtures even when using a shared disposable test schema.
	require.NoError(t, db.AutoMigrate(&model.Task{}, &model.ModelPermission{}, &model.GroupHealthMetric{}, &model.GroupHealthHalfHourMetric{}))
	tx := db.Begin()
	require.NoError(t, tx.Error)
	before := model.DB
	model.DB = tx
	model.InvalidateModelPermissionCache()
	t.Cleanup(func() {
		tx.Rollback()
		model.DB = before
		model.InvalidateModelPermissionCache()
		conn, _ := db.DB()
		_ = conn.Close()
	})

	const name = "MiniMax-H3"
	ctx := context.Background()
	now := time.Unix(1800000000, 0).Truncate(time.Hour).Add(45 * time.Minute)
	base := now.Truncate(time.Hour).Unix()
	task := func(group, origin, action string, status model.TaskStatus, submit, start, finish int64) {
		t.Helper()
		require.NoError(t, tx.Create(&model.Task{
			Group: group, Status: status, Action: action,
			SubmitTime: submit, StartTime: start, FinishTime: finish,
			Properties: model.Properties{OriginModelName: origin, UpstreamModelName: name},
		}).Error)
	}
	const generate, success = constant.TaskActionGenerate, model.TaskStatusSuccess
	task("VideoQA", name, generate, success, base, base+2, base+10)
	task("VideoQA", name, generate, success, base+2, 0, base+42)
	task("VideoQA", name, constant.TaskActionRemix, success, base+1850, base+1850, base+1880)
	task("VideoQA", name, generate, success, base, base+100, base+20) // invalid start, valid completion
	task("VideoQA", name, generate, success, base-25*3600, 0, base-25*3600+100)
	task("videoqa", name, generate, success, base, base+150, base+250)
	task("VideoQA", "minimax-h3", generate, success, base, base+100, base+200)
	task("VideoQA", name, generate, model.TaskStatusFailure, base, base+150, base+200)
	task("VideoQA", name, "MUSIC", success, base, base+100, base+200)
	task("VideoQA", name, generate, success, base+500, base, base+100)
	task("VideoQA", name, generate, success, base, base, now.Unix()+1)
	require.NoError(t, model.SaveGroupHealthHalfHourSnapshots(ctx, []model.GroupHealthMetric{{
		ID: "video-timing-probe", GroupName: "VideoQA", ModelName: name, BucketTs: base, ProbeCount: 1, ProbeSuccessCount: 1,
	}}))
	role := common.RoleCommonUser
	groups := []string{"VideoQA"}
	detail, err := QueryWithBucket(ctx, groups, name, role, now, 24, HalfHourBucketSeconds)
	require.NoError(t, err)
	g := detail.Groups[0]
	require.EqualValues(t, 1000, *g.AvgVideoWaitMs)
	require.EqualValues(t, 25000, *g.AvgVideoCompletionMs)
	require.EqualValues(t, 0, *g.Series[len(g.Series)-1].AvgVideoWaitMs)
	require.Nil(t, g.Series[0].AvgVideoCompletionMs)
	require.Nil(t, g.AvgTTFTMs)
	require.Zero(t, g.RequestCount)
	require.EqualValues(t, 1, g.UptimeSampleCount)
	require.EqualValues(t, 100, *g.UptimeRate)
	cards, err := QueryModels(ctx, groups, []string{name}, role, 72, now)
	require.NoError(t, err)
	require.EqualValues(t, 40000, *cards.Models[0].AvgVideoCompletionMs)
	require.Equal(t, g.AvgVideoWaitMs, cards.Models[0].AvgVideoWaitMs)
	empty, err := QueryModels(ctx, nil, []string{name}, role, 24, now)
	require.NoError(t, err)
	require.Nil(t, empty.Models[0].AvgVideoWaitMs)
	require.NoError(t, (&model.ModelPermission{ModelName: name, NameRule: model.NameRuleExact,
		VisibilityScope: model.ModelPermissionScopeAdminOnly, CallScope: model.ModelPermissionScopeAll}).Insert())
	hidden, err := QueryWithBucket(ctx, groups, name, role, now, 24, HalfHourBucketSeconds)
	require.NoError(t, err)
	require.Nil(t, hidden.Groups[0].AvgVideoCompletionMs)
}
