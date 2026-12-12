package model

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestReasoningCatalogBadMetadataDoesNotResetRelaySettings(t *testing.T) {
	s := `{"reasoning_catalog_limits":"bad","pass_through_body_enabled":true}`
	ch := Channel{Setting: &s}
	require.True(t, ch.GetSetting().PassThroughBodyEnabled)
	require.Equal(t, s, *ch.Setting)
	require.Error(t, ch.ValidateSettings())
	ch.SetSetting(ch.GetSetting())
	require.Contains(t, *ch.Setting, `"reasoning_catalog_limits":"bad"`)
}
func TestReasoningSourceKeepsUnadaptedEvidenceSeparate(t *testing.T) {
	r, e := ProjectOfficialReasoningSource(CodexCatalog, []byte(`{"models":[{"slug":"future","supported_reasoning_levels":[{"effort":"deeper"},{"effort":"low"}],"default_reasoning_level":"deeper"}]}`))
	require.NoError(t, e)
	p := r["future"]
	require.Equal(t, []string{"low"}, p.SupportedLevels)
	require.Empty(t, p.DefaultLevel)
	require.Equal(t, []string{"deeper"}, p.UnadaptedLevels)
	require.Equal(t, "deeper", p.UnadaptedDefault)
	require.Error(t, p.Validate())
	r["future"] = &ReasoningProfile{SupportedLevels: []string{}, UnadaptedLevels: []string{"ultra"}, UnadaptedDefault: "ultra"}
	raw, e := common.Marshal(r)
	require.NoError(t, e)
	_, e = (OfficialReasoningSnapshot{Source: CodexCatalog, Payload: string(raw)}).decode()
	require.NoError(t, e)
}
