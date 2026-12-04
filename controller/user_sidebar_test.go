package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestDefaultSidebarConfigRetiresPulse(t *testing.T) {
	for _, role := range []int{common.RoleCommonUser, common.RoleAdminUser, common.RoleRootUser} {
		var config map[string]map[string]bool
		require.NoError(t, common.Unmarshal([]byte(generateDefaultSidebarConfig(role)), &config))
		require.True(t, config["personal"]["enabled"])
		require.True(t, config["personal"]["topup"])
		require.True(t, config["personal"]["partnerApply"])
		require.NotContains(t, config["personal"], "pulse")
		require.NotContains(t, config["admin"], "pulseOps")
		require.NotContains(t, config["admin"], "desktopFeedback")
		if role == common.RoleAdminUser || role == common.RoleRootUser {
			require.True(t, config["console"]["tickets"])
			require.True(t, config["admin"]["ticketAdmin"])
		}
	}
}
