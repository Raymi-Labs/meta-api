package model

import (
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestContentLogPolicyTransactionAndReload(t *testing.T) {
	oldDB, oldOptions := DB, common.OptionMap
	t.Cleanup(func() { DB, common.OptionMap = oldDB, oldOptions })
	t.Cleanup(operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{}))
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	defer pool.Close()
	DB, common.OptionMap = db, map[string]string{}
	require.NoError(t, DB.AutoMigrate(&Option{}))
	encode := func(enabled, ids string) string {
		fields := map[string]string{}
		for field, v := range operation_setting.ContentLogDefaults() {
			fields[operation_setting.ContentLogPrefix+field] = v
		}
		fields["content_log_setting.enabled"] = enabled
		fields["content_log_setting.include_users"] = ids
		if enabled == "true" {
			fields["content_log_setting.max_request_chars"] = "0"
			fields["content_log_setting.max_response_chars"] = "0"
		}
		payload, err := common.Marshal(fields)
		require.NoError(t, err)
		return string(payload)
	}
	const key = operation_setting.ContentLogBundleKey
	on, off := encode("true", "42"), encode("false", "")
	require.NoError(t, UpdateOption(key, off))
	// Force a failure after SQLite has started applying the batch.
	require.NoError(t, db.Exec("CREATE TRIGGER reject_scope BEFORE UPDATE ON options WHEN NEW.key = 'content_log_setting.include_users' BEGIN SELECT RAISE(ABORT, 'simulated failure'); END").Error)
	require.Error(t, UpdateOption(key, on))
	require.False(t, operation_setting.GetContentLogSetting().Enabled)
	require.Equal(t, "false", common.OptionMap["content_log_setting.enabled"])
	rows, err := AllOption()
	require.NoError(t, err)
	loadContentLogOptions(rows)
	require.False(t, operation_setting.GetContentLogSetting().Enabled)
	require.NoError(t, db.Exec("DROP TRIGGER reject_scope").Error)
	require.Error(t, UpdateOption("Content_Log_Setting.Enabled", "true"))
	require.NoError(t, UpdateOption(key, on))
	rows, err = AllOption()
	require.NoError(t, err)
	loadContentLogOptions([]*Option{{Key: "content_log_setting.enabled", Value: "true"}})
	require.False(t, operation_setting.GetContentLogSetting().Enabled)
	loadContentLogOptions(rows)
	require.True(t, operation_setting.GetContentLogSetting().Enabled)
	require.Zero(t, operation_setting.GetContentLogSetting().MaxRequestChars)
	require.Zero(t, operation_setting.GetContentLogSetting().MaxResponseChars)
	require.Equal(t, "0", common.OptionMap["content_log_setting.max_request_chars"])
	require.False(t, operation_setting.GetContentLogSetting().MatchesUser(7, "other"))

	var wg sync.WaitGroup
	for _, payload := range []string{on, off} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 24; i++ {
				if err := UpdateOption(key, payload); err != nil {
					t.Error(err)
					return
				}
				snap := operation_setting.GetContentLogSetting()
				if snap.Enabled && snap.MatchesUser(7, "other") {
					t.Error("enabled with empty allowlist")
					return
				}
			}
		}()
	}
	wg.Wait()
	before := operation_setting.GetContentLogSetting().ContentLogSetting
	rows, err = AllOption()
	require.NoError(t, err)
	loadContentLogOptions(rows)
	require.Equal(t, before, operation_setting.GetContentLogSetting().ContentLogSetting)
}
