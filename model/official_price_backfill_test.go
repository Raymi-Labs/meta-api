package model

import (
	"context"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOfficialPriceBackfillBoundaries(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			db := capabilitySyncTestDB(t, dialect)
			require.NoError(t, db.AutoMigrate(&Vendor{}))
			ctx := context.Background()
			vendor := Vendor{Name: "OpenAI", Status: 1}
			require.NoError(t, vendor.Insert())
			makeRow := func(name string) Model {
				m := Model{ModelName: name, VendorID: vendor.Id, Status: 1, SyncOfficial: 1, Description: "keep", Tags: "local", ContextLength: 100, ModelCapabilitySyncState: `{"version":1,"source":"https://example.com","context_length":100}`}
				require.NoError(t, db.Create(&m).Error)
				return m
			}
			a, b, other, disabled, renamed, manual, deleted, rule := makeRow("gpt-a"), makeRow("gpt-b"), makeRow("gpt-other"), makeRow("gpt-off"), makeRow("gpt-renamed"), makeRow("gpt-manual"), makeRow("gpt-deleted"), makeRow("gpt-rule")
			require.NoError(t, db.Model(&disabled).Update("sync_official", 0).Error)
			require.NoError(t, db.Model(&rule).Update("name_rule", NameRulePrefix).Error)
			require.NoError(t, db.Delete(&deleted).Error)
			cost := 0.
			url := "https://developers.openai.com/api/docs/pricing"
			price := OfficialPricing{Currency: "USD", SourceURL: url, Tiers: []OfficialPricingTier{{Label: "Free", Unit: "request", Price: &cost}}}
			require.NoError(t, db.Model(&manual).Update("official_pricing", price).Error)
			selected := map[int]string{a.Id: a.ModelName, b.Id: b.ModelName, renamed.Id: "gpt-RENAMED", disabled.Id: disabled.ModelName, manual.Id: manual.ModelName, deleted.Id: deleted.ModelName, rule.Id: rule.ModelName}
			batch, err := PrepareOfficialPriceBackfill(ctx, selected)
			require.NoError(t, err)
			require.Equal(t, map[string]bool{"gpt-a": true, "gpt-b": true}, batch.Names())
			entry := ModelCapabilityMetadata{Description: "replace", ContextLength: 999, Provider: "openai", OfficialPricing: price, FieldSources: map[string]ModelAttributeSource{"official_pricing": {Kind: "official", URL: url}}}
			entries := map[string]ModelCapabilityMetadata{a.ModelName: entry, b.ModelName: entry, other.ModelName: entry}
			require.NoError(t, db.Model(&b).Update("description", "concurrent").Error)
			n, err := batch.Apply(ctx, entries)
			require.NoError(t, err)
			require.Equal(t, 1, n)
			n, err = batch.Apply(ctx, entries)
			require.NoError(t, err)
			require.Zero(t, n)
			saved := readCapabilityModel(t, a.Id)
			require.True(t, price.Equal(saved.OfficialPricing))
			require.Equal(t, "keep", saved.Description)
			require.Equal(t, int64(100), saved.ContextLength)
			require.Equal(t, "local", saved.Tags)
			require.Equal(t, "official", saved.DisplayAttributeSources()["official_pricing"].Kind)
			require.Equal(t, "https://example.com", saved.DisplayAttributeSources()["context_length"].URL)
			for _, m := range []Model{other, b, disabled, renamed, rule} {
				require.Empty(t, readCapabilityModel(t, m.Id).OfficialPricing.Tiers)
			}
			bad, err := PrepareOfficialPriceBackfill(ctx, map[int]string{b.Id: b.ModelName})
			require.NoError(t, err)
			entry.FieldSources["official_pricing"] = ModelAttributeSource{Kind: "community", URL: url}
			n, err = bad.Apply(ctx, entries)
			require.NoError(t, err)
			require.Zero(t, n)
			names := map[string]bool{a.ModelName: true, b.ModelName: true, rule.ModelName: true}
			page, err := GetModelManagementPageForNames(ctx, "gpt-", strconv.Itoa(vendor.Id), 1, 1, names)
			require.NoError(t, err)
			require.Equal(t, 2, page.Total)
			require.Equal(t, 2, page.VendorCounts[vendor.Id])
			require.Len(t, page.Items, 1)
			require.Equal(t, a.Id, page.Items[0].Id)
			none, err := GetModelManagementPageForNames(ctx, "", "", 0, 10, map[string]bool{})
			require.NoError(t, err)
			require.Zero(t, none.Total)
			require.Empty(t, none.VendorCounts)
		})
	}
}
