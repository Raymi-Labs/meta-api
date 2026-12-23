package model

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func userWriteRefsForTest(id int) int {
	mysqlUserWrites.Lock()
	defer mysqlUserWrites.Unlock()
	if entry := mysqlUserWrites.active[id]; entry != nil {
		return entry.refs
	}
	return 0
}

func TestMySQLUserWritesReleaseOnErrorAndPanic(t *testing.T) {
	original := common.UsingMySQL
	t.Cleanup(func() { common.UsingMySQL = original })
	const id = 901
	common.UsingMySQL = false
	require.NoError(t, withUserWrite(id, func() error {
		require.Zero(t, userWriteRefsForTest(id))
		return nil
	}))

	common.UsingMySQL = true
	failure := errors.New("failed transaction")
	require.ErrorIs(t, withUserWrite(id, func() error { return failure }), failure)
	require.Zero(t, userWriteRefsForTest(id))
	require.PanicsWithValue(t, failure, func() {
		_ = withUserWrite(id, func() error { panic(failure) })
	})
	require.Zero(t, userWriteRefsForTest(id))
}

func TestMySQLUserWritesWaitBeforeConnection(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql"} {
		t.Run(dialect, func(t *testing.T) {
			quotaNoticeTestDB(t, dialect)
			oldSQLite, oldMySQL := common.UsingSQLite, common.UsingMySQL
			oldRedis, oldBatch := common.RedisEnabled, common.BatchUpdateEnabled
			t.Cleanup(func() {
				common.UsingSQLite, common.UsingMySQL = oldSQLite, oldMySQL
				common.RedisEnabled, common.BatchUpdateEnabled = oldRedis, oldBatch
			})
			// Also exercise MySQL queueing on the one-connection SQLite fixture
			// when the optional disposable MySQL database is unavailable.
			common.UsingSQLite, common.UsingMySQL = dialect == "sqlite", true
			common.RedisEnabled, common.BatchUpdateEnabled = false, false
			require.NoError(t, DB.AutoMigrate(&User{}, &PulseFundingLedger{}, &PulseWalletReservation{}))
			pool, err := DB.DB()
			require.NoError(t, err)
			pool.SetMaxOpenConns(1)
			createUser := func() int {
				user := User{Username: common.GetUUID(), AffCode: common.GetUUID()[:12], Quota: 100}
				require.NoError(t, DB.Create(&user).Error)
				return user.Id
			}
			hot, other := createUser(), createUser()
			const n = 8
			prefix := common.GetUUID()
			errs := make(chan error, n)
			var wg sync.WaitGroup
			defer wg.Wait()
			err = withUserWrite(hot, func() error {
				for i := range n {
					wg.Go(func() {
						_, e := ReserveChatWalletQuota(hot, fmt.Sprintf("%s-%d", prefix, i), 10, 1, 1)
						errs <- e
					})
					wg.Go(func() { UpdateUserUsedQuotaAndRequestCount(hot, 2) })
					wg.Go(func() { UpdateUserUsedQuota(hot, 1) })
					wg.Go(func() { UpdateUserRequestCount(hot) })
				}
				require.Eventually(t, func() bool {
					return userWriteRefsForTest(hot) == 1+4*n
				}, 5*time.Second, time.Millisecond)
				require.Zero(t, pool.Stats().InUse)
				done := make(chan struct{})
				wg.Go(func() {
					UpdateUserUsedQuotaAndRequestCount(other, 5)
					close(done)
				})
				select {
				case <-done:
					require.Equal(t, 5, readFundingUser(t, other).UsedQuota)
				case <-time.After(5 * time.Second):
					t.Fatal("unrelated user blocked by the busy wallet")
				}
				return nil
			})
			require.NoError(t, err)
			wg.Wait()
			close(errs)
			for err := range errs {
				require.NoError(t, err)
			}
			require.Zero(t, userWriteRefsForTest(hot))
			require.Zero(t, userWriteRefsForTest(other))
			user := readFundingUser(t, hot)
			require.Equal(t, 100-n, user.Quota)
			require.Equal(t, 3*n, user.UsedQuota)
			require.Equal(t, 2*n, user.RequestCount)
			var ledgerRows int64
			require.NoError(t, DB.Model(&PulseFundingLedger{}).Where("user_id = ?", hot).Count(&ledgerRows).Error)
			require.EqualValues(t, n, ledgerRows)
		})
	}
}
