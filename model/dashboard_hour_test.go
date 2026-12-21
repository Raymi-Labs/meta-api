package model

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func resetDashboardHours(t *testing.T) {
	t.Helper()
	siteDashboardCache.Purge()
	t.Cleanup(siteDashboardCache.Purge)
}

func TestDashboardVerifiedHoursAcrossDatabases(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			resetDashboardHours(t)
			db := openUsageLogTestDB(t, dialect)
			reads := 0
			require.NoError(t, db.Callback().Row().Before("gorm:row").Register("test:dashboard_reads", func(*gorm.DB) { reads++ }))
			require.NoError(t, db.Connection(func(conn *gorm.DB) error {
				conn = conn.Session(&gorm.Session{NewDB: true})
				old := LOG_DB
				LOG_DB = conn
				defer func() { LOG_DB = old }()
				charset := ""
				if dialect == "mysql" {
					charset = " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"
				}
				require.NoError(t, conn.Exec(`CREATE TEMPORARY TABLE logs (
					id INTEGER PRIMARY KEY, user_id INTEGER, username VARCHAR(64), token_id INTEGER, token_name VARCHAR(64),
					created_at BIGINT, type INTEGER, model_name VARCHAR(100), quota BIGINT, prompt_tokens BIGINT,
					completion_tokens BIGINT, other TEXT)`+charset).Error)
				require.NoError(t, conn.Exec(`INSERT INTO logs VALUES
					(1,1,'a',9,'x',3598,2,'skip',999,2,3,'invalid'),
					(2,1,'a',9,'x',3599,2,'before',40,12,1,'{"model_ratio":1}'),
					(3,1,'a',9,'x',3600,2,'a,b',100,30,12,'{"billing_unit":"token","cache_tokens":14,"prompt_tokens_semantic":"non_cache","cache_creation_tokens_1h":7}'),
					(4,2,'b',0,'模型测试',3600,2,'a,b',18,100,10,'{"model_ratio":1,"prompt_tokens_semantic":"inclusive","cache_tokens":25}'),
					(5,2,'b',1,'模型测试',7199,2,'中文',12,100,10,'{"model_ratio":1,"prompt_tokens_semantic":"inclusive","cache_tokens":11}'),
					(6,2,'b',NULL,NULL,7200,6,'a,b',303,0,0,'{"billing_unit":"token"}'),
					(7,2,'b',2,'t',7201,2,'图片',15,0,0,'{"task_id":"aj","billing_unit":"task"}'),
					(8,1,'a',2,'t',9400,2,'图片',2,1,0,'{"model_price":0.4,"request_path":"/v1/images/generations"}'),
					(9,2,'b',2,'t',10799,2,'中文',12,99,0,'{"cache_tokens":12,"model_ratio":1}'),
					(10,1,'a',3,'y',10800,2,'after',7,1,2,NULL),
					(11,1,'a',3,'y',10801,2,'skip',999,2,3,'invalid'),
					(12,1,'a',3,'y',8000,5,'skip',999,2,3,'invalid')`).Error)
				ctx := context.Background()
				check := func(start, end int64) DashboardUsage {
					t.Helper()
					// The uncached API still uses the original flat GORM scan.
					want, err := GetDashboardUsage(ctx, start, end, 0, "", false)
					require.NoError(t, err)
					got, err := GetCachedDashboardUsage(ctx, start, end, 0, "", false)
					require.NoError(t, err)
					require.Equal(t, want, got)
					return got
				}
				cold := check(3599, 10801)
				require.Equal(t, 2, siteDashboardCache.Len())
				require.Negative(t, cold.Summary.Quota)
				require.EqualValues(t, 7, cold.Summary.Requests)
				require.EqualValues(t, 25, cold.Summary.CacheReadTokens)
				cold.Rows[1].Quota = 123456 // caller mutations must not poison later hits
				reads = 0
				check(3600, 10800)
				require.Equal(t, 2, reads, "warm request should need one statement plus the oracle")
				check(3601, 10801)
				check(3599, 10799)
				check(7200, 10800)
				for _, scope := range []struct {
					id    int
					name  string
					users bool
				}{{1, "", false}, {0, "b", false}, {0, "", true}} {
					want, err := GetDashboardUsage(ctx, 3599, 10801, scope.id, scope.name, scope.users)
					require.NoError(t, err)
					got, err := GetCachedDashboardUsage(ctx, 3599, 10801, scope.id, scope.name, scope.users)
					require.NoError(t, err)
					require.Equal(t, want, got)
				}
				// Each input can change while the ID, row count and window stay the same.
				for _, update := range []string{
					"quota=91", "prompt_tokens=36", "completion_tokens=52", "model_name='renamed'",
					"token_name='模型测试'", "token_id=0", "other='{\"model_ratio\":1,\"cache_tokens\":90}'",
					"type=6", "created_at=10000",
				} {
					require.NoError(t, conn.Exec("UPDATE logs SET "+update+" WHERE id=3").Error)
					check(3599, 10801)
					check(3599, 10801)
				}
				require.NoError(t, conn.Exec("INSERT INTO logs VALUES (13,2,'b',3,'late',4900,2,'新',33,0,1,'{}')").Error)
				check(3599, 10801)
				require.NoError(t, conn.Exec("DELETE FROM logs WHERE id=4").Error)
				check(3599, 10801)
				require.NoError(t, conn.Exec("DELETE FROM logs WHERE created_at >= 3600 AND created_at < 7200").Error)
				check(3599, 10801)
				require.NoError(t, conn.Exec("UPDATE logs SET other='broken' WHERE id=8").Error)
				got, err := GetCachedDashboardUsage(ctx, 3599, 10801, 0, "", false)
				require.ErrorContains(t, err, "无法解析")
				require.Equal(t, DashboardUsage{}, got)
				require.NoError(t, conn.Exec("DELETE FROM logs").Error)
				require.Empty(t, check(3599, 10801).Rows)
				checkDashboardDecodeBatches(t, conn, check)
				return nil
			}))
		})
	}
}

