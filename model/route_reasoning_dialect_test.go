package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Connection-local tables exercise the production candidate query without
// replacing any persisted schema, including on the shared CI databases.
func TestReasoningRouteLimitsAcrossDialects(t *testing.T) {
	oldDB, pg, mysql, sqlite, cache, path := DB, common.UsingPostgreSQL, common.UsingMySQL, common.UsingSQLite, common.MemoryCacheEnabled, common.SQLitePath
	t.Cleanup(func() {
		DB, common.UsingPostgreSQL, common.UsingMySQL, common.UsingSQLite, common.MemoryCacheEnabled, common.SQLitePath = oldDB, pg, mysql, sqlite, cache, path
		initCol()
	})
	common.MemoryCacheEnabled = false
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			dsn := "local"
			switch dialect {
			case "mysql":
				dsn = os.Getenv("TEST_MYSQL_DSN")
			case "postgres":
				dsn = os.Getenv("TEST_POSTGRES_DSN")
			default:
				common.SQLitePath = filepath.Join(t.TempDir(), "catalog.db")
			}
			if dsn == "" {
				t.Skip("test DSN not configured")
			}
			t.Setenv("REASONING_TEST_DSN", dsn)
			common.UsingPostgreSQL, common.UsingMySQL, common.UsingSQLite = false, false, false
			db, err := chooseDB("REASONING_TEST_DSN", false)
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			defer sqlDB.Close()
			err = db.Connection(func(tx *gorm.DB) error {
				// Connection returns a mutable statement handle. Keep its pinned SQL connection,
				// but give nested GORM builders the fresh sessions used by the production root.
				DB = tx.Session(&gorm.Session{NewDB: true})
				require.NoError(t, tx.Exec("CREATE TEMPORARY TABLE abilities ("+commonGroupCol+" VARCHAR(64), model VARCHAR(64), channel_id INTEGER, enabled BOOLEAN)").Error)
				require.NoError(t, tx.Exec("CREATE TEMPORARY TABLE channels (id INTEGER, type INTEGER, model_mapping TEXT, setting TEXT, status INTEGER)").Error)
				raw := `{"reasoning_catalog_limits":{"future":["low","high"]}}`
				require.NoError(t, tx.Exec("INSERT INTO channels (id,type,setting,status) VALUES (1,1,?,?), (2,1,?,?)", raw, common.ChannelStatusEnabled, `{}`, common.ChannelStatusManuallyDisabled).Error)
				require.NoError(t, tx.Exec("INSERT INTO abilities ("+commonGroupCol+",model,channel_id,enabled) VALUES (?,?,?,?),(?,?,?,?),(?,?,?,?)", "g", "future", 1, true, "g", "future", 2, true, "other", "hidden", 1, true).Error)
				routes, err := enabledModelChannels([]string{"g"}, []string{"future", "hidden"}, true)
				require.NoError(t, err)
				require.Len(t, routes["future"], 1)
				require.NotNil(t, routes["future"][0].Setting)
				require.Equal(t, raw, *routes["future"][0].Setting)
				require.Empty(t, routes["hidden"])
				return nil
			})
			require.NoError(t, err)
		})
	}
}
