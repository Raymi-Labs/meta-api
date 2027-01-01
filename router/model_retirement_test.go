package router

import (
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestRetirementManagementRemoved(t *testing.T) {
	h := setupAdminRBACTest(t)
	const base = "/api/models/retirements"
	const notice = "/api/user/retirement_notices"
	for _, route := range h.engine.Routes() {
		require.False(t, strings.HasPrefix(route.Path, base), route.Path)
		require.NotEqual(t, notice, route.Path)
	}
	require.NoError(t, model.MigrateAdminRBAC(h.db))
	root := h.createUser("root", common.RoleRootUser)
	user := h.createUser("user", common.RoleCommonUser)
	// The old list URL can match the generic /models/:id handler, never a record.
	require.False(t, h.call(root.Id, root.Role, http.MethodGet, base, nil).Success)
	// The removed self notice path now falls through to the admin /user/:id route.
	require.Equal(t, http.StatusForbidden, h.call(user.Id, user.Role, http.MethodGet, notice, nil).Code)
	require.False(t, h.call(root.Id, root.Role, http.MethodGet, notice, nil).Success)
	require.Equal(t, http.StatusNotFound, h.call(root.Id, root.Role, http.MethodGet, base+"/pending", nil).Code)
	for _, path := range []string{"", "/1/decision", "/batch/decision", "/batch/impact"} {
		require.Equal(t, http.StatusNotFound, h.call(root.Id, root.Role, http.MethodPost, base+path, nil).Code, path)
	}
}
