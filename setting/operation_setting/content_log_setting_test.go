package operation_setting

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestContentLogSettingDefaultsAndValidation(t *testing.T) {
	restore := SetContentLogSetting(defaultContentLogSetting())
	defer restore()

	snap := GetContentLogSetting()
	require.False(t, snap.Enabled)
	require.Equal(t, 100, snap.SampleRate)
	require.Equal(t, 50, snap.MaxRecordsPerUserPerDay)
	require.Equal(t, 32768, snap.MaxRequestChars)
	require.Equal(t, 32768, snap.MaxResponseChars)
	require.Equal(t, 14, snap.RetentionDays)
	require.True(t, snap.RecordOnlySuccess)
	require.True(t, snap.IncludeSystemPrompt)
	require.True(t, snap.IncludeReasoning)

	require.NoError(t, ValidateContentLogOption("content_log_setting.enabled", "true"))
	require.Error(t, ValidateContentLogOption("content_log_setting.enabled", "not-a-bool"))
	require.NoError(t, ValidateContentLogOption("content_log_setting.sample_rate", "25"))
	require.Error(t, ValidateContentLogOption("content_log_setting.sample_rate", "0"))
	require.Error(t, ValidateContentLogOption("content_log_setting.sample_rate", "101"))
	require.NoError(t, ValidateContentLogOption("content_log_setting.max_records_per_user_per_day", "0"))
	require.Error(t, ValidateContentLogOption("content_log_setting.max_records_per_user_per_day", "-1"))
	require.NoError(t, ValidateContentLogOption("content_log_setting.max_request_chars", "65536"))
	require.Error(t, ValidateContentLogOption("content_log_setting.max_request_chars", "512"))
	require.Error(t, ValidateContentLogOption("content_log_setting.max_response_chars", "999999"))
	require.NoError(t, ValidateContentLogOption("content_log_setting.retention_days", "30"))
	require.Error(t, ValidateContentLogOption("content_log_setting.retention_days", "400"))
	require.Error(t, ValidateContentLogOption("content_log_setting.unknown", "1"))
}

func TestContentLogSettingFilters(t *testing.T) {
	restore := SetContentLogSetting(ContentLogSetting{
		Enabled:       true,
		IncludeUsers:  "12, Alice\nbob",
		ExcludeUsers:  "99, Bob",
		IncludeGroups: "default, vip",
		ExcludeGroups: "vip",
		IncludeModels: "claude-*, gpt-5.2",
	})
	defer restore()

	snap := GetContentLogSetting()
	require.True(t, snap.MatchesUser(12, "someone"))
	require.True(t, snap.MatchesUser(5, "alice"))
	require.False(t, snap.MatchesUser(7, "bob")) // exclude wins
	require.False(t, snap.MatchesUser(99, "alice"))
	require.False(t, snap.MatchesUser(15, "charlie"))

	require.True(t, snap.MatchesGroup("DEFAULT"))
	require.False(t, snap.MatchesGroup("vip"))
	require.False(t, snap.MatchesGroup("svip"))

	require.True(t, snap.MatchesModel("claude-sonnet-4-6"))
	require.True(t, snap.MatchesModel("GPT-5.2"))
	require.False(t, snap.MatchesModel("gemini-2.5-pro"))
}
