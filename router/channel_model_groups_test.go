package router

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/require"
)

func TestChannelModelGroups(t *testing.T) {
	oldRatios, oldUsable := ratio_setting.GroupRatio2JSONString(), setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldUsable))
	})
	h := setupChannelOwnerScopeTest(t)
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"普通":1,"内部":2,"空组":3,"all":1}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"默认","普通":"常用"}`))
	root := h.createUser("root", common.RoleRootUser)
	user := h.createUser("user", common.RoleCommonUser)
	withRole := func(name string, roleID int) *model.User {
		u := h.createUser(name, common.RoleCommonUser)
		_, _, err := model.SetUserAdminRoles(u.Id, []int{roleID}, root.Id, root.Username)
		require.NoError(t, err)
		u.Role = common.RoleAdminUser
		return u
	}
	ops := withRole("ops", h.roleByCode(constant.AdminRoleCodeChannelOps).Id)
	read, err := model.CreateAdminRole("只读本人渠道", "groups_reader", "", []string{constant.PermChannelReadOwn}, true)
	require.NoError(t, err)
	reader := withRole("reader", read.Id)
	finance := withRole("finance", h.roleByCode(constant.AdminRoleCodeFinance).Id)
	const path = "/api/group/?with_models=true"
	require.Equal(t, http.StatusForbidden, h.doJSON(user, http.MethodGet, path, nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(finance, http.MethodGet, path, nil).Code)
	// Existing group consumers still receive their original arrays.
	require.Len(t, h.doJSON(finance, http.MethodGet, "/api/group/", nil).Data.([]any), 5)
	require.Contains(t, h.doJSON(root, http.MethodGet, "/api/group/?with_ratio=true", nil).Data.([]any)[0], "ratio")

	seed := func(name, groups, models string, status int) *model.Channel {
		ch := &model.Channel{Name: name, Group: groups, Models: models, Key: "private-key", Type: constant.ChannelTypeOpenAI, CreatedBy: root.Id, Status: status}
		require.NoError(t, ch.Insert())
		return ch
	}
	seed("甲的私有渠道", "普通,default,all", "gpt-4o", common.ChannelStatusEnabled)
	seed("另一个来源", "普通", "gpt-4o,claude-3,hidden-model", common.ChannelStatusEnabled)
	seed("已关闭", "普通", "offline-model", common.ChannelStatusManuallyDisabled)
	private := seed("内部专用", "内部", "gpt-4o,private-model", common.ChannelStatusEnabled)
	seed("同组其他人", "内部", "other-private", common.ChannelStatusEnabled)
	require.NoError(t, h.db.Create(&model.ModelPermission{ModelName: "hidden-model", VisibilityScope: model.ModelPermissionScopeNone}).Error)
	model.RefreshPricing()
	t.Cleanup(func() {
		require.NoError(t, h.db.Where("channel_id > 0").Delete(&model.Ability{}).Error)
		model.RefreshPricing()
	})
	catalog := func(u *model.User) map[string]map[string]any {
		resp := h.doJSON(u, http.MethodGet, path, nil)
		require.True(t, resp.Success, resp.Message)
		data := resp.Data.(map[string]any)
		require.ElementsMatch(t, []string{"default", "普通", "内部", "空组", "all"}, data["groups"])
		if u.Id == root.Id {
			require.Equal(t, []any{"空组"}, data["empty_groups"])
		} else {
			// Neither unused nor occupied internal groups disclose their status.
			require.Equal(t, []any{}, data["empty_groups"])
		}
		items := map[string]map[string]any{}
		for _, raw := range data["models"].([]any) {
			item := raw.(map[string]any)
			require.Len(t, item, 3) // Only name, vendor and groups, never channel metadata.
			items[item["name"].(string)] = item
		}
		return items
	}
	// No assigned channels or global model/route permissions are necessary.
	for _, u := range []*model.User{ops, reader} {
		items := catalog(u)
		require.Len(t, items, 2)
		require.Equal(t, "OpenAI", items["gpt-4o"]["vendor"])
		require.ElementsMatch(t, []string{"普通", "default", "all"}, items["gpt-4o"]["groups"])
		require.ElementsMatch(t, []string{"普通"}, items["claude-3"]["groups"])
		require.NotEmpty(t, items["claude-3"]["vendor"])
		require.Empty(t, extractChannelIDsFromListData(t, h.doJSON(u, http.MethodGet, "/api/channel/?p=1&page_size=20", nil).Data))
	}
	require.Contains(t, catalog(root), "other-private")
	_, err = model.BatchUpdateChannelOwner([]int{private.Id}, ops.Id)
	require.NoError(t, err)
	items := catalog(ops)
	require.Contains(t, items, "private-model")
	require.NotContains(t, items, "other-private")
	require.Contains(t, items["gpt-4o"]["groups"], "内部")
	_, err = model.BatchUpdateChannelOwner([]int{private.Id}, root.Id)
	require.NoError(t, err)
	require.NotContains(t, catalog(ops), "private-model")
	_, _, err = model.SetUserAdminRoles(ops.Id, []int{}, root.Id, root.Username)
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, h.doJSON(ops, http.MethodGet, path, nil).Code)
}

func TestChannelModelGroupsLiveBindings(t *testing.T) {
	oldRatios, oldUsable := ratio_setting.GroupRatio2JSONString(), setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldUsable))
	})
	h := setupChannelOwnerScopeTest(t)
	t.Cleanup(func() {
		require.NoError(t, h.db.Where("channel_id > 0").Delete(&model.Ability{}).Error)
		model.RefreshPricing()
	})
	const group = "Claude · awsb"
	const other = "Gemini · 测试"
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"Claude · awsb":1,"Gemini · 测试":1,"auto":1}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"默认","Claude · awsb":"公开"}`))
	root := h.createUser("root", common.RoleRootUser)
	ops := h.createUser("ops", common.RoleCommonUser)
	_, _, err := model.SetUserAdminRoles(ops.Id, []int{h.roleByCode(constant.AdminRoleCodeChannelOps).Id}, root.Id, root.Username)
	require.NoError(t, err)
	ops.Role = common.RoleAdminUser
	h.seedDirectChannel("base", root.Id, "", common.ChannelStatusEnabled, "claude-3")
	model.RefreshPricing()
	const path = "/api/group/?with_models=true"
	check := func(user *model.User, empty []string, expectedGroup string) {
		t.Helper()
		resp := h.doJSON(user, http.MethodGet, path, nil)
		require.True(t, resp.Success, resp.Message)
		data := resp.Data.(map[string]any)
		require.ElementsMatch(t, empty, data["empty_groups"])
		items := data["models"].([]any)
		if expectedGroup == "" {
			require.Len(t, items, 1)
		} else {
			require.Len(t, items, 2)
			require.Contains(t, items, map[string]any{"name": "gpt-4o", "vendor": "OpenAI", "groups": []any{expectedGroup}})
		}
	}
	check(root, []string{group, other}, "")
	check(ops, []string{group}, "")
	// No manual pricing refresh after this point. The first binding introduces
	// a new model and the tag edit moves that same model between two groups.
	resp := h.doJSON(root, http.MethodPost, "/api/channel/", map[string]any{
		"mode": "single", "channel": map[string]any{
			"type": constant.ChannelTypeOpenAI, "key": "fixture", "name": "new", "tag": "move",
			"group": group, "models": "gpt-4o", "status": common.ChannelStatusEnabled,
		},
	})
	require.True(t, resp.Success, resp.Message)
	check(root, []string{other}, group)
	check(ops, []string{}, group)
	permission := &model.ModelPermission{ModelName: "gpt-4o", VisibilityScope: model.ModelPermissionScopeNone}
	require.NoError(t, permission.Insert())
	check(root, []string{other}, "")
	check(ops, []string{}, "")
	require.NoError(t, model.DeleteModelPermission(permission.Id))
	resp = h.doJSON(root, http.MethodPut, "/api/channel/tag", map[string]any{"tag": "move", "groups": other})
	require.True(t, resp.Success, resp.Message)
	check(root, []string{group}, other)
	check(ops, []string{group}, "")
	require.NoError(t, model.DisableChannelByTag("move"))
	check(root, []string{group, other}, "")
	require.NoError(t, model.EnableChannelByTag("move"))
	check(root, []string{group}, other)
	// Disabled metadata conceals the model, but the active channel still
	// occupies the group. Reopening the editor should reuse this snapshot.
	require.NoError(t, h.db.Create(&model.Model{ModelName: "gpt-4o", Status: 2}).Error)
	model.RefreshPricing()
	before := model.GetPricingCatalog()
	require.Len(t, before.Models, 1)
	check(root, []string{group}, "")
	after := model.GetPricingCatalog()
	require.Len(t, after.Models, 1)
	require.Same(t, &before.Models[0], &after.Models[0])
	require.NoError(t, h.db.Migrator().DropTable(&model.Ability{}))
	require.False(t, h.doJSON(root, http.MethodGet, path, nil).Success, "a failed read must not turn every group into an empty group")
	require.NoError(t, h.db.AutoMigrate(&model.Ability{}))
}