// Reuse the same batch slots several times, including partial hours and
// sparse metadata. A reused struct must not inherit fields from an older row.
func checkDashboardDecodeBatches(t *testing.T, conn *gorm.DB, check func(int64, int64) DashboardUsage) {
	t.Helper()
	siteDashboardCache.Purge()
	type event struct {
		ID, Type, TokenId, PromptTokens, CompletionTokens, Quota int
		CreatedAt                                                int64
		ModelName, TokenName, Other                              string
	}
	rows := make([]event, 1031)
	for i := range rows {
		row := event{ID: i + 1, Type: LogTypeConsume, TokenId: 1, TokenName: "t", ModelName: "文本", Quota: i + 1, PromptTokens: 100, CompletionTokens: 3, CreatedAt: 3599 + int64(i*71%7202)}
		switch i % 5 {
		case 0:
			row.Other = `{"billing_unit":"token","cache_tokens":25,"prompt_tokens_semantic":"inclusive","cache_creation_tokens_1h":1}`
		case 1:
			row.Other = `{"task_billing":{"id":"A"},"model_price":0.3}`
			row.ModelName = "图片"
		case 2:
			row.Type = LogTypeRefund
		case 3:
			row.TokenId, row.TokenName = 0, "模型测试"
			row.Other = `{"model_ratio":1,"cache_tokens":12}`
		case 4:
			row.Other = `{}`
		}
		rows[i] = row
	}
	rows[310].CreatedAt, rows[512].CreatedAt = 10800, 3599
	// Hit the byte limit before the row limit. MySQL's TEXT is limited to 64 KiB.
	for i := 60; i < 76; i++ {
		rows[i].Other = strings.Repeat(" ", 20000) + `{"billing_unit":"token"}`
	}
	if conn.Dialector.Name() == "sqlite" {
		rows[521].Other = strings.Repeat(" ", dashboardBatchBytes+1) + `{"model_ratio":1}`
	}
	require.NoError(t, conn.Table("logs").CreateInBatches(&rows, 64).Error)
	check(3599, 10801)
	require.Equal(t, 2, siteDashboardCache.Len())
	check(3599, 10801)
	require.NoError(t, conn.Exec("UPDATE logs SET quota=77 WHERE id=517").Error)
	check(3600, 10800)
	siteDashboardCache.Purge()
	require.NoError(t, conn.Exec("UPDATE logs SET other='invalid' WHERE id=365").Error)
	got, err := GetCachedDashboardUsage(context.Background(), 3599, 10801, 0, "", false)
	require.ErrorContains(t, err, "无法解析")
	require.Equal(t, DashboardUsage{}, got)
	require.Zero(t, siteDashboardCache.Len())
}

func TestDashboardDecodeCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	decoder := &dashboardDecoder{batches: make([]dashboardDecodeBatch, 2)}
	defer decoder.wait()
	target := &dashboardHourScan{fresh: newDashboardUsageAccumulator(3599, 7201, false)}
	for range len(decoder.batches[0].items) + 1 {
		require.NoError(t, decoder.push(ctx, target, dashboardUsageLog{CreatedAt: 3599, Type: LogTypeConsume, Quota: 1, Other: "{}"}))
	}
	cancel()
	require.ErrorIs(t, decoder.flush(ctx), context.Canceled)
	require.Empty(t, target.fresh.buckets)
}

