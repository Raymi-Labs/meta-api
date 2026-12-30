package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestRetirementDiscoveryIsReviewOnly(t *testing.T) {
	db := setupModelSyncTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Model{}, &model.Channel{}, &model.Ability{}, &model.ModelRetirement{}, &model.ModelRetirementEvent{}, &model.RetirementSourceCheck{}))
	require.NoError(t, db.Create(&model.Ability{ChannelId: 1, Group: "default", Model: "old-1", Enabled: true}).Error)
	ctx := context.Background()
	t.Cleanup(func() {
		db.Where("1 = 1").Delete(&model.ModelRetirement{})
		require.NoError(t, model.RefreshRetirements(ctx))
	})
	const body = "| Model ID | Deprecation date | Retirement date | Recommended replacement |\n| --- | --- | --- | --- |\n| `old-1` | Jan 1, 2025 | March 12, 2027 | `new-2` |\n| unlisted | Jan 1, 2025 | 2027-03-12 | n |\n"
	fetch := func(_ context.Context, src string) ([]byte, error) {
		switch src {
		case retirementSources[0]:
			return []byte(body), nil
		case retirementSources[1]:
			return nil, errors.New("unreachable")
		}
		return []byte("<html>no table</html>"), nil
	}
	start := time.Now().Truncate(time.Second)
	for week := range 2 {
		_, err := scanRetirementSources(ctx, start.Add(time.Duration(week)*retirementDiscoveryInterval), fetch)
		require.NoError(t, err)
	}
	var rows []model.ModelRetirement
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	row := rows[0]
	require.Equal(t, "2027-03-12", row.OfficialDate)
	require.Equal(t, "new-2", row.Replacement)
	require.Equal(t, model.RetirementPending, row.Review)
	var failed int64
	require.NoError(t, db.Model(&model.RetirementSourceCheck{}).Where("success = ?", false).Count(&failed).Error)
	require.Equal(t, int64(len(retirementSources)-1), failed)
	require.NoError(t, model.DecideRetirement(row.ID, 1, 99, "retire_now", 0, time.Now().Unix()))
	require.NoError(t, model.RefreshRetirements(ctx))
	_, scanErr := scanRetirementSources(ctx, start.Add(2*retirementDiscoveryInterval), fetch)
	require.NoError(t, scanErr)
	require.NoError(t, model.RefreshRetirements(ctx))
	require.True(t, model.ModelRetired(row.ModelName))
	added, _ := collectPendingUpstreamModelChangesFromModels(nil, []string{"old-1", "old-10"}, nil, nil)
	require.Equal(t, []string{"old-10"}, added)
	result := testChannel(&model.Channel{Models: "old-1"}, 1, "old-1", "", nil, nil)
	require.True(t, result.skipHealthCheck())
	require.Error(t, result.localErr)
	for _, s := range []string{"http://developers.openai.com/docs", "https://developers.openai.com.example.org/models", "https://example.org@developers.openai.com/docs", "https://example.org/"} {
		require.False(t, officialRetirementLink(s))
	}
	for _, s := range retirementSources {
		require.True(t, officialRetirementLink(s))
	}
	_, err := model.ProposeRetirement(model.ModelRetirement{ModelName: common.DeepSeekToolModel("/v1/tools/search"), Source: "x", OfficialDate: "2025-01-01"}, 1)
	require.Error(t, err)
}

func TestRetirementEvidenceRequiresExplicitDate(t *testing.T) {
	for _, s := range []string{"|Model|Deprecation date|\n|old|2027-01-01|", "|Model|Shutdown date|\n|old|Earliest 2027-01-01|", "|Model|Shutdown date|\n|old|01/02/2027|", "|Model|Shutdown date|\n|old|2027-02-30|"} {
		_, err := parseRetirementTable([]byte(s), "test")
		require.Error(t, err)
	}
	out, err := parseRetirementTable([]byte(`<table><tr><th>Shutdown date</th><th>Deprecated model</th></tr><tr><td>January 2, 2027</td><td><code>old-1</code></td></tr></table>`), "test")
	require.NoError(t, err)
	require.Equal(t, "2027-01-02", out[0].OfficialDate)
}

func TestRetirementDeepSeekUndatedAliases(t *testing.T) {
	evidence := `<p>Use <code>deepseek-flash</code> as the model name.</p><p>The legacy names <code>deepseek-one</code> and <code>deepseek-two</code> are still accepted, but the corresponding models have been retired.</p>`
	entries, err := parseRetirementTable([]byte(evidence), deepSeekRetirementSource)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	require.Empty(t, entries[0].OfficialDate)
	require.Equal(t, "deepseek-flash", entries[1].Replacement)
	_, err = parseRetirementTable([]byte(`<p>Use deepseek-flash as the model name.</p>`), deepSeekRetirementSource)
	require.Error(t, err)
}

func TestRetirementWeeklyDiscoveryResumesAfterRestart(t *testing.T) {
	db := setupModelSyncTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Model{}, &model.Ability{}, &model.RetirementSourceCheck{}))
	const week = 168 * time.Hour
	start := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	var calls []string
	fetch := func(_ context.Context, src string) ([]byte, error) {
		calls = append(calls, src)
		if src == retirementSources[0] {
			return []byte("| Model | Retirement date |\n| old | 2027-01-01 |"), nil
		}
		return nil, errors.New("offline")
	}
	check := func(at, next time.Time, want ...string) {
		t.Helper()
		calls = nil
		got, err := scanRetirementSources(context.Background(), at, fetch)
		require.NoError(t, err)
		require.True(t, next.Equal(got), "next check: want %v, got %v", next, got)
		require.Equal(t, want, calls)
	}
	check(start, start.Add(week), retirementSources...)
	check(start.Add(24*time.Hour), start.Add(week))
	check(start.Add(week-time.Second), start.Add(week))
	check(start.Add(week), start.Add(2*week), retirementSources...)
	// Simulate an interrupted scan: only the source with no persisted check
	// should be fetched, and it should not postpone the others' next run.
	missing := retirementSources[1]
	require.NoError(t, db.Where("source = ?", missing).Delete(&model.RetirementSourceCheck{}).Error)
	check(start.Add(week+time.Hour), start.Add(2*week), missing)
	check(start.Add(2*week), start.Add(2*week+time.Hour), retirementSources[0], retirementSources[2], retirementSources[3])
	check(start.Add(2*week+time.Hour), start.Add(3*week), missing)
	// A long outage produces one catch-up, not a replay for each missed week.
	check(start.Add(6*week), start.Add(7*week), retirementSources...)
}
