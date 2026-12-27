package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func setupChannelOwnerScopeTest(t *testing.T) *rbacTestHarness {
	t.Helper()
	h := setupAdminRBACTest(t)
	require.NoError(t, h.db.AutoMigrate(
		&model.Ability{},
		&model.ChannelTagPolicy{},
		&model.ChannelQuotaUsage{},
		&model.Model{},
		&model.Vendor{},
	))
	originSelfUse := operation_setting.SelfUseModeEnabled
	operation_setting.SelfUseModeEnabled = true
	model.InvalidateModelPermissionCache()
	t.Cleanup(func() {
		operation_setting.SelfUseModeEnabled = originSelfUse
		model.InvalidateModelPermissionCache()
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"默认分组"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1}`))
	require.NoError(t, model.MigrateAdminRBAC(h.db))
	return h
}

func (h *rbacTestHarness) doJSON(u *model.User, method, path string, body any) rbacResp {
	h.t.Helper()
	return h.call(u.Id, u.Role, method, path, body)
}

func (h *rbacTestHarness) roleByCode(code string) *model.AdminRole {
	h.t.Helper()
	var role model.AdminRole
	require.NoError(h.t, h.db.Where("code = ?", code).First(&role).Error)
	return &role
}

func (h *rbacTestHarness) seedDirectChannel(name string, createdBy int, tag string, status int, models string) *model.Channel {
	h.t.Helper()
	var tagPtr *string
	if tag != "" {
		tVal := tag
		tagPtr = &tVal
	}
	ch := &model.Channel{
		Name:        name,
		Type:        constant.ChannelTypeOpenAI,
		Key:         "sk-upstream-" + name,
		Status:      status,
		Group:       "default",
		Models:      models,
		Tag:         tagPtr,
		CreatedBy:   createdBy,
		CreatedTime: common.GetTimestamp(),
	}
	require.NoError(h.t, ch.Insert())
	return ch
}

func extractChannelIDsFromListData(t *testing.T, data any) []int {
	t.Helper()
	m, ok := data.(map[string]any)
	require.True(t, ok, "expected object data, got %T", data)
	rawItems, ok := m["items"].([]any)
	require.True(t, ok, "expected items slice, got %T", m["items"])
	ids := make([]int, 0, len(rawItems))
	for _, item := range rawItems {
		obj, ok := item.(map[string]any)
		require.True(t, ok)
		ids = append(ids, int(obj["id"].(float64)))
	}
	return ids
}

func TestChannelOwnerScope_ChannelOpsMigrationUpgradesUnmodifiedAndPreservesCustom(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, h.db.AutoMigrate(&model.AdminRole{}, &model.UserAdminRole{}))

	// Seed an unmodified pre-own-scope channel_ops role.
	legacyPerms, err := constant.NormalizeAdminPermissions(constant.LegacyChannelOpsTemplatePermissions())
	require.NoError(t, err)
	rawLegacy, err := common.Marshal(legacyPerms)
	require.NoError(t, err)
	require.NoError(t, h.db.Create(&model.AdminRole{
		Code:        constant.AdminRoleCodeChannelOps,
		Name:        "渠道运维",
		Description: "old",
		Permissions: string(rawLegacy),
		IsSystem:    true,
		Enabled:     true,
	}).Error)

	require.NoError(t, model.MigrateAdminRBAC(h.db))

	var upgraded model.AdminRole
	require.NoError(t, h.db.Where("code = ?", constant.AdminRoleCodeChannelOps).First(&upgraded).Error)
	var perms []string
	require.NoError(t, common.Unmarshal([]byte(upgraded.Permissions), &perms))
	require.Equal(t, "old", upgraded.Description)
	require.Contains(t, perms, constant.PermChannelReadOwn)
	require.Contains(t, perms, constant.PermChannelTestOwn)
	require.Contains(t, perms, constant.PermChannelManageOwn)
	require.NotContains(t, perms, constant.PermChannelRead)
	require.NotContains(t, perms, constant.PermChannelManage)
	require.NotContains(t, perms, constant.PermLogRead)
	require.NotContains(t, perms, constant.PermRoutingRead)
	require.NotContains(t, perms, constant.PermUpstreamAccountRead)

	// Re-test with a Root-customized channel_ops role: must NOT be overwritten.
	h2 := setupAdminRBACTest(t)
	require.NoError(t, h2.db.AutoMigrate(&model.AdminRole{}, &model.UserAdminRole{}))
	customPerms, err := constant.NormalizeAdminPermissions([]string{constant.PermChannelRead, constant.PermLogRead})
	require.NoError(t, err)
	rawCustom, err := common.Marshal(customPerms)
	require.NoError(t, err)
	require.NoError(t, h2.db.Create(&model.AdminRole{
		Code:        constant.AdminRoleCodeChannelOps,
		Name:        "渠道运维",
		Description: "custom",
		Permissions: string(rawCustom),
		IsSystem:    true,
		Enabled:     true,
	}).Error)
	require.NoError(t, model.MigrateAdminRBAC(h2.db))

	var kept model.AdminRole
	require.NoError(t, h2.db.Where("code = ?", constant.AdminRoleCodeChannelOps).First(&kept).Error)
	var keptPerms []string
	require.NoError(t, common.Unmarshal([]byte(kept.Permissions), &keptPerms))
	require.Equal(t, customPerms, keptPerms)
}

func TestChannelOwnerScope_EndToEndIsolation(t *testing.T) {
	h := setupChannelOwnerScopeTest(t)

	root := h.createUser("root", common.RoleRootUser)
	globalAdmin := h.createUser("globaladmin", common.RoleCommonUser)
	opsA := h.createUser("opsA", common.RoleCommonUser)
	opsB := h.createUser("opsB", common.RoleCommonUser)

	legacyRole := h.roleByCode(constant.AdminRoleCodeLegacyAdmin)
	channelOpsRole := h.roleByCode(constant.AdminRoleCodeChannelOps)
	readonlyRole := h.roleByCode(constant.AdminRoleCodeReadonly)

	_, _, err := model.SetUserAdminRoles(globalAdmin.Id, []int{legacyRole.Id}, root.Id, root.Username)
	require.NoError(t, err)
	_, _, err = model.SetUserAdminRoles(opsA.Id, []int{channelOpsRole.Id}, root.Id, root.Username)
	require.NoError(t, err)
	_, _, err = model.SetUserAdminRoles(opsB.Id, []int{channelOpsRole.Id}, root.Id, root.Username)
	require.NoError(t, err)
	globalAdmin.Role = common.RoleAdminUser
	opsA.Role = common.RoleAdminUser
	opsB.Role = common.RoleAdminUser

	// Seed Root channel and unassigned legacy channel (created_by = 0).
	chRoot := h.seedDirectChannel("chan-root", root.Id, "root-tag", common.ChannelStatusEnabled, "gpt-4o")
	chLegacy := h.seedDirectChannel("chan-legacy", 0, "legacy-tag", common.ChannelStatusManuallyDisabled, "gpt-4o")

	// opsA creates channels via API; forged created_by must be ignored and forced to opsA.Id.
	resp := h.doJSON(opsA, http.MethodPost, "/api/channel/", map[string]any{
		"mode": "single",
		"channel": map[string]any{
			"name":       "chan-opsA-1",
			"type":       constant.ChannelTypeOpenAI,
			"key":        "sk-opsA-1",
			"group":      "default",
			"models":     "gpt-4o",
			"tag":        "shared-tag",
			"created_by": root.Id,
		},
	})
	require.Equal(t, http.StatusOK, resp.Code)
	require.True(t, resp.Success, resp.Message)

	var chA1 model.Channel
	require.NoError(t, h.db.Where("name = ?", "chan-opsA-1").First(&chA1).Error)
	require.Equal(t, opsA.Id, chA1.CreatedBy)

	chA2 := h.seedDirectChannel("chan-opsA-2", opsA.Id, "a-only-tag", common.ChannelStatusManuallyDisabled, "gpt-4o")
	chB1 := h.seedDirectChannel("chan-opsB-1", opsB.Id, "shared-tag", common.ChannelStatusEnabled, "gpt-4o")
	chB2Disabled := h.seedDirectChannel("chan-opsB-2", opsB.Id, "b-only-tag", common.ChannelStatusManuallyDisabled, "gpt-4o")

	// 1. List, search, tag_mode, and forged ?created_by= query all strictly isolate to own channels.
	for _, path := range []string{
		"/api/channel/?p=1&page_size=20",
		fmt.Sprintf("/api/channel/?p=1&page_size=20&created_by=%d", opsB.Id),
		"/api/channel/?p=1&page_size=20&created_by=0",
		"/api/channel/search?keyword=chan&p=1&page_size=20",
		"/api/channel/?p=1&page_size=20&tag_mode=true",
	} {
		listResp := h.doJSON(opsA, http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, listResp.Code, path)
		require.True(t, listResp.Success, path)
		ids := extractChannelIDsFromListData(t, listResp.Data)
		require.ElementsMatch(t, []int{chA1.Id, chA2.Id}, ids, path)
	}

	// opsB only sees opsB's channels.
	bList := h.doJSON(opsB, http.MethodGet, "/api/channel/?p=1&page_size=20", nil)
	require.Equal(t, http.StatusOK, bList.Code)
	require.ElementsMatch(t, []int{chB1.Id, chB2Disabled.Id}, extractChannelIDsFromListData(t, bList.Data))

	// Global admin & Root see all 6 channels and can filter by created_by.
	allList := h.doJSON(globalAdmin, http.MethodGet, "/api/channel/?p=1&page_size=20", nil)
	require.Equal(t, http.StatusOK, allList.Code)
	require.Len(t, extractChannelIDsFromListData(t, allList.Data), 6)

	unassignedList := h.doJSON(root, http.MethodGet, "/api/channel/?p=1&page_size=20&created_by=0", nil)
	require.Equal(t, http.StatusOK, unassignedList.Code)
	require.Equal(t, []int{chLegacy.Id}, extractChannelIDsFromListData(t, unassignedList.Data))

	// 2. Single-channel read/write/copy/test/balance/quota/multi-key/fetch_models reject foreign/legacy/missing IDs uniformly.
	getOther := h.doJSON(opsA, http.MethodGet, fmt.Sprintf("/api/channel/%d", chB1.Id), nil)
	getLegacy := h.doJSON(opsA, http.MethodGet, fmt.Sprintf("/api/channel/%d", chLegacy.Id), nil)
	getMissing := h.doJSON(opsA, http.MethodGet, "/api/channel/999999", nil)
	require.Equal(t, http.StatusForbidden, getOther.Code)
	require.Equal(t, http.StatusForbidden, getLegacy.Code)
	require.Equal(t, http.StatusForbidden, getMissing.Code)
	require.Equal(t, getOther.Message, getMissing.Message)

	// Own channel read succeeds.
	getOwn := h.doJSON(opsA, http.MethodGet, fmt.Sprintf("/api/channel/%d", chA1.Id), nil)
	require.Equal(t, http.StatusOK, getOwn.Code)
	require.True(t, getOwn.Success)

	// Cannot update, delete, copy, manual_enable, inspect quota, fetch models, or manage multi-key of opsB's channel.
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPut, "/api/channel/", map[string]any{
		"id":   chB1.Id,
		"name": "hacked",
	}).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodDelete, fmt.Sprintf("/api/channel/%d", chB1.Id), nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPost, fmt.Sprintf("/api/channel/copy/%d", chB1.Id), nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPost, fmt.Sprintf("/api/channel/%d/manual_enable", chB1.Id), nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodGet, fmt.Sprintf("/api/channel/%d/quota_usage", chB1.Id), nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodGet, fmt.Sprintf("/api/channel/update_balance/%d", chB1.Id), nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodGet, fmt.Sprintf("/api/channel/test/%d", chB1.Id), nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPost, "/api/channel/multi_key/manage", map[string]any{
		"channel_id": chB1.Id,
		"action":     "get_key_status",
	}).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPost, "/api/channel/fetch_models", map[string]any{
		"channel_id": chB1.Id,
		"type":       constant.ChannelTypeOpenAI,
	}).Code)

	// Updating own channel cannot forge created_by.
	updOwn := h.doJSON(opsA, http.MethodPut, "/api/channel/", map[string]any{
		"id":         chA1.Id,
		"name":       "chan-opsA-1-edited",
		"created_by": opsB.Id,
	})
	require.Equal(t, http.StatusOK, updOwn.Code)
	require.True(t, updOwn.Success)
	var reloadedA1 model.Channel
	require.NoError(t, h.db.First(&reloadedA1, chA1.Id).Error)
	require.Equal(t, "chan-opsA-1-edited", reloadedA1.Name)
	require.Equal(t, opsA.Id, reloadedA1.CreatedBy)

	// Copying own channel assigns copy to opsA.
	copyOwn := h.doJSON(opsA, http.MethodPost, fmt.Sprintf("/api/channel/copy/%d", chA1.Id), nil)
	require.Equal(t, http.StatusOK, copyOwn.Code)
	require.True(t, copyOwn.Success)
	copyID := int(copyOwn.Data.(map[string]any)["id"].(float64))
	var copied model.Channel
	require.NoError(t, h.db.First(&copied, copyID).Error)
	require.Equal(t, opsA.Id, copied.CreatedBy)
	require.NoError(t, copied.Delete())

	// 3. Batch operations & global-only endpoints.
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPost, "/api/channel/batch", map[string]any{
		"ids": []int{chA1.Id, chB1.Id},
	}).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPost, "/api/channel/batch/tag", map[string]any{
		"ids": []int{chA1.Id, chB1.Id},
		"tag": "hijack",
	}).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPost, "/api/channel/fix", nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPost, "/api/channel/batch/owner", map[string]any{
		"ids":      []int{chLegacy.Id},
		"owner_id": opsA.Id,
	}).Code)

	// 4. Shared tag isolation: opsA reading/disabling/editing shared-tag only affects opsA's channel.
	tagChans := h.doJSON(opsA, http.MethodGet, "/api/channel/tag/channels?tag=shared-tag", nil)
	require.Equal(t, http.StatusOK, tagChans.Code)
	require.Len(t, tagChans.Data.([]any), 1)
	require.Equal(t, float64(chA1.Id), tagChans.Data.([]any)[0].(map[string]any)["id"])

	require.Equal(t, http.StatusOK, h.doJSON(opsA, http.MethodPost, "/api/channel/tag/disabled", map[string]any{
		"tag": "shared-tag",
	}).Code)
	var afterA1, afterB1 model.Channel
	require.NoError(t, h.db.First(&afterA1, chA1.Id).Error)
	require.NoError(t, h.db.First(&afterB1, chB1.Id).Error)
	require.Equal(t, common.ChannelStatusManuallyDisabled, afterA1.Status)
	require.Equal(t, common.ChannelStatusEnabled, afterB1.Status)

	var b1Ability model.Ability
	require.NoError(t, h.db.Where("channel_id = ?", chB1.Id).First(&b1Ability).Error)
	require.True(t, b1Ability.Enabled, "opsB ability must stay enabled when opsA disables shared-tag")

	// Re-enable opsA's shared-tag channel.
	require.Equal(t, http.StatusOK, h.doJSON(opsA, http.MethodPost, "/api/channel/tag/enabled", map[string]any{
		"tag": "shared-tag",
	}).Code)

	// Shared tag quota policy must be blocked for own-only operator, while exclusive tag succeeds.
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodPut, "/api/channel/tag/quota_policy", map[string]any{
		"tag": "shared-tag",
		"quota_policy": map[string]any{
			"enabled":     true,
			"period":      "day",
			"quota_limit": 1000,
		},
	}).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodGet, "/api/channel/tag/quota_policy?tag=shared-tag", nil).Code)

	require.Equal(t, http.StatusOK, h.doJSON(opsA, http.MethodPut, "/api/channel/tag/quota_policy", map[string]any{
		"tag": "a-only-tag",
		"quota_policy": map[string]any{
			"enabled":     true,
			"period":      "day",
			"quota_limit": 1000,
		},
	}).Code)
	exclusiveRead := h.doJSON(opsA, http.MethodGet, "/api/channel/tag/quota_policy?tag=a-only-tag", nil)
	require.Equal(t, http.StatusOK, exclusiveRead.Code)
	require.True(t, exclusiveRead.Success)

	// 5. DeleteDisabledChannel only deletes opsA's disabled channel (chA2), leaving chB2Disabled and chLegacy intact.
	delDisabled := h.doJSON(opsA, http.MethodDelete, "/api/channel/disabled", nil)
	require.Equal(t, http.StatusOK, delDisabled.Code)
	require.Equal(t, float64(1), delDisabled.Data)
	var cnt int64
	require.NoError(t, h.db.Model(&model.Channel{}).Where("id = ?", chA2.Id).Count(&cnt).Error)
	require.Equal(t, int64(0), cnt)
	require.NoError(t, h.db.Model(&model.Channel{}).Where("id IN ?", []int{chB2Disabled.Id, chLegacy.Id}).Count(&cnt).Error)
	require.Equal(t, int64(2), cnt)

	// 6. Cross-module channel exposure isolation.
	now := time.Now().Unix()
	require.NoError(t, h.db.Create(&model.Log{UserId: opsA.Id, Username: opsA.Username, Type: model.LogTypeConsume, ChannelId: chA1.Id, Quota: 100, CreatedAt: now - 60, Group: "default", ModelName: "gpt-4o"}).Error)
	require.NoError(t, h.db.Create(&model.Log{UserId: opsB.Id, Username: opsB.Username, Type: model.LogTypeConsume, ChannelId: chB1.Id, Quota: 200, CreatedAt: now - 60, Group: "default", ModelName: "gpt-4o"}).Error)
	require.NoError(t, h.db.Create(&model.Log{UserId: root.Id, Username: root.Username, Type: model.LogTypeConsume, ChannelId: 88888, Quota: 300, CreatedAt: now - 60, Group: "default", ModelName: "gpt-4o"}).Error)

	// Channel usage: opsA sees only chA1 and zero deleted_usage.
	usageResp := h.doJSON(opsA, http.MethodGet, fmt.Sprintf("/api/channel/usage?start_time=%d&end_time=%d&p=1&page_size=20", now-3600, now), nil)
	require.Equal(t, http.StatusOK, usageResp.Code)
	require.True(t, usageResp.Success)
	usageData := usageResp.Data.(map[string]any)
	require.Equal(t, []int{chA1.Id}, extractChannelIDsFromListData(t, usageData))
	deletedUsage := usageData["deleted_usage"].(map[string]any)
	require.Equal(t, float64(0), deletedUsage["total_requests"])

	// Monitor channels: opsA only sees chA1.
	monResp := h.doJSON(opsA, http.MethodGet, fmt.Sprintf("/api/monitor/channels?start_time=%d&end_time=%d&group_by=channel&exact_range=true", now-3600, now), nil)
	require.Equal(t, http.StatusOK, monResp.Code)
	require.True(t, monResp.Success)
	monItems := monResp.Data.([]any)
	require.Len(t, monItems, 1)
	require.Equal(t, float64(chA1.Id), monItems[0].(map[string]any)["channel_id"])

	// Scoped channel views do not need site-wide traffic or queue metrics.
	const concurrencyPath = "/api/channel_concurrency/stats"
	scopedStats := h.doJSON(opsA, http.MethodGet, concurrencyPath, nil)
	require.True(t, scopedStats.Success, scopedStats.Message)
	stats := scopedStats.Data.(map[string]any)
	require.NotContains(t, stats, "metrics")
	require.Len(t, stats["config"], 1)
	require.Contains(t, stats["config"], "default_max_concurrency")
	for _, item := range stats["channels"].([]any) {
		require.Equal(t, float64(chA1.Id), item.(map[string]any)["channel_id"])
	}
	require.Contains(t, h.doJSON(root, http.MethodGet, concurrencyPath, nil).Data, "metrics")

	// Log channel options: opsA only sees chA1.
	optResp := h.doJSON(opsA, http.MethodGet, "/api/log/channel-options?keyword=chan", nil)
	require.Equal(t, http.StatusOK, optResp.Code)
	optItems := optResp.Data.(map[string]any)["items"].([]any)
	require.Len(t, optItems, 1)
	require.Equal(t, float64(chA1.Id), optItems[0].(map[string]any)["id"])

	// Global logs / smart routing / upstream accounts blocked by default for channel_ops.
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodGet, "/api/log/", nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodGet, "/api/route_insight/channels", nil).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodGet, "/api/upstream_accounts", nil).Code)

	// Token channel options & sk-xxx-channelID relay pin strictly limited to own channels.
	tokChanResp := h.doJSON(opsA, http.MethodGet, "/api/token/channels?group=default", nil)
	require.Equal(t, http.StatusOK, tokChanResp.Code)
	require.True(t, tokChanResp.Success, tokChanResp.Message)
	tokChanItems := tokChanResp.Data.([]any)
	require.Len(t, tokChanItems, 1)
	require.Equal(t, float64(chA1.Id), tokChanItems[0].(map[string]any)["id"])

	// Saving a token with another operator's channel in channel_limits must fail.
	badTokResp := h.doJSON(opsA, http.MethodPost, "/api/token/", map[string]any{
		"name":                   "opsA-bad-limit",
		"group":                  "default",
		"remain_quota":           1000,
		"expired_time":           -1,
		"channel_limits_enabled": true,
		"channel_limits":         fmt.Sprintf("%d", chB1.Id),
	})
	require.Equal(t, http.StatusOK, badTokResp.Code)
	require.False(t, badTokResp.Success)

	// Saving a token with own channel in channel_limits succeeds.
	goodTokResp := h.doJSON(opsA, http.MethodPost, "/api/token/", map[string]any{
		"name":                   "opsA-good-limit",
		"group":                  "default",
		"remain_quota":           1000,
		"expired_time":           -1,
		"channel_limits_enabled": true,
		"channel_limits":         fmt.Sprintf("%d", chA1.Id),
	})
	require.Equal(t, http.StatusOK, goodTokResp.Code)
	require.True(t, goodTokResp.Success, goodTokResp.Message)

	// Relay sk-<token>-<channelID> check.
	tok := &model.Token{
		UserId:         opsA.Id,
		Key:            "opsatokenkey1234567890",
		Status:         common.TokenStatusEnabled,
		Name:           "opsA-tok",
		Group:          "default",
		UnlimitedQuota: true,
		ExpiredTime:    -1,
	}
	require.NoError(t, h.db.Create(tok).Error)

	relayCheck := gin.New()
	relayCheck.GET("/probe", middleware.TokenAuth(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"specific_channel_id": c.GetString("specific_channel_id")})
	})

	reqOwn := httptest.NewRequest(http.MethodGet, "/probe", nil)
	reqOwn.Header.Set("Authorization", fmt.Sprintf("Bearer sk-%s-%d", tok.Key, chA1.Id))
	wOwn := httptest.NewRecorder()
	relayCheck.ServeHTTP(wOwn, reqOwn)
	require.Equal(t, http.StatusOK, wOwn.Code)

	reqForeign := httptest.NewRequest(http.MethodGet, "/probe", nil)
	reqForeign.Header.Set("Authorization", fmt.Sprintf("Bearer sk-%s-%d", tok.Key, chB1.Id))
	wForeign := httptest.NewRecorder()
	relayCheck.ServeHTTP(wForeign, reqForeign)
	require.Equal(t, http.StatusForbidden, wForeign.Code)

	// 7. Root assigns unassigned legacy channel to opsA via /api/channel/batch/owner.
	ownerOpts := h.doJSON(root, http.MethodGet, "/api/channel/owner_options", nil)
	require.Equal(t, http.StatusOK, ownerOpts.Code)
	require.True(t, ownerOpts.Success)

	assignResp := h.doJSON(root, http.MethodPost, "/api/channel/batch/owner", map[string]any{
		"ids":      []int{chLegacy.Id},
		"owner_id": opsA.Id,
	})
	require.Equal(t, http.StatusOK, assignResp.Code)
	require.True(t, assignResp.Success)

	// opsA immediately sees chLegacy now!
	afterAssignList := h.doJSON(opsA, http.MethodGet, "/api/channel/?p=1&page_size=20", nil)
	require.Equal(t, http.StatusOK, afterAssignList.Code)
	require.ElementsMatch(t, []int{chA1.Id, chLegacy.Id}, extractChannelIDsFromListData(t, afterAssignList.Data))

	// 8. Multi-role union: adding readonly (channel.read) grants opsA global read,
	// while write/delete remains restricted to own channels (no global channel.manage).
	_, _, err = model.SetUserAdminRoles(opsA.Id, []int{channelOpsRole.Id, readonlyRole.Id}, root.Id, root.Username)
	require.NoError(t, err)
	hybridList := h.doJSON(opsA, http.MethodGet, "/api/channel/?p=1&page_size=20", nil)
	require.Equal(t, http.StatusOK, hybridList.Code)
	require.Contains(t, extractChannelIDsFromListData(t, hybridList.Data), chB1.Id)
	require.Contains(t, extractChannelIDsFromListData(t, hybridList.Data), chRoot.Id)
	// Still cannot delete opsB's channel!
	require.Equal(t, http.StatusForbidden, h.doJSON(opsA, http.MethodDelete, fmt.Sprintf("/api/channel/%d", chB1.Id), nil).Code)
}

func setupChannelOwnerPair(t *testing.T) (*rbacTestHarness, *model.User, *model.User, *model.Channel, *model.Channel) {
	t.Helper()
	h := setupChannelOwnerScopeTest(t)
	root := h.createUser("root", common.RoleRootUser)
	ops := h.createUser("ops", common.RoleCommonUser)
	role := h.roleByCode(constant.AdminRoleCodeChannelOps)
	_, _, err := model.SetUserAdminRoles(ops.Id, []int{role.Id}, root.Id, root.Username)
	require.NoError(t, err)
	ops.Role = common.RoleAdminUser
	own := h.seedDirectChannel("own", ops.Id, "scope-pool", common.ChannelStatusEnabled, "gpt-4o")
	other := h.seedDirectChannel("other", root.Id, "scope-pool", common.ChannelStatusEnabled, "gpt-4o")
	return h, root, ops, own, other
}

func TestChannelOwnerScope_ModelBindings(t *testing.T) {
	h, root, ops, own, _ := setupChannelOwnerPair(t)
	meta := &model.Model{ModelName: "gpt-4o", NameRule: model.NameRuleExact}
	require.NoError(t, h.db.Create(meta).Error)
	path := fmt.Sprintf("/api/models/%d", meta.Id)
	all := h.doJSON(root, http.MethodGet, path, nil)
	require.True(t, all.Success, all.Message)
	require.Len(t, all.Data.(map[string]any)["bound_channels"], 2)
	res := h.doJSON(ops, http.MethodGet, path, nil)
	require.True(t, res.Success, res.Message)
	channels := res.Data.(map[string]any)["bound_channels"].([]any)
	require.Len(t, channels, 1)
	require.Equal(t, own.Name, channels[0].(map[string]any)["name"])
}

func TestChannelOwnerScope_InheritedSharedQuota(t *testing.T) {
	h, root, ops, own, _ := setupChannelOwnerPair(t)
	t.Cleanup(func() { model.InvalidateTagPolicyCache(own.GetTag()) })
	res := h.doJSON(root, http.MethodPut, "/api/channel/tag/quota_policy", map[string]any{
		"tag": own.GetTag(), "quota_policy": map[string]any{"enabled": true, "period": "day", "quota_limit": 721},
	})
	require.True(t, res.Success, res.Message)
	path := fmt.Sprintf("/api/channel/%d/quota_usage", own.Id)
	require.True(t, h.doJSON(root, http.MethodGet, path, nil).Data.(map[string]any)["found"].(bool))
	require.Equal(t, http.StatusForbidden, h.doJSON(ops, http.MethodGet, path, nil).Code)
	settings := own.GetSetting()
	settings.QuotaPolicy.Enabled, settings.QuotaPolicy.Period, settings.QuotaPolicy.QuotaLimit = true, "day", 255
	own.SetSetting(settings)
	require.NoError(t, own.Update())
	res = h.doJSON(ops, http.MethodGet, path, nil)
	require.True(t, res.Success, res.Message)
	require.Equal(t, float64(255), res.Data.(map[string]any)["policy"].(map[string]any)["quota_limit"])
}

func newChannelTokenTestContext() *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/probe", nil)
	return c
}

func TestChannelOwnerScope_TransferWithStaleCache(t *testing.T) {
	h, root, ops, own, other := setupChannelOwnerPair(t)
	before := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = before })
	model.InitChannelCache()
	// Simulate another instance transferring the channel before this cache refreshes.
	_, err := model.BatchUpdateChannelOwner([]int{own.Id}, root.Id)
	require.NoError(t, err)
	require.False(t, model.IsChannelOwnedByUser(own.Id, ops.Id))
	require.True(t, model.IsChannelOwnedByUser(own.Id, root.Id))
	require.Equal(t, http.StatusForbidden, h.doJSON(ops, http.MethodGet, fmt.Sprintf("/api/channel/update_balance/%d", own.Id), nil).Code)
	tok := &model.Token{UserId: ops.Id, ChannelLimitsEnabled: true, ChannelLimits: fmt.Sprint(own.Id)}
	context := newChannelTokenTestContext()
	require.Error(t, middleware.SetupContextForToken(context, tok))
	require.True(t, context.IsAborted())
	context = newChannelTokenTestContext()
	require.Error(t, middleware.SetupContextForToken(context, &model.Token{UserId: ops.Id}, "key", fmt.Sprint(own.Id)))
	_, err = model.BatchUpdateChannelOwner([]int{other.Id}, ops.Id)
	require.NoError(t, err)
	tok.ChannelLimits = fmt.Sprintf("%d,%d", own.Id, other.Id)
	context = newChannelTokenTestContext()
	require.NoError(t, middleware.SetupContextForToken(context, tok))
	require.Equal(t, []int{other.Id}, middleware.GetAllowedTokenChannelIDs(context))
}

func TestChannelOwnerScope_TransferClearsLastAllowedChannel(t *testing.T) {
	h, root, ops, own, _ := setupChannelOwnerPair(t)
	tok := &model.Token{UserId: ops.Id, Key: "scope-limit-key", Name: "limited", ChannelLimitsEnabled: true, ChannelLimits: fmt.Sprint(own.Id)}
	require.NoError(t, h.db.Create(tok).Error)
	require.True(t, h.doJSON(root, http.MethodPost, "/api/channel/batch/owner", map[string]any{"ids": []int{own.Id}, "owner_id": root.Id}).Success)
	context := newChannelTokenTestContext()
	require.Error(t, middleware.SetupContextForToken(context, tok))
	require.True(t, context.IsAborted())
	resp := h.doJSON(ops, http.MethodGet, fmt.Sprintf("/api/token/%d", tok.Id), nil)
	require.True(t, resp.Success, resp.Message)
	require.Empty(t, resp.Data.(map[string]any)["channel_limits"])
	require.Equal(t, true, resp.Data.(map[string]any)["channel_limits_enabled"])
}

func TestChannelOwnerScope_AssignmentIsExplicitAndAtomic(t *testing.T) {
	h, root, ops, own, _ := setupChannelOwnerPair(t)
	regular := h.createUser("regular", common.RoleCommonUser)
	disabled := h.createUser("inactive", common.RoleAdminUser)
	require.NoError(t, h.db.Model(disabled).Update("status", common.UserStatusDisabled).Error)
	for _, body := range []map[string]any{
		{"ids": []int{own.Id}},
		{"ids": []int{own.Id}, "owner_id": nil},
		{"ids": []int{own.Id, 999999}, "owner_id": root.Id},
		{"ids": []int{own.Id}, "owner_id": regular.Id},
		{"ids": []int{own.Id}, "owner_id": disabled.Id},
	} {
		require.False(t, h.doJSON(root, http.MethodPost, "/api/channel/batch/owner", body).Success, "%v", body)
		require.True(t, model.IsChannelOwnedByUser(own.Id, ops.Id))
	}
	require.True(t, h.doJSON(root, http.MethodPost, "/api/channel/batch/owner", map[string]any{"ids": []int{own.Id}, "owner_id": 0}).Success)
	require.Equal(t, http.StatusForbidden, h.doJSON(ops, http.MethodGet, fmt.Sprintf("/api/channel/%d", own.Id), nil).Code)
}

func TestChannelOwnerScope_StaleSavesCannotRestoreOwner(t *testing.T) {
	_, root, ops, own, _ := setupChannelOwnerPair(t)
	_, err := model.BatchUpdateChannelOwner([]int{own.Id}, root.Id)
	require.NoError(t, err)
	stale := *own
	stale.Name = "stale"
	require.ErrorIs(t, stale.UpdateForOwner(&ops.Id), model.ErrChannelScope)
	require.ErrorIs(t, stale.SaveUpstreamKey("outdated"), model.ErrChannelScope)
	stale.Models = "outdated"
	require.ErrorIs(t, stale.SaveUpstreamModels(true), model.ErrChannelScope)
	stale.UpdateBalance(123.45)
	stale.UpdateResponseTime(12345)
	require.ErrorIs(t, model.RecoverChannelForOwner(own.Id, nil, &ops.Id), model.ErrChannelScope)
	require.ErrorIs(t, model.EnableChannelByTagForOwner(own.GetTag(), &ops.Id), model.ErrChannelScope)
	current, err := model.GetChannelById(own.Id, true)
	require.NoError(t, err)
	require.Equal(t, own.Name, current.Name)
	require.NotEqual(t, "outdated", current.Key)
	require.Equal(t, own.Models, current.Models)
	require.Equal(t, own.Balance, current.Balance)
	require.Equal(t, own.ResponseTime, current.ResponseTime)
	require.NoError(t, own.SaveWithoutKey())
	require.False(t, model.IsChannelOwnedByUser(own.Id, ops.Id))
	require.NoError(t, own.Update())
	require.True(t, model.IsChannelOwnedByUser(own.Id, root.Id))
}

func TestChannelOwnerScope_TagSearchPagesKeepWholeTags(t *testing.T) {
	h, _, ops, own, other := setupChannelOwnerPair(t)
	second := h.seedDirectChannel("own-two", ops.Id, own.GetTag(), common.ChannelStatusEnabled, own.Models)
	for _, path := range []string{"/api/channel/?", "/api/channel/search?keyword=own&"} {
		res := h.doJSON(ops, http.MethodGet, path+"tag_mode=true&p=1&page_size=1", nil)
		require.True(t, res.Success, res.Message)
		require.Equal(t, float64(1), res.Data.(map[string]any)["total"])
		require.ElementsMatch(t, []int{own.Id, second.Id}, extractChannelIDsFromListData(t, res.Data))
		res = h.doJSON(ops, http.MethodGet, path+"tag_mode=true&p=2&page_size=1", nil)
		require.True(t, res.Success, res.Message)
		require.Empty(t, extractChannelIDsFromListData(t, res.Data))
	}
	// The tag has a different owner's channel too. A zero weight must be
	// written to both our channels and their abilities without touching it.
	require.NoError(t, h.db.Model(&model.Channel{}).Where("tag = ?", own.GetTag()).Update("weight", 9).Error)
	require.NoError(t, h.db.Model(&model.Ability{}).Where("tag = ?", own.GetTag()).Update("weight", 9).Error)
	res := h.doJSON(ops, http.MethodPut, "/api/channel/tag", map[string]any{"tag": own.GetTag(), "weight": 0})
	require.True(t, res.Success, res.Message)
	for _, ch := range []*model.Channel{own, second, other} {
		var ability model.Ability
		require.NoError(t, h.db.Where("channel_id = ?", ch.Id).First(&ability).Error)
		expected := 0
		if ch.Id == other.Id {
			expected = 9
		}
		current, err := model.GetChannelById(ch.Id, false)
		require.NoError(t, err)
		require.Equal(t, expected, current.GetWeight())
		require.EqualValues(t, expected, ability.Weight)
	}
}

func TestChannelOwnerScope_RevokedRoleDeniesExistingLimits(t *testing.T) {
	_, root, ops, own, _ := setupChannelOwnerPair(t)
	token := &model.Token{UserId: ops.Id, ChannelLimitsEnabled: true, ChannelLimits: fmt.Sprint(own.Id)}
	require.NoError(t, middleware.SetupContextForToken(newChannelTokenTestContext(), token))
	_, _, err := model.SetUserAdminRoles(ops.Id, nil, root.Id, root.Username)
	require.NoError(t, err)
	require.Error(t, middleware.SetupContextForToken(newChannelTokenTestContext(), token))
	require.NoError(t, middleware.SetupContextForToken(newChannelTokenTestContext(), &model.Token{UserId: ops.Id}))
}
