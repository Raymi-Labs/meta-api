package model

import (
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestMySQLPoolBudget(t *testing.T) {
	for _, tc := range []struct{ limit, shared, split int }{
		{1, 1, 1}, {151, 56, 28}, {320, 120, 60}, {600, 225, 112}, {100000, 1000, 1000},
	} {
		require.Equal(t, tc.shared, mysqlPoolBudget(tc.limit, false))
		require.Equal(t, tc.split, mysqlPoolBudget(tc.limit, true))
	}
}

func TestSQLPoolConfiguration(t *testing.T) {
	for _, dialect := range []string{"sqlite", "postgres", "mysql"} {
		t.Run(dialect, func(t *testing.T) {
			quotaNoticeTestDB(t, dialect)
			pool, err := DB.DB()
			require.NoError(t, err)
			old := common.UsingMySQL
			common.UsingMySQL = dialect == "mysql"
			t.Cleanup(func() { common.UsingMySQL = old })
			t.Setenv("LOG_SQL_DSN", "")
			t.Setenv("SQL_MAX_OPEN_CONNS", "")
			t.Setenv("SQL_MAX_IDLE_CONNS", "")
			check := func(want int) {
				t.Helper()
				configureSQLPool(pool, DB.Dialector.Name())
				require.Equal(t, want, pool.Stats().MaxOpenConnections)
			}
			if dialect != "mysql" {
				check(1000)
				t.Setenv("SQL_MAX_OPEN_CONNS", "0")
				check(0)
			} else {
				var limit int
				require.NoError(t, pool.QueryRow("SELECT @@GLOBAL.max_connections").Scan(&limit))
				want := mysqlPoolBudget(limit, false)
				check(want)
				t.Setenv("SQL_MAX_OPEN_CONNS", "0")
				check(want)
				t.Setenv("SQL_MAX_OPEN_CONNS", "100001")
				check(want)
				t.Setenv("SQL_MAX_OPEN_CONNS", "invalid")
				check(want)
				t.Setenv("LOG_SQL_DSN", "postgres://other/database")
				check(want)
				t.Setenv("LOG_SQL_DSN", "mysql-log-schema")
				check(mysqlPoolBudget(limit, true))
				t.Setenv("SQL_MAX_OPEN_CONNS", strconv.Itoa(limit-1))
				check(limit - 1)
			}
			t.Setenv("SQL_MAX_OPEN_CONNS", "3")
			check(3)
			// A fourth operation waits for an existing connection, independent
			// of the SQL driver's own connection limit.
			var release func() error
			for range 3 {
				c, err := pool.Conn(t.Context())
				require.NoError(t, err)
				defer c.Close()
				release = c.Close
			}
			before := pool.Stats().WaitCount
			done := make(chan error, 1)
			go func() { done <- pool.PingContext(t.Context()) }()
			require.Eventually(t, func() bool { return pool.Stats().WaitCount > before }, time.Second, time.Millisecond)
			require.Equal(t, 3, pool.Stats().InUse)
			require.NoError(t, release())
			require.NoError(t, <-done)
		})
	}
}

func TestMySQLPoolProbeFailureUsesBoundedDefault(t *testing.T) {
	quotaNoticeTestDB(t, "sqlite")
	pool, err := DB.DB()
	require.NoError(t, err)
	t.Setenv("LOG_SQL_DSN", "")
	t.Setenv("SQL_MAX_OPEN_CONNS", "")
	// Simulate a proxy which rejects the MySQL system-variable query.
	configureSQLPool(pool, "mysql")
	require.Equal(t, 56, pool.Stats().MaxOpenConnections)
	require.NoError(t, pool.Ping())
}
