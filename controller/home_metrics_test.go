package controller

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPublicCatalogEnabled(t *testing.T) {
	for _, raw := range []string{`{"pricing":true}`, `{"pricing":{"enabled":true}}`, `{"pricing":{"enabled":true,"requireAuth":false}}`} {
		require.True(t, publicCatalogEnabled(raw), raw)
	}
	for _, raw := range []string{"", "{", "{}", `{"pricing":false}`, `{"pricing":{"enabled":false}}`, `{"pricing":{"enabled":true,"requireAuth":true}}`, `{"pricing":{"enabled":true,"requireAuth":"false"}}`} {
		require.False(t, publicCatalogEnabled(raw), raw)
	}
}

func TestHomeMetricsOptInAndCustomContent(t *testing.T) {
	previous := common.OptionMap
	t.Cleanup(func() { common.OptionMap = previous })
	common.OptionMap = map[string]string{"HeaderNavModules": `{"pricing":{"enabled":true,"requireAuth":true}}`}
	get := func() map[string]any {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("role", common.RoleAdminUser)
		GetHomePageContent(c)
		var response map[string]any
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		require.Equal(t, true, response["success"])
		return response
	}
	t.Setenv("HOME_SERVED_USERS_MIN", "")
	t.Setenv("HOME_OPERATING_YEARS", "-1")
	require.NotContains(t, get(), "stats")
	t.Setenv("HOME_SERVED_USERS_MIN", "12000")
	t.Setenv("HOME_OPERATING_YEARS", "2")
	require.Equal(t, map[string]any{"served_users_min": float64(12000), "operating_years": float64(2)}, get()["stats"])
	common.OptionMap["HomePageContent"] = "<p>custom</p>"
	common.OptionMap["HeaderNavModules"] = `{"pricing":true}`
	response := get()
	require.Equal(t, "<p>custom</p>", response["data"])
	require.NotContains(t, response, "stats")
}
