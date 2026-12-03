package model

import (
	"context"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestVerifiedOutputLimitUsesExactOfficialField(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := capabilitySyncTestDB(t, dialect)
			invalidateOutputLimits()
			t.Cleanup(invalidateOutputLimits)
			for _, tc := range []struct {
				name            string
				kind            string
				rule            int
				limit, expected int64
			}{
				{"exact", "official", NameRuleExact, 721, 721},
				{"manually-edited", "official", NameRuleExact, 699, 0},
				{"community", "community", NameRuleExact, 721, 0},
				{"unattributed", "", NameRuleExact, 721, 0},
				{"prefix", "official", NameRulePrefix, 721, 0},
				{"disabled", "official", NameRuleExact, 721, 0},
				{"deleted", "official", NameRuleExact, 721, 0},
				{"gpt-6.2-sol", "official", NameRuleExact, 721, 721},
			} {
				var snapshot int64 = 721
				state, err := common.Marshal(modelCapabilityState{Version: 1, VerifiedOutputModel: tc.name, Source: "https://example.org/catalog", MaxOutputTokens: &snapshot, FieldSources: map[string]ModelAttributeSource{"max_output_tokens": {Kind: tc.kind, URL: "https://example.org/spec"}}})
				require.NoError(t, err)
				record := Model{ModelName: tc.name, NameRule: tc.rule, MaxOutputTokens: tc.limit, ModelCapabilitySyncState: string(state)}
				require.NoError(t, db.Create(&record).Error)
				if tc.name == "disabled" {
					require.NoError(t, db.Model(&record).Update("status", 0).Error)
				}
				if tc.name == "deleted" {
					require.NoError(t, db.Delete(&record).Error)
				}
				invalidateOutputLimits()
				require.EqualValues(t, tc.expected, VerifiedOutputTokenLimit(tc.name), tc.name)
			}
			for _, alias := range []string{"exact-custom", "EXACT", "prefix-anything", "unlisted"} {
				require.Zero(t, VerifiedOutputTokenLimit(alias), alias)
			}
			// A metadata edit must discard an already warm official value.
			require.NoError(t, db.Model(&Model{}).Where("model_name = ?", "exact").Update("max_output_tokens", 981).Error)
			RefreshPricing()
			require.Zero(t, VerifiedOutputTokenLimit("exact"))
		})
	}
}

func TestOutputLimitIdentityMustBeReverifiedAfterRename(t *testing.T) {
	db := capabilitySyncTestDB(t, "sqlite")
	invalidateOutputLimits()
	t.Cleanup(invalidateOutputLimits)
	const source = "https://example.org/catalog"
	const current = int64(721)
	limit := current
	fieldSources := map[string]ModelAttributeSource{"max_output_tokens": {Kind: "official", URL: "https://example.org/spec"}}
	legacy, err := common.Marshal(modelCapabilityState{Version: 1, Source: source, MaxOutputTokens: &limit, FieldSources: fieldSources})
	require.NoError(t, err)
	record := Model{ModelName: "old-public-model", MaxOutputTokens: current, ModelCapabilitySyncState: string(legacy)}
	require.NoError(t, db.Create(&record).Error)
	require.Zero(t, VerifiedOutputTokenLimit(record.ModelName))
	verify := func(name string) {
		t.Helper()
		_, err := ApplyModelCapabilityMetadata(context.Background(), map[string]ModelCapabilityMetadata{name: {MaxOutputTokens: current, FieldSources: fieldSources}}, source)
		require.NoError(t, err)
		invalidateOutputLimits()
		require.EqualValues(t, current, VerifiedOutputTokenLimit(name))
	}
	verify(record.ModelName) // Upgrades an existing snapshot even when the numeric value is unchanged.
	record.ModelName = "unconfirmed-alias"
	require.NoError(t, record.Update())
	invalidateOutputLimits()
	require.Zero(t, VerifiedOutputTokenLimit(record.ModelName))
	require.NotContains(t, readCapabilityModel(t, record.Id).DisplayAttributeSources(), "max_output_tokens")
	verify(record.ModelName)

	var group sync.WaitGroup
	for range 12 {
		group.Go(func() {
			for range 8 {
				if VerifiedOutputTokenLimit(record.ModelName) != uint64(current) {
					t.Error("inconsistent verified output limit")
				}
			}
		})
	}
	for range 4 {
		invalidateOutputLimits()
		require.EqualValues(t, current, VerifiedOutputTokenLimit(record.ModelName))
	}
	group.Wait()
}