func TestDashboardVerifiedHourLimits(t *testing.T) {
	setupCacheRateScanDB(t)
	resetDashboardHours(t)
	ctx := context.Background()
	for i := 0; i < 8; i++ {
		require.NoError(t, LOG_DB.Create(&Log{CreatedAt: int64(3600 + i*470), Type: LogTypeConsume, ModelName: "m", Quota: 1 << 50}).Error)
	}
	want, err := GetDashboardUsage(ctx, 3600, 7200, 0, "", false)
	require.ErrorContains(t, err, "超出安全范围")
	got, err := GetCachedDashboardUsage(ctx, 3600, 7200, 0, "", false)
	require.ErrorContains(t, err, "超出安全范围")
	require.Equal(t, want, got)
	require.NoError(t, LOG_DB.Model(&Log{}).Where("id = ?", 8).Update("type", LogTypeRefund).Error)
	got, err = GetCachedDashboardUsage(ctx, 3600, 7200, 0, "", false)
	require.NoError(t, err)
	require.EqualValues(t, 6<<50, got.Summary.Quota)
	require.NoError(t, LOG_DB.Model(&Log{}).Where("id > 0").Update("quota", 1).Error)
	got, err = GetCachedDashboardUsage(ctx, 3600, 7200, 0, "", false)
	require.NoError(t, err)
	require.Len(t, got.Rows, 1)
	got, err = queryDashboardUsage(ctx, 3600, 7200, 0, "", false, 7, true)
	require.ErrorContains(t, err, "记录过多")
	require.Equal(t, DashboardUsage{}, got)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	got, err = GetCachedDashboardUsage(canceled, 3600, 7200, 0, "", false)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, DashboardUsage{}, got)
}

func TestDashboardVerifiedHourConcurrentReaders(t *testing.T) {
	setupCacheRateScanDB(t)
	resetDashboardHours(t)
	pool, err := LOG_DB.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1) // the in-memory SQLite database is connection-local
	require.NoError(t, LOG_DB.Create(&Log{CreatedAt: 4600, Type: LogTypeConsume, ModelName: "m", Quota: 99}).Error)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for range 10 {
				got, err := GetCachedDashboardUsage(context.Background(), 3600, 7200, 0, "", false)
				if err != nil || len(got.Rows) != 1 || got.Rows[0].Quota != 99 {
					t.Errorf("invalid concurrent result: %+v, %v", got, err)
					return
				}
				got.Rows[0].Quota = 1
			}
		})
	}
	wg.Wait()
}

func TestDashboardHourRetryDiscardsEdges(t *testing.T) {
	setupCacheRateScanDB(t)
	resetDashboardHours(t)
	ctx := context.Background()
	read := func() DashboardUsage {
		t.Helper()
		got, err := GetCachedDashboardUsage(ctx, 3599, 7201, 0, "", false)
		require.NoError(t, err)
		return got
	}
	for _, at := range []int64{3599, 3600, 7200} {
		require.NoError(t, LOG_DB.Create(&Log{CreatedAt: at, Type: LogTypeConsume, Quota: 1}).Error)
	}
	require.EqualValues(t, 3, read().Summary.Quota)
	require.NoError(t, LOG_DB.Model(&Log{}).Where("created_at = ?", 3600).Update("quota", 10).Error)
	reads := 0
	require.NoError(t, LOG_DB.Callback().Row().Before("gorm:row").Register("test:change_edges", func(*gorm.DB) {
		reads++
		if reads == 2 {
			require.NoError(t, LOG_DB.Model(&Log{}).Where("created_at <> ?", 3600).Update("quota", 100).Error)
		}
	}))
	got := read()
	require.Equal(t, 2, reads)
	require.EqualValues(t, 210, got.Summary.Quota)
	require.EqualValues(t, 100, got.Rows[0].Quota)
	require.EqualValues(t, 100, got.Rows[2].Quota)
	require.Equal(t, got, read())
	require.Equal(t, 3, reads)
}

func TestDashboardHourGlobalBucketLimit(t *testing.T) {
	setupCacheRateScanDB(t)
	resetDashboardHours(t)
	// 25 individually cacheable hours, just at the limit. Adding a single
	// row in a partial hour must fail even with every full hour already hot.
	require.NoError(t, LOG_DB.Exec(`WITH RECURSIVE seq(n) AS (
		SELECT 0 UNION ALL SELECT n+1 FROM seq WHERE n<24999
	) INSERT INTO logs(created_at, type, quota, model_name)
	SELECT 3600*(1+n/1000),2,1,'model-'||(n%1000) FROM seq`).Error)
	ctx := context.Background()
	got, err := GetCachedDashboardUsage(ctx, 3600, 26*3600, 0, "", false)
	require.NoError(t, err)
	require.Len(t, got.Rows, dashboardUsageBucketLimit)
	require.Equal(t, 25, siteDashboardCache.Len())
	require.NoError(t, LOG_DB.Create(&Log{CreatedAt: 3599, Type: LogTypeConsume, Quota: 4}).Error)
	got, err = GetCachedDashboardUsage(ctx, 3599, 26*3600, 0, "", false)
	require.ErrorContains(t, err, "分组过多")
	require.Equal(t, DashboardUsage{}, got)
}
