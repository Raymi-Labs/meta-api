package controller

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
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

func TestHomeMetricsMilestonesAndCustomContent(t *testing.T) {
	previous, address := common.OptionMap, system_setting.ServerAddress
	t.Cleanup(func() { common.OptionMap, system_setting.ServerAddress = previous, address })
	common.OptionMap = map[string]string{"HeaderNavModules": `{"pricing":{"enabled":true,"requireAuth":true}}`}
	get := func(site string) map[string]any {
		t.Helper()
		system_setting.ServerAddress = site
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "https://meta-api.com/api/home_page_content", nil)
		c.Set("role", common.RoleAdminUser)
		GetHomePageContent(c)
		var response map[string]any
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		require.Equal(t, true, response["success"])
		return response
	}
	t.Setenv("HOME_SERVED_USERS_MIN", "")
	t.Setenv("HOME_OPERATING_YEARS", "")
	for _, site := range []string{"https://meta-api.com", "https://meta-api.vip", "https://cn.meta-api.vip/", "https://nan.meta-api.vip"} {
		require.Equal(t, map[string]any{"served_users_min": float64(50000), "operating_years": float64(1)}, get(site)["stats"], site)
	}
	for _, site := range []string{"", "https://tenant.example", "https://meta-api.com.example", "https://meta-api.vip/tenant"} {
		require.NotContains(t, get(site), "stats", site)
	}

	t.Setenv("HOME_SERVED_USERS_MIN", "60000")
	t.Setenv("HOME_OPERATING_YEARS", "0")
	require.Equal(t, map[string]any{"served_users_min": float64(60000)}, get("https://meta-api.vip")["stats"])
	t.Setenv("HOME_SERVED_USERS_MIN", "-1")
	require.NotContains(t, get("https://meta-api.com"), "stats")
	t.Setenv("HOME_SERVED_USERS_MIN", "12000")
	t.Setenv("HOME_OPERATING_YEARS", "2")
	require.Equal(t, map[string]any{"served_users_min": float64(12000), "operating_years": float64(2)}, get("https://tenant.example")["stats"])

	common.OptionMap["HomePageContent"] = "<p>custom</p>"
	common.OptionMap["HeaderNavModules"] = `{"pricing":true}`
	response := get("https://meta-api.com")
	require.Equal(t, "<p>custom</p>", response["data"])
	require.NotContains(t, response, "stats")
}

func TestHomeInvitePublicBaseRate(t *testing.T) {
	previous, address := common.OptionMap, system_setting.ServerAddress
	tiers := common.GetInviteTierSettings()
	enabled, first, second := common.InviterCommissionEnabled, common.InviterRechargeCommissionRate, common.InviterRechargeSecondLevelCommissionRate
	t.Cleanup(func() {
		common.OptionMap, system_setting.ServerAddress = previous, address
		common.InviterCommissionEnabled, common.InviterRechargeCommissionRate, common.InviterRechargeSecondLevelCommissionRate = enabled, first, second
		require.NoError(t, common.SetInviteTierSettings(tiers))
	})
	common.OptionMap = map[string]string{}
	system_setting.ServerAddress = "https://meta-api.com"
	get := func(query string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/home_page_content"+query, nil)
		GetHomePageContent(c)
		var response map[string]any
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		return response
	}
	config := tiers
	config.Enabled = false
	require.NoError(t, common.SetInviteTierSettings(config))
	common.InviterCommissionEnabled, common.InviterRechargeCommissionRate, common.InviterRechargeSecondLevelCommissionRate = false, 0.08, 0.02
	require.NotContains(t, get("?invite=1"), "invite_rate")
	common.InviterCommissionEnabled = true
	require.NotContains(t, get(""), "invite_rate")
	require.Equal(t, 0.08, get("?invite=1")["invite_rate"])
	config.Enabled = true
	require.NoError(t, common.SetInviteTierSettings(config))
	require.Equal(t, config.FirstLevelRates[0], get("?invite=1")["invite_rate"])
	system_setting.ServerAddress = "https://tenant.example"
	require.NotContains(t, get("?invite=1"), "invite_rate")
	system_setting.ServerAddress = "https://meta-api.com"
	common.OptionMap["HomePageContent"] = "custom"
	require.NotContains(t, get("?invite=1"), "invite_rate")
}
