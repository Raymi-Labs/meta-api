package dto

import (
	"errors"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// Catalog metadata, not a relay transform. Empty list means an explicit ceiling of zero choices.
type ReasoningCatalogLimits map[string][]string

var catalogToken = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func ValidReasoningCatalogToken(s string) bool { return catalogToken.MatchString(s) }
func (limits ReasoningCatalogLimits) Validate() error {
	if len(limits) > 256 {
		return errors.New("too many reasoning catalog limits")
	}
	for id, ls := range limits {
		if id == "" || len(id) > 255 || strings.TrimSpace(id) != id || strings.ContainsAny(id, "*?\r\n\t") || ls == nil || len(ls) > 32 {
			return errors.New("invalid reasoning catalog limit")
		}
		seen := map[string]bool{}
		for _, l := range ls {
			if !ValidReasoningCatalogToken(l) || seen[l] {
				return errors.New("invalid or duplicate reasoning catalog level")
			}
			seen[l] = true
		}
	}
	return nil
}

func ParseReasoningCatalogLimits(data []byte) (ReasoningCatalogLimits, error) {
	var limits ReasoningCatalogLimits
	if err := common.Unmarshal(data, &limits); err != nil {
		return nil, err
	}
	// The field is optional, but an explicit JSON null is not an object.
	// Keep absent legacy settings distinct from a deliberate {} reset.
	if limits == nil {
		return nil, errors.New("reasoning_catalog_limits must be an object")
	}
	return limits, limits.Validate()
}
