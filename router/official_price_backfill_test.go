package router

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestOfficialPriceBackfillPermissions(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, model.MigrateAdminRBAC(h.db))
	root := h.createUser("root", common.RoleRootUser)
	reader := h.createUser("reader", common.RoleCommonUser)
	role, err := model.CreateAdminRole("模型只读", "price_read", "", []string{constant.PermModelRead}, true)
	require.NoError(t, err)
	_, _, err = model.SetUserAdminRoles(reader.Id, []int{role.Id}, root.Id, root.Username)
	require.NoError(t, err)
	reader.Role = common.RoleAdminUser
	const path = "/api/models/fill_official_prices"
	require.Equal(t, http.StatusForbidden, h.doJSON(reader, http.MethodPost, path, nil).Code)
	for _, payload := range []any{map[string]any{}, map[string]any{"models": []any{map[string]any{"id": 1, "model_name": "a"}, map[string]any{"id": 1, "model_name": "b"}}}} {
		r := h.doJSON(root, http.MethodPost, path, payload)
		require.Equal(t, http.StatusOK, r.Code)
		require.False(t, r.Success)
	}
}
