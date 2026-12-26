package router

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestRetirementRoutes(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, model.MigrateAdminRBAC(h.db))
	require.NoError(t, h.db.AutoMigrate(&model.Model{}, &model.Ability{}, &model.ModelRetirement{}, &model.ModelRetirementEvent{}, &model.RetirementSourceCheck{}))
	model.InvalidateModelPermissionCache()
	t.Cleanup(func() {
		h.db.Where("1 = 1").Delete(&model.ModelRetirement{})
		require.NoError(t, model.RefreshRetirements(context.Background()))
		model.InvalidateModelPermissionCache()
	})
	root := h.createUser("root", common.RoleRootUser)
	client := h.createUser("client", common.RoleCommonUser)
	other := h.createUser("second", common.RoleCommonUser)
	require.NoError(t, h.db.Create(&model.Ability{Group: "g", Model: "demo", ChannelId: 1, Enabled: true}).Error)
	require.NoError(t, h.db.Create(&model.Channel{Models: "demo", Group: "g,default", Key: "fixture", Name: "sensitive-channel"}).Error)
	require.NoError(t, h.db.Create(&model.Log{Type: model.LogTypeConsume, ModelName: "demo", UserId: client.Id, CreatedAt: time.Now().Unix(), Quota: 120}).Error)
	const base = "/api/models/retirements"
	get := func(path string) rbacResp { return h.call(root.Id, root.Role, "GET", base+path, nil) }
	post := func(path string, args map[string]any) rbacResp {
		return h.call(root.Id, root.Role, "POST", base+path, args)
	}
	for _, path := range []string{"", "/pending", "/1/impact"} {
		require.False(t, h.call(client.Id, client.Role, "GET", base+path, nil).Success)
	}
	req := map[string]any{"model_name": "demo", "source": "https://ai.google.dev/gemini-api/docs/deprecations", "official_date": "2027-03-02", "review": "approved", "effective_at": 1}
	require.False(t, h.call(client.Id, common.RoleRootUser, "POST", base, req).Success)
	require.True(t, post("", req).Success)
	require.False(t, post("", req).Success)
	require.Equal(t, float64(1), get("/pending").Data)
	require.True(t, get("").Success)
	imp := get("/1/impact")
	require.True(t, imp.Success, imp.Message)
	data := imp.Data.(map[string]any)
	require.Equal(t, float64(2), data["groups"])
	require.Equal(t, float64(120), data["usage"].(map[string]any)["quota"])
	const path = "/1/decision"
	approve := map[string]any{"action": "approve", "effective_at": time.Now().Unix() + 3600, "revision": 1}
	require.False(t, h.call(client.Id, client.Role, "POST", base+path, approve).Success)
	require.True(t, post(path, approve).Success)
	require.Equal(t, http.StatusConflict, post(path, approve).Code)
	require.Equal(t, float64(0), get("/pending").Data)
	const notice = "/api/user/retirement_notices"
	require.Empty(t, h.call(other.Id, other.Role, "GET", notice, nil).Data)
	shown := h.call(client.Id, client.Role, "GET", notice, nil)
	require.True(t, shown.Success)
	notices := shown.Data.([]any)
	require.Len(t, notices, 1)
	require.Equal(t, map[string]any{"model_name": "demo", "effective_at": float64(approve["effective_at"].(int64)), "final": true}, notices[0])
	require.True(t, post(path, map[string]any{"revision": 2, "action": "cancel"}).Success)
	require.Empty(t, h.call(client.Id, client.Role, "GET", notice, nil).Data)
}
