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

func TestRetirementBatchRoutes(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, model.MigrateAdminRBAC(h.db))
	require.NoError(t, h.db.AutoMigrate(&model.ModelRetirement{}, &model.ModelRetirementEvent{}))
	t.Cleanup(func() {
		h.db.Where("1 = 1").Delete(&model.ModelRetirement{})
		require.NoError(t, model.RefreshRetirements(context.Background()))
	})
	root := h.createUser("root", common.RoleRootUser)
	viewer := h.createUser("viewer", common.RoleCommonUser)
	for _, name := range []string{"demo1", "demo2", "demo3"} {
		created, err := model.ProposeRetirement(model.ModelRetirement{ModelName: name, Source: "fixture", OfficialDate: "2029-01-01"}, root.Id)
		require.NoError(t, err)
		require.True(t, created)
		require.NoError(t, h.db.Create(&model.Log{UserId: viewer.Id, Type: model.LogTypeConsume, ModelName: name, Quota: 99, CreatedAt: time.Now().Unix()}).Error)
	}
	mapping := `{"alias1":"demo1"}`
	require.NoError(t, h.db.Create(&model.Channel{Models: "alias1,demo2", ModelMapping: &mapping, Group: "g,default", Key: "fixture"}).Error)
	require.NoError(t, h.db.Create(&model.Channel{Models: "alias1", ModelMapping: &mapping, Group: "g", Key: "fixture"}).Error)
	const base = "/api/models/retirements/batch/"
	body := map[string]any{"targets": model.RetirementSelection{{ID: 1, Revision: 1}, {ID: 2, Revision: 1}}, "status": "pending", "action": "retire_now"}
	for _, action := range []string{"impact", "decision"} {
		require.False(t, h.call(viewer.Id, viewer.Role, "POST", base+action, body).Success)
	}
	post := func(action string) rbacResp { return h.call(root.Id, root.Role, "POST", base+action, body) }
	preview := post("impact")
	require.True(t, preview.Success, preview.Message)
	data := preview.Data.(map[string]any)
	require.Equal(t, float64(2), data["channels"])
	require.Equal(t, float64(2), data["groups"])
	require.Equal(t, map[string]any{"users": float64(1), "quota": float64(198), "calls": float64(2)}, data["usage"])
	body["status"] = "ignored"
	require.Equal(t, http.StatusConflict, post("impact").Code)
	body["status"] = "pending"
	require.True(t, post("decision").Success)
	require.True(t, model.ModelRetired("demo1"))
	require.True(t, model.ModelRetired("demo2"))
	require.False(t, model.ModelRetired("demo3"))
	require.Equal(t, http.StatusConflict, post("decision").Code)
	require.Equal(t, http.StatusConflict, post("impact").Code)
}
