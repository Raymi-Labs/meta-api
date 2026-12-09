package model

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConcurrentBatchAndQuotaDataFlush(t *testing.T) {
	db := setupBatchUpdateTestDB(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	require.NoError(t, db.AutoMigrate(&QuotaData{}))
	require.NoError(t, db.Create(&User{Id: 42, Username: "flush-user"}).Error)
	batchUpdaterStopped.Store(false)
	quotaDataUpdaterStopped.Store(false)
	t.Cleanup(func() { batchUpdaterStopped.Store(false); quotaDataUpdaterStopped.Store(false) })
	const workers, records = 12, 500
	var writers, refreshers sync.WaitGroup
	start, abort := make(chan struct{}), make(chan struct{})
	for range workers {
		writers.Add(1)
		go func() {
			defer writers.Done()
			<-start
			for range records {
				addNewRecord(BatchUpdateTypeUsedQuota, 42, 2)
				addNewRecord(BatchUpdateTypeRequestCount, 42, 1)
				LogQuotaData(42, "flush-user", "test", 2, 7200, 3)
			}
		}()
	}
	for range 3 {
		refreshers.Add(1)
		go func() {
			defer refreshers.Done()
			<-start
			for {
				select {
				case <-abort:
					return
				default:
				}
				if !stepBatchUpdater() || !stepQuotaDataUpdater(true) {
					return
				}
			}
		}()
	}
	close(start)
	writers.Wait() // HTTP drain: every request has published its delta.
	FlushBatchUpdater()
	FlushQuotaDataCache()
	close(abort)
	refreshers.Wait()
	var user User
	require.NoError(t, db.First(&user, 42).Error)
	require.Equal(t, workers*records*2, user.UsedQuota)
	require.Equal(t, workers*records, user.RequestCount)
	var rows []QuotaData
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, workers*records, rows[0].Count)
	require.Equal(t, user.UsedQuota, rows[0].Quota)
	require.Equal(t, workers*records*3, rows[0].TokenUsed)
	// A worker awakened after the barrier must not consume a new bucket.
	addNewRecord(BatchUpdateTypeRequestCount, 42, 1)
	LogQuotaData(42, "flush-user", "test", 1, 7200, 1)
	require.False(t, stepBatchUpdater())
	require.False(t, stepQuotaDataUpdater(true))
	require.Len(t, CacheQuotaData, 1)
	require.Len(t, batchUpdateStores[BatchUpdateTypeRequestCount], 1)
	FlushBatchUpdater()
	FlushQuotaDataCache()
	require.Empty(t, CacheQuotaData)
}

func TestFlushQuotaDataWithoutDBPreservesUnwrittenBucket(t *testing.T) {
	oldDB, oldCache := DB, CacheQuotaData
	DB, CacheQuotaData = nil, make(map[string]*QuotaData)
	t.Cleanup(func() {
		DB, CacheQuotaData = oldDB, oldCache
		quotaDataUpdaterStopped.Store(false)
		batchUpdaterStopped.Store(false)
	})
	LogQuotaData(8, "unavailable", "test", 5, 7200, 4)
	SaveQuotaDataCache()
	FlushQuotaDataCache()
	FlushBatchUpdater()
	require.Len(t, CacheQuotaData, 1)
	require.False(t, stepQuotaDataUpdater(true))
	require.False(t, stepBatchUpdater())
}

func TestQuotaDataFlushAfterBothSlotsCreatedBucket(t *testing.T) {
	db := setupBatchUpdateTestDB(t)
	conn, err := db.DB()
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, db.AutoMigrate(&QuotaData{}))
	for range 2 {
		require.NoError(t, db.Create(&QuotaData{UserID: 7, Username: "overlap", ModelName: "test", CreatedAt: 7200, Count: 1, Quota: 10}).Error)
	}
	LogQuotaData(7, "overlap", "test", 20, 7200, 1)
	SaveQuotaDataCache()
	var total struct {
		Count int
		Quota int
	}
	require.NoError(t, db.Table("quota_data").Select("sum(count) as count, sum(quota) as quota").Scan(&total).Error)
	require.Equal(t, 3, total.Count)
	require.Equal(t, 40, total.Quota)
}
