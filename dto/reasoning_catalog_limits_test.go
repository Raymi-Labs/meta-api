package dto

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestChannelCatalogLimitsRequireObjectWhenPresent(t *testing.T) {
	for raw, valid := range map[string]bool{
		`{}`:                                      true,
		`{"reasoning_catalog_limits":null}`:       false,
		`{"reasoning_catalog_limits":{}}`:         true,
		`{"reasoning_catalog_limits":{"m":null}}`: false,
		`{"reasoning_catalog_limits":{"m":[]}}`:   true,
	} {
		var settings ChannelSettings
		require.NoError(t, common.UnmarshalJsonStr(raw, &settings))
		require.Equal(t, valid, settings.Validate() == nil, raw)
	}
}
