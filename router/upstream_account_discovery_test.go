package router

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestUpstreamAccountDiscoveryRBACAndScope(t *testing.T) {
	h := setupChannelOwnerScopeTest(t)
	require.NoError(t, h.db.AutoMigrate(
		&model.Option{},
		&model.UpstreamAccount{},
		&model.UpstreamAccountSnapshot{},
		&model.CRSSite{},
		&model.CPASite{},
	))

	root := h.createUser("root-disc", common.RoleRootUser)
	auditor := h.createUser("auditor-disc", common.RoleCommonUser)
	accountOnly := h.createUser("account-only-disc", common.RoleCommonUser)
	ownChannelReader := h.createUser("own-reader-disc", common.RoleCommonUser)
	accountManager := h.createUser("account-mgr-disc", common.RoleCommonUser)
	normalUser := h.createUser("normal-disc", common.RoleCommonUser)

	// Built-in readonly role has channel.read + upstream_account.read, without upstream_account.manage
	auditorRole := h.roleByCode(constant.AdminRoleCodeReadonly)
	_, _, err := model.SetUserAdminRoles(auditor.Id, []int{auditorRole.Id}, root.Id, root.Username)
	require.NoError(t, err)
	auditor.Role = common.RoleAdminUser

	// Account management alone cannot change the shared channel ignore list.
	rawAccountOnlyPerms, err := common.Marshal([]string{constant.PermUpstreamAccountRead, constant.PermUpstreamAccountManage})
	require.NoError(t, err)
	accountOnlyRole := &model.AdminRole{
		Code:        "custom_upstream_read_only",
		Name:        "仅管理上游账户",
		Permissions: string(rawAccountOnlyPerms),
		Enabled:     true,
	}
	require.NoError(t, h.db.Create(accountOnlyRole).Error)
	_, _, err = model.SetUserAdminRoles(accountOnly.Id, []int{accountOnlyRole.Id}, root.Id, root.Username)
	require.NoError(t, err)
	accountOnly.Role = common.RoleAdminUser

	// Custom role: upstream_account.manage + channel.read_own
	rawOwnPerms, err := common.Marshal([]string{constant.PermUpstreamAccountRead, constant.PermUpstreamAccountManage, constant.PermChannelReadOwn})
	require.NoError(t, err)
	ownReaderRole := &model.AdminRole{
		Code:        "custom_upstream_own_channel",
		Name:        "上游账户+本人渠道",
		Permissions: string(rawOwnPerms),
		Enabled:     true,
	}
	require.NoError(t, h.db.Create(ownReaderRole).Error)
	_, _, err = model.SetUserAdminRoles(ownChannelReader.Id, []int{ownReaderRole.Id}, root.Id, root.Username)
	require.NoError(t, err)
	ownChannelReader.Role = common.RoleAdminUser

	// Custom role: upstream_account.read + upstream_account.manage + channel.read
	rawMgrPerms, err := common.Marshal([]string{
		constant.PermUpstreamAccountRead,
		constant.PermUpstreamAccountManage,
		constant.PermChannelRead,
	})
	require.NoError(t, err)
	mgrRole := &model.AdminRole{
		Code:        "custom_upstream_mgr",
		Name:        "上游账户管理",
		Permissions: string(rawMgrPerms),
		Enabled:     true,
	}
	require.NoError(t, h.db.Create(mgrRole).Error)
	_, _, err = model.SetUserAdminRoles(accountManager.Id, []int{mgrRole.Id}, root.Id, root.Username)
	require.NoError(t, err)
	accountManager.Role = common.RoleAdminUser

	// Seed channels owned by different users
	baseA := "https://alpha.relay.example.com/v1"
	baseB := "https://beta.relay.example.com/v1"
	chA := &model.Channel{
		Name:        "alpha-ch",
		Type:        constant.ChannelTypeOpenAI,
		Key:         "sk-alpha-secret",
		Status:      common.ChannelStatusEnabled,
		BaseURL:     &baseA,
		Group:       "default",
		Models:      "gpt-4o",
		CreatedBy:   root.Id,
		CreatedTime: common.GetTimestamp(),
	}
	chB := &model.Channel{
		Name:        "beta-ch",
		Type:        constant.ChannelTypeAnthropic,
		Key:         "sk-beta-secret",
		Status:      common.ChannelStatusEnabled,
		BaseURL:     &baseB,
		Group:       "default",
		Models:      "claude-sonnet-4",
		CreatedBy:   ownChannelReader.Id,
		CreatedTime: common.GetTimestamp(),
	}
	require.NoError(t, chA.Insert())
	require.NoError(t, chB.Insert())

	// Normal user forbidden
	require.Equal(t, http.StatusForbidden, h.doJSON(normalUser, http.MethodGet, "/api/upstream_accounts/unconfigured", nil).Code)

	// Root sees both hosts
	rootResp := h.doJSON(root, http.MethodGet, "/api/upstream_accounts/unconfigured", nil)
	require.Equal(t, http.StatusOK, rootResp.Code)
	require.True(t, rootResp.Success, rootResp.Message)
	rootData := rootResp.Data.(map[string]any)
	require.Equal(t, "all", rootData["channel_scope"])
	require.Len(t, rootData["items"].([]any), 2)

	// Auditor can read discovery list, but cannot ignore or restore
	auditorResp := h.doJSON(auditor, http.MethodGet, "/api/upstream_accounts/unconfigured", nil)
	require.Equal(t, http.StatusOK, auditorResp.Code)
	require.True(t, auditorResp.Success)
	require.Len(t, auditorResp.Data.(map[string]any)["items"].([]any), 2)
	require.Equal(t, http.StatusForbidden, h.doJSON(auditor, http.MethodPost, "/api/upstream_accounts/unconfigured/ignore", map[string]any{"host": "alpha.relay.example.com"}).Code)
	require.Equal(t, http.StatusForbidden, h.doJSON(auditor, http.MethodPost, "/api/upstream_accounts/unconfigured/restore", map[string]any{"host": "alpha.relay.example.com"}).Code)

	// Role with upstream_account.read but no channel permission gets empty list with channel_scope=none
	noChanResp := h.doJSON(accountOnly, http.MethodGet, "/api/upstream_accounts/unconfigured", nil)
	require.Equal(t, http.StatusOK, noChanResp.Code)
	require.True(t, noChanResp.Success)
	noChanData := noChanResp.Data.(map[string]any)
	require.Equal(t, "none", noChanData["channel_scope"])
	require.Empty(t, noChanData["items"].([]any))
	require.Empty(t, noChanData["ignored"].([]any))

	// Role with upstream_account.read + channel.read_own only sees own channel's host (beta)
	ownResp := h.doJSON(ownChannelReader, http.MethodGet, "/api/upstream_accounts/unconfigured", nil)
	require.Equal(t, http.StatusOK, ownResp.Code)
	require.True(t, ownResp.Success)
	ownData := ownResp.Data.(map[string]any)
	require.Equal(t, "own", ownData["channel_scope"])
	ownItems := ownData["items"].([]any)
	require.Len(t, ownItems, 1)
	require.Equal(t, "beta.relay.example.com", ownItems[0].(map[string]any)["host"])

	// Even a manager limited to own channels cannot mutate a global list,
	// including when a host is visible in the manager's own scope.
	for _, user := range []*model.User{accountOnly, ownChannelReader} {
		for _, action := range []string{"ignore", "restore"} {
			for _, host := range []string{"alpha.relay.example.com", "beta.relay.example.com"} {
				resp := h.doJSON(user, http.MethodPost, "/api/upstream_accounts/unconfigured/"+action, map[string]any{"host": host})
				require.Equal(t, http.StatusForbidden, resp.Code)
				require.Nil(t, resp.Data)
			}
		}
	}

	// Manager can ignore & restore
	ignoreResp := h.doJSON(accountManager, http.MethodPost, "/api/upstream_accounts/unconfigured/ignore", map[string]any{"host": "alpha.relay.example.com"})
	require.Equal(t, http.StatusOK, ignoreResp.Code)
	require.True(t, ignoreResp.Success, ignoreResp.Message)
	require.Equal(t, map[string]any{"host": "alpha.relay.example.com", "ignored": true}, ignoreResp.Data)
	ownAfterIgnore := h.doJSON(ownChannelReader, http.MethodGet, "/api/upstream_accounts/unconfigured", nil)
	require.Empty(t, ownAfterIgnore.Data.(map[string]any)["ignored"])

	afterIgnore := h.doJSON(accountManager, http.MethodGet, "/api/upstream_accounts/unconfigured", nil)
	require.True(t, afterIgnore.Success)
	require.Len(t, afterIgnore.Data.(map[string]any)["items"].([]any), 1)
	require.Len(t, afterIgnore.Data.(map[string]any)["ignored"].([]any), 1)

	restoreResp := h.doJSON(accountManager, http.MethodPost, "/api/upstream_accounts/unconfigured/restore", map[string]any{"host": "alpha.relay.example.com"})
	require.Equal(t, http.StatusOK, restoreResp.Code)
	require.True(t, restoreResp.Success, restoreResp.Message)

	afterRestore := h.doJSON(accountManager, http.MethodGet, "/api/upstream_accounts/unconfigured", nil)
	require.True(t, afterRestore.Success)
	require.Len(t, afterRestore.Data.(map[string]any)["items"].([]any), 2)
	require.Empty(t, afterRestore.Data.(map[string]any)["ignored"].([]any))

	require.NoError(t, h.db.Create(&model.UpstreamAccount{
		AccountType: model.UpstreamAccountTypeNewAPI, Name: "panel", BaseURL: "https://panel.example.com/v1", AccessTokenEncrypted: "enc",
	}).Error)
	const aliases = "/api/upstream_accounts/site_aliases"
	body := map[string]any{"host": "beta.relay.example.com", "target_host": "panel.example.com"}
	for _, user := range []*model.User{normalUser, auditor, accountOnly, ownChannelReader} {
		for _, endpoint := range []string{aliases, aliases + "/remove"} {
			require.Equal(t, http.StatusForbidden, h.doJSON(user, http.MethodPost, endpoint, body).Code)
		}
	}
	require.False(t, h.doJSON(accountManager, http.MethodPost, aliases, map[string]any{"host": "incomplete.example"}).Success)
	added := h.doJSON(accountManager, http.MethodPost, aliases, body)
	require.True(t, added.Success, added.Message)
	full := h.doJSON(auditor, http.MethodGet, "/api/upstream_accounts/unconfigured", nil).Data.(map[string]any)
	require.Equal(t, map[string]any{"beta.relay.example.com": "panel.example.com"}, full["site_aliases"])
	require.Len(t, full["items"], 1)
	for _, user := range []*model.User{accountOnly, ownChannelReader} {
		scoped := h.doJSON(user, http.MethodGet, "/api/upstream_accounts/unconfigured", nil).Data.(map[string]any)
		require.NotContains(t, scoped, "site_aliases")
		require.NotContains(t, scoped, "configured_sites")
		require.Empty(t, scoped["items"])
	}
	require.True(t, h.doJSON(accountManager, http.MethodPost, aliases+"/remove", body).Success)
	require.Len(t, h.doJSON(root, http.MethodGet, "/api/upstream_accounts/unconfigured", nil).Data.(map[string]any)["items"], 2)
}
