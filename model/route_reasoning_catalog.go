package model

import (
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
)

// RouteReasoningProfiles narrows model declarations without changing route selection or any request.
func RouteReasoningProfiles(groups, names []string) (map[string]*ReasoningProfile, error) {
	profiles, err := VisibleReasoningProfiles(names)
	if err != nil || len(profiles) == 0 {
		return profiles, err
	}
	keys := make([]string, 0, len(profiles))
	for k := range profiles {
		keys = append(keys, k)
	}
	routes, err := enabledModelChannels(groups, keys, true)
	if err != nil {
		return nil, err
	}
	type routeEvidence struct {
		limits  dto.ReasoningCatalogLimits
		invalid bool
	}
	parsed := map[int]routeEvidence{}
	for name, p := range profiles {
		if len(routes[name]) == 0 { // No selectable route: do not resurrect client offline defaults.
			p.SupportedLevels = []string{}
			p.DefaultLevel = ""
			continue
		}
		for _, ch := range routes[name] {
			if ch.Setting == nil || *ch.Setting == "" {
				continue
			}
			evidence, ok := parsed[ch.Id]
			if !ok {
				var setting struct {
					Limits dto.ReasoningCatalogLimits `json:"reasoning_catalog_limits"`
				}
				evidence.invalid = common.UnmarshalJsonStr(*ch.Setting, &setting) != nil || setting.Limits.Validate() != nil
				evidence.limits = setting.Limits
				parsed[ch.Id] = evidence
			}
			if evidence.invalid {
				p.SupportedLevels = []string{}
				p.DefaultLevel = ""
				break
			}
			allowed, ok := evidence.limits[name]
			if !ok {
				continue
			}
			p.SupportedLevels = slices.DeleteFunc(p.SupportedLevels, func(l string) bool { return !slices.Contains(allowed, l) })
			if !slices.Contains(p.SupportedLevels, p.DefaultLevel) {
				p.DefaultLevel = ""
			}
		}
	}
	return profiles, nil
}
