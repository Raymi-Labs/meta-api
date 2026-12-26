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
	for range 2 {
		require.NoError(t, scanRetirementSources(ctx, fetch))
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
	require.NoError(t, scanRetirementSources(ctx, fetch))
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
