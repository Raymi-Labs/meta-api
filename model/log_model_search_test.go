package model

import (
	"cmp"
	"context"
	"os"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func openUsageLogTestDB(t *testing.T, dialect string) *gorm.DB {
	t.Helper()
	var driver gorm.Dialector
	switch dialect {
	case "sqlite":
		driver = sqlite.Open(":memory:")
	case "mysql":
		dsn := cmp.Or(os.Getenv("LOG_MODEL_TEST_MYSQL_DSN"), os.Getenv("TEST_MYSQL_DSN"))
		if dsn == "" {
			t.Skip("no isolated MySQL fixture")
		}
		driver = mysql.Open(dsn)
	case "postgres":
		dsn := cmp.Or(os.Getenv("LOG_MODEL_TEST_POSTGRES_DSN"), os.Getenv("TEST_POSTGRES_DSN"))
		if dsn == "" {
			t.Skip("no isolated PostgreSQL fixture")
		}
		driver = postgres.Open(dsn)
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestUsageLogModelSearchDialects(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := openUsageLogTestDB(t, dialect)
			err := db.Connection(func(conn *gorm.DB) error {
				conn = conn.Session(&gorm.Session{NewDB: true}) // fresh statement per query on this pinned connection
				modelType := "VARCHAR(191)"
				if dialect == "mysql" {
					modelType += " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"
				} else if dialect == "sqlite" {
					modelType += " COLLATE NOCASE"
				}
				require.NoError(t, conn.Exec("CREATE TEMPORARY TABLE logs (id INTEGER PRIMARY KEY, model_name "+modelType+", user_id INTEGER, token_id INTEGER, created_at BIGINT)").Error)
				require.NoError(t, conn.Exec("CREATE INDEX idx_fixture_model ON logs(model_name)").Error)
				original := LOG_DB
				LOG_DB = conn
				defer func() { LOG_DB = original }()
				names := []string{"gpt-5.6-sol", "gpt-5.6-sol-mini", "gpt-6.2-SOL", "sol", "terra", "A_B!", "axb!", "A%Z", "AxxZ", "Sol-ID", "sol-id", "solíd", "x", "X-more", "sol-id "}
				for i, n := range names {
					owner, token, ts := 1, 10, 100
					if i == 0 {
						ts = 50
					}
					if i == 3 {
						owner = 2
						token = 20
					}
					require.NoError(t, conn.Exec("INSERT INTO logs(id,model_name,user_id,token_id,created_at) VALUES(?,?,?,?,?)", i+1, n, owner, token, ts).Error)
				}
				run := func(owner int, scope LogScope, word, kind string, want []int, wantKind string) {
					t.Helper()
					f := AdminLogQueryFilters{Scope: scope, StartTimestamp: 100, EndTimestamp: 200}
					m, e := ResolveLogModelMatch(context.Background(), f, owner, word, kind)
					require.NoError(t, e)
					require.Equal(t, wantKind, m.Kind())
					f.ModelMatch = m
					tx := applyLogScope(conn.Table("logs"), scope).Where("created_at BETWEEN ? AND ?", 100, 200)
					if owner > 0 {
						tx = tx.Where("user_id = ?", owner)
					}
					tx, e = f.applyModel(tx)
					require.NoError(t, e)
					ids := []int{}
					require.NoError(t, tx.Order("id").Pluck("id", &ids).Error)
					require.Equal(t, want, ids)
				}
				run(1, LogScope{}, "  SOL ", "", []int{2, 3, 10, 11, 12, 15}, "contains")
				run(1, LogScope{}, "gpt-5.6-sol", "", []int{}, "exact")
				run(0, LogScope{}, "sol", "", []int{4}, "exact")
				run(0, LogScope{TokenIDs: []int{10}}, "sol", "", []int{2, 3, 10, 11, 12, 15}, "contains")
				run(0, LogScope{ExcludeTokenIDs: []int{20}}, "sol", "", []int{2, 3, 10, 11, 12, 15}, "contains")
				run(0, LogScope{TokenIDs: []int{}}, "sol", "", []int{}, "contains")
				run(1, LogScope{}, "Sol-ID", "", []int{10}, "exact")
				run(1, LogScope{}, "sol-id", "", []int{11}, "exact")
				run(1, LogScope{}, "lí", "", []int{12}, "contains")
				run(1, LogScope{}, "li", "", []int{}, "contains")
				run(1, LogScope{}, "_b!", "", []int{6}, "contains")
				run(1, LogScope{}, "%z", "", []int{8}, "contains")
				run(1, LogScope{}, "x", "", []int{13}, "exact")
				run(1, LogScope{}, "unseen", "", []int{}, "contains")
				bad := []struct {
					f       AdminLogQueryFilters
					q, mode string
				}{
					{AdminLogQueryFilters{}, "missing", ""}, // No unbounded substring scan.
					{AdminLogQueryFilters{StartTimestamp: 200, EndTimestamp: 100}, "missing", "contains"},
					{AdminLogQueryFilters{}, "", "exact"},
				}
				for _, tc := range bad {
					_, e := ResolveLogModelMatch(context.Background(), tc.f, 1, tc.q, tc.mode)
					require.Error(t, e)
				}

				return nil
			})
			require.NoError(t, err)
		})
	}
}
