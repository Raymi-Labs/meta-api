package model

import (
	"context"
	"maps"
	"slices"

	"github.com/QuantumNous/new-api/common"
)

// Capture existing rows before any network I/O. Never create a model, claim a
// manual price sheet, or apply other fields from a fetched capability entry.
type OfficialPriceBackfill struct{ rows []modelCapabilitySnapshot }

func PrepareOfficialPriceBackfill(ctx context.Context, selected map[int]string) (OfficialPriceBackfill, error) {
	var batch OfficialPriceBackfill
	if len(selected) == 0 {
		return batch, nil
	}
	ids := slices.Sorted(maps.Keys(selected))
	var rows []modelCapabilitySnapshot
	if err := DB.WithContext(ctx).Model(&Model{}).Select(modelCapabilitySnapshotColumns).Where("id IN ? AND sync_official = ? AND name_rule = ? AND status = ?", ids, 1, NameRuleExact, 1).Find(&rows).Error; err != nil {
		return batch, err
	}
	for _, row := range rows {
		if selected[row.Id] == row.ModelName && len(row.OfficialPricing.Tiers) == 0 && row.OfficialPricing.Notes == "" && row.OfficialPricing.SourceURL == "" && row.OfficialPricing.Currency == "" {
			batch.rows = append(batch.rows, row)
		}
	}
	return batch, nil
}

func (b OfficialPriceBackfill) Names() map[string]bool {
	names := make(map[string]bool, len(b.rows))
	for _, row := range b.rows {
		names[row.ModelName] = true
	}
	return names
}

func (b OfficialPriceBackfill) Apply(ctx context.Context, entries map[string]ModelCapabilityMetadata) (int, error) {
	updated := 0
	for _, row := range b.rows {
		entry := entries[row.ModelName]
		p := entry.OfficialPricing
		src := entry.FieldSources["official_pricing"]
		if src.Kind != "official" || src.URL != p.SourceURL || len(p.Tiers) == 0 || p.Normalize(NameRuleExact) != nil {
			continue
		}
		// A price filtered out at the public boundary would still be a gap.
		if len(PublicOfficialPricing(row.ModelName, p).Tiers) == 0 {
			continue
		}
		state := readModelCapabilityState(row.ModelCapabilitySyncState)
		if state.Version == 0 {
			if row.ModelCapabilitySyncState != "" && row.ModelCapabilitySyncState != "{}" {
				continue
			}
			state = modelCapabilityState{Version: 1, Source: src.URL, Provider: entry.Provider}
		}
		if state.FieldSources == nil {
			state.FieldSources = map[string]ModelAttributeSource{}
		}
		state.FieldSources["official_pricing"] = src
		now := common.GetTimestamp()
		state.OfficialPricing = &p
		state.PricingSyncedAt = now
		if state.SyncedAt == 0 {
			state.SyncedAt = now
		}
		encoded, err := common.Marshal(state)
		if err != nil {
			return updated, err
		}
		changed, _, err := writeModelCapabilitySnapshot(ctx, row, map[string]interface{}{"official_pricing": p, "model_capability_sync_state": string(encoded), "updated_time": now})
		if err != nil {
			return updated, err
		}
		if changed {
			updated++
		}
	}
	return updated, nil
}
