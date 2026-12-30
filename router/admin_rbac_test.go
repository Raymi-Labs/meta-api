package router

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type rbacTestHarness struct {
	t      *testing.T
	engine *gin.Engine
	db     *gorm.DB
	seq    int
}

type rbacResp struct {
	Code    int
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

func setupAdminRBACTest(t *testing.T) *rbacTestHarness {
	t.Helper()
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldSQLite, oldMySQL, oldPG, oldRedis := common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL, common.RedisEnabled
	oldGlobal, oldCritical := common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable
	model.DB, model.LOG_DB = db, db
	common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL, common.RedisEnabled = true, false, false, false
	common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = false, false
	model.ResetAdminRBACCache()

	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL, common.RedisEnabled = oldSQLite, oldMySQL, oldPG, oldRedis
		common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = oldGlobal, oldCritical
		model.ResetAdminRBACCache()
		_ = sqlDB.Close()
	})

	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.Option{},
		&model.Log{},
		&model.Token{},
		&model.Channel{},
		&model.Redemption{},
		&model.Ticket{},
		&model.TicketMessage{},
		&model.TicketAttachment{},
		&model.PartnerApplication{},
		&model.DesktopFeedback{},
		&model.PasskeyCredential{},
		&model.ModelPermission{},
		&model.UserSubscription{},
		&model.SubscriptionIssuance{},
		&model.SellableTokenIssuance{},
		&model.IPBlacklist{},
		&model.ContentSafetyViolation{},
		&model.ContentSafetyReviewCase{},
	))

	engine := gin.New()
	engine.Use(sessions.Sessions("rbac-test", cookie.NewStore([]byte("rbac-test-session-secret"))))
	engine.Use(func(c *gin.Context) {
		if raw := c.GetHeader("X-Test-User"); raw != "" {
			id, _ := strconv.Atoi(raw)
			role, _ := strconv.Atoi(c.GetHeader("X-Test-Role"))
			session := sessions.Default(c)
			session.Set("username", "user-"+raw)
			session.Set("role", role)
			session.Set("id", id)
			session.Set("status", common.UserStatusEnabled)
		}
		c.Next()
	})
	SetApiRouter(engine)
	SetDesktopUpdateRouter(engine)

	return &rbacTestHarness{t: t, engine: engine, db: db}
}

func (h *rbacTestHarness) createUser(name string, role int) *model.User {
	h.t.Helper()
	h.seq++
	user := &model.User{
		Username:    fmt.Sprintf("%s_%d", name, h.seq),
		DisplayName: name,
		Password:    "password1234",
		Role:        role,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		Quota:       500000,
		AffCode:     fmt.Sprintf("aff%06d", h.seq),
	}
	require.NoError(h.t, h.db.Create(user).Error)
	return user
}

func (h *rbacTestHarness) call(userID, sessionRole int, method, path string, body any) rbacResp {
	h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		raw, err := common.Marshal(body)
		require.NoError(h.t, err)
		buf.Write(raw)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if userID > 0 {
		req.Header.Set("X-Test-User", strconv.Itoa(userID))
		req.Header.Set("X-Test-Role", strconv.Itoa(sessionRole))
		req.Header.Set("New-Api-User", strconv.Itoa(userID))
	}
	w := httptest.NewRecorder()
	h.engine.ServeHTTP(w, req)
	resp := rbacResp{Code: w.Code}
	_ = common.Unmarshal(w.Body.Bytes(), &resp)
	return resp
}

func TestAdminRBACMigrationBackfillOnce(t *testing.T) {
	h := setupAdminRBACTest(t)
	// Exercise the backfill flag lookup against the real options table so the
	// reserved `key` column is quoted by the dialect, not hand-written SQL.
	require.True(t, h.db.Migrator().HasTable(&model.Option{}))
	root := h.createUser("root", common.RoleRootUser)
	legacyAdmin := h.createUser("legacy", common.RoleAdminUser)
	commonUser := h.createUser("normal", common.RoleCommonUser)

	// First migration seeds 6 preset roles and binds pre-existing RoleAdminUser to legacy_admin.
	require.NoError(t, model.MigrateAdminRBAC(h.db))

	roles, err := model.ListAdminRoles()
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(roles), 6)

	access, err := model.ResolveUserAdminAccess(legacyAdmin.Id, common.RoleAdminUser)
	require.NoError(t, err)
	require.True(t, access.HasPermission(constant.PermChannelManage))
	require.Len(t, access.Roles, 1)
	require.Equal(t, constant.AdminRoleCodeLegacyAdmin, access.Roles[0].Code)

	normalAccess, err := model.ResolveUserAdminAccess(commonUser.Id, common.RoleCommonUser)
	require.NoError(t, err)
	require.False(t, normalAccess.HasAnyAdminAccess())

	// Root clears legacyAdmin's roles -> reverts to common user and must NOT be re-backfilled on restart.
	_, newRole, err := model.SetUserAdminRoles(legacyAdmin.Id, []int{}, root.Id, root.Username)
	require.NoError(t, err)
	require.Equal(t, common.RoleCommonUser, newRole)

	// Simulate an admin manually set to role=10 with zero roles after backfill option exists.
	require.NoError(t, h.db.Model(&model.User{}).Where("id = ?", legacyAdmin.Id).Update("role", common.RoleAdminUser).Error)
	require.NoError(t, model.MigrateAdminRBAC(h.db))

	afterRestart, err := model.ResolveUserAdminAccess(legacyAdmin.Id, common.RoleAdminUser)
	require.NoError(t, err)
	require.Empty(t, afterRestart.Roles)
	require.False(t, afterRestart.HasPermission(constant.PermTicketRead))
}

func TestAdminRBACMultiRoleLiveRevocationAndBoundaries(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, model.MigrateAdminRBAC(h.db))

	root := h.createUser("root", common.RoleRootUser)
	staff := h.createUser("staff", common.RoleCommonUser)
	otherStaff := h.createUser("peer", common.RoleCommonUser)
	customer := h.createUser("cust", common.RoleCommonUser)

	// Root creates two custom roles: ticket writer (auto-expands ticket.read) and user manager without user.quota.
	createTicketRole := h.call(root.Id, common.RoleRootUser, http.MethodPost, "/api/admin/roles", map[string]any{
		"name":        "一线工单组",
		"description": "仅处理工单",
		"permissions": []string{constant.PermTicketWrite},
	})
	require.True(t, createTicketRole.Success, createTicketRole.Message)
	ticketRoleID := int(createTicketRole.Data.(map[string]any)["id"].(float64))
	ticketPerms := createTicketRole.Data.(map[string]any)["permissions"].([]any)
	require.Contains(t, ticketPerms, constant.PermTicketRead)
	require.Contains(t, ticketPerms, constant.PermTicketWrite)

	createUserMgrRole := h.call(root.Id, common.RoleRootUser, http.MethodPost, "/api/admin/roles", map[string]any{
		"name":        "用户资料运维",
		"permissions": []string{constant.PermUserManage},
	})
	require.True(t, createUserMgrRole.Success, createUserMgrRole.Message)
	userMgrRoleID := int(createUserMgrRole.Data.(map[string]any)["id"].(float64))

	// Non-root cannot create roles or fetch role meta.
	require.False(t, h.call(staff.Id, common.RoleCommonUser, http.MethodGet, "/api/admin/roles/meta", nil).Success)
	require.False(t, h.call(staff.Id, common.RoleCommonUser, http.MethodPost, "/api/admin/roles", map[string]any{"name": "hack"}).Success)

	// Root assigns BOTH roles to staff (multi-role union) and ticketRole to otherStaff.
	assignResp := h.call(root.Id, common.RoleRootUser, http.MethodPut, fmt.Sprintf("/api/user/%d/admin-roles", staff.Id), map[string]any{
		"role_ids": []int{ticketRoleID, userMgrRoleID},
	})
	require.True(t, assignResp.Success, assignResp.Message)
	require.EqualValues(t, common.RoleAdminUser, assignResp.Data.(map[string]any)["role"])

	require.True(t, h.call(root.Id, common.RoleRootUser, http.MethodPut, fmt.Sprintf("/api/user/%d/admin-roles", otherStaff.Id), map[string]any{
		"role_ids": []int{ticketRoleID},
	}).Success)

	// Cannot delete a custom role while members are still assigned.
	delBusy := h.call(root.Id, common.RoleRootUser, http.MethodDelete, fmt.Sprintf("/api/admin/roles/%d", userMgrRoleID), nil)
	require.False(t, delBusy.Success)

	// /api/user/self returns merged admin_roles and admin_permissions.
	selfResp := h.call(staff.Id, common.RoleCommonUser, http.MethodGet, "/api/user/self", nil)
	require.True(t, selfResp.Success)
	selfData := selfResp.Data.(map[string]any)
	require.Equal(t, false, selfData["is_root"])
	require.Len(t, selfData["admin_roles"].([]any), 2)
	selfPerms := selfData["admin_permissions"].([]any)
	require.Contains(t, selfPerms, constant.PermTicketWrite)
	require.Contains(t, selfPerms, constant.PermUserManage)
	require.NotContains(t, selfPerms, constant.PermUserQuota)

	// Staff EVEN WITH OLD SESSION role=1 immediately gains access to authorized endpoints via live RBAC!
	require.True(t, h.call(staff.Id, common.RoleCommonUser, http.MethodGet, "/api/admin/ticket", nil).Success)
	require.True(t, h.call(staff.Id, common.RoleCommonUser, http.MethodGet, "/api/user/", nil).Success)
	require.True(t, h.call(staff.Id, common.RoleCommonUser, http.MethodGet, fmt.Sprintf("/api/user/search?admin_role_id=%d", userMgrRoleID), nil).Success)

	// Unauthorized domains are strictly rejected with 403!
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/admin/partner-apply"},
		{http.MethodGet, "/api/channel/"},
		{http.MethodGet, "/api/redemption/"},
		{http.MethodGet, "/api/data/"},
		{http.MethodGet, "/api/log/"},
		{http.MethodDelete, "/api/log/?target_timestamp=100"},
		{http.MethodGet, "/api/token/channels"},
		{http.MethodGet, "/api/option/"},
		{http.MethodGet, "/api/desktop-update/status"},
	} {
		denied := h.call(staff.Id, common.RoleAdminUser, tc.method, tc.path, nil)
		require.False(t, denied.Success, "%s %s must be denied", tc.method, tc.path)
	}

	// Unread ticket count prunes partner & desktop feedback counts when staff lacks those permissions.
	require.NoError(t, h.db.Create(&model.PartnerApplication{
		UserID: customer.Id, SiteName: "S", Contact: "wx", ContactType: "wechat", Status: model.PartnerApplicationPending,
	}).Error)
	unread := h.call(staff.Id, common.RoleAdminUser, http.MethodGet, "/api/admin/ticket/unread", nil)
	require.True(t, unread.Success)
	unreadData := unread.Data.(map[string]any)
	require.EqualValues(t, 0, unreadData["partner_pending_count"])
	require.EqualValues(t, 0, unreadData["desktop_feedback_pending_count"])

	// Field-level user.quota guard: staff with user.manage (no user.quota) can edit display_name,
	// CANNOT change customer's quota, CANNOT delete customer, CANNOT reset peer staff passkey.
	editNameOK := h.call(staff.Id, common.RoleAdminUser, http.MethodPut, "/api/user/", map[string]any{
		"id":           customer.Id,
		"username":     customer.Username,
		"display_name": "Updated Name",
		"group":        customer.Group,
		"role":         customer.Role,
		"quota":        customer.Quota,
	})
	require.True(t, editNameOK.Success, editNameOK.Message)

	editQuotaIgnored := h.call(staff.Id, common.RoleAdminUser, http.MethodPut, "/api/user/", map[string]any{
		"id":           customer.Id,
		"username":     customer.Username,
		"display_name": "Updated Again",
		"group":        customer.Group,
		"role":         customer.Role,
		"quota":        customer.Quota + 999999,
	})
	require.True(t, editQuotaIgnored.Success, editQuotaIgnored.Message)
	var afterEdit model.User
	require.NoError(t, h.db.First(&afterEdit, customer.Id).Error)
	require.Equal(t, customer.Quota, afterEdit.Quota, "quota must stay unchanged without user.quota")
	require.Equal(t, "Updated Again", afterEdit.DisplayName)

	// Stale form quota (user consumed after the form loaded) must not block a profile edit.
	require.NoError(t, h.db.Model(&model.User{}).Where("id = ?", customer.Id).Update("quota", customer.Quota-1234).Error)
	staleEdit := h.call(staff.Id, common.RoleAdminUser, http.MethodPut, "/api/user/", map[string]any{
		"id":           customer.Id,
		"username":     customer.Username,
		"display_name": "Stale Form",
		"group":        customer.Group,
		"role":         customer.Role,
		"quota":        customer.Quota,
	})
	require.True(t, staleEdit.Success, staleEdit.Message)
	require.NoError(t, h.db.First(&afterEdit, customer.Id).Error)
	require.Equal(t, customer.Quota-1234, afterEdit.Quota, "stale form quota must not overwrite consumption")

	// IP blacklist bulk actions still require user.delete / user.manage, not just user.risk.
	riskRoleResp := h.call(root.Id, common.RoleRootUser, http.MethodPost, "/api/admin/roles", map[string]any{
		"name":        "风控专员",
		"permissions": []string{constant.PermUserRisk},
	})
	require.True(t, riskRoleResp.Success, riskRoleResp.Message)
	riskOnly := h.createUser("riskonly", common.RoleCommonUser)
	require.True(t, h.call(root.Id, common.RoleRootUser, http.MethodPut, fmt.Sprintf("/api/user/%d/admin-roles", riskOnly.Id), map[string]any{
		"role_ids": []int{int(riskRoleResp.Data.(map[string]any)["id"].(float64))},
	}).Success)
	for _, action := range []string{"delete", "disable"} {
		blocked := h.call(riskOnly.Id, common.RoleAdminUser, http.MethodPost, "/api/user/ip-blacklist/1/users/manage", map[string]any{
			"action": action,
			"scope":  "all",
		})
		require.False(t, blocked.Success, "user.risk alone must not %s users via IP blacklist", action)
	}

	deleteDenied := h.call(staff.Id, common.RoleAdminUser, http.MethodPost, "/api/user/manage", map[string]any{
		"id":     customer.Id,
		"action": "delete",
	})
	require.False(t, deleteDenied.Success, "must reject delete without user.delete")

	require.NoError(t, h.db.Create(&model.PasskeyCredential{
		UserID: otherStaff.Id, CredentialID: "cred-peer-1", PublicKey: "pk",
	}).Error)
	resetPeerPasskey := h.call(staff.Id, common.RoleAdminUser, http.MethodDelete, fmt.Sprintf("/api/user/%d/reset_passkey", otherStaff.Id), nil)
	require.False(t, resetPeerPasskey.Success, "staff must not reset peer staff passkey")

	// Model permission & relay decoupling: without relay.admin_models, staff is treated as common user.
	require.Equal(t, common.RoleCommonUser, model.EffectiveModelPermissionRole(staff.Id, common.RoleAdminUser))
	require.Equal(t, common.RoleRootUser, model.EffectiveModelPermissionRole(root.Id, common.RoleRootUser))

	// Disabling userMgrRole immediately revokes /api/user/ access EVEN WITH STALE SESSION role=10!
	disabled := false
	disableRoleResp := h.call(root.Id, common.RoleRootUser, http.MethodPut, fmt.Sprintf("/api/admin/roles/%d", userMgrRoleID), map[string]any{
		"name":        "用户资料运维",
		"permissions": []string{constant.PermUserManage},
		"enabled":     disabled,
	})
	require.True(t, disableRoleResp.Success, disableRoleResp.Message)

	revokedUserList := h.call(staff.Id, common.RoleAdminUser, http.MethodGet, "/api/user/", nil)
	require.False(t, revokedUserList.Success, "disabled role must immediately revoke permission")
	require.Equal(t, http.StatusForbidden, revokedUserList.Code)
	// Ticket role is still enabled so ticket route still works.
	require.True(t, h.call(staff.Id, common.RoleAdminUser, http.MethodGet, "/api/admin/ticket", nil).Success)

	// Clearing all roles from staff immediately reverts role to common user and denies ticket route even with stale session role=10!
	clearResp := h.call(root.Id, common.RoleRootUser, http.MethodPut, fmt.Sprintf("/api/user/%d/admin-roles", staff.Id), map[string]any{
		"role_ids": []int{},
	})
	require.True(t, clearResp.Success)
	require.EqualValues(t, common.RoleCommonUser, clearResp.Data.(map[string]any)["role"])

	revokedTicket := h.call(staff.Id, common.RoleAdminUser, http.MethodGet, "/api/admin/ticket", nil)
	require.False(t, revokedTicket.Success, "cleared roles must immediately revoke access despite stale session")
	require.Equal(t, http.StatusForbidden, revokedTicket.Code)

	// Now userMgrRole has 0 members and can be deleted cleanly.
	delNowOK := h.call(root.Id, common.RoleRootUser, http.MethodDelete, fmt.Sprintf("/api/admin/roles/%d", userMgrRoleID), nil)
	require.True(t, delNowOK.Success, delNowOK.Message)

	// Root cannot have its roles modified.
	rootTargetDenied := h.call(root.Id, common.RoleRootUser, http.MethodPut, fmt.Sprintf("/api/user/%d/admin-roles", root.Id), map[string]any{
		"role_ids": []int{},
	})
	require.False(t, rootTargetDenied.Success)

	// Even a legacy_admin (full staff role) CANNOT access Root-only endpoints.
	var legacyRole model.AdminRole
	require.NoError(t, h.db.Where("code = ?", constant.AdminRoleCodeLegacyAdmin).First(&legacyRole).Error)
	require.True(t, h.call(root.Id, common.RoleRootUser, http.MethodPut, fmt.Sprintf("/api/user/%d/admin-roles", staff.Id), map[string]any{
		"role_ids": []int{legacyRole.Id},
	}).Success)
	require.False(t, h.call(staff.Id, common.RoleAdminUser, http.MethodGet, "/api/option/", nil).Success)
	require.False(t, h.call(staff.Id, common.RoleAdminUser, http.MethodGet, "/api/desktop-update/status", nil).Success)
	require.False(t, h.call(staff.Id, common.RoleAdminUser, http.MethodPut, fmt.Sprintf("/api/user/%d/admin-roles", customer.Id), map[string]any{"role_ids": []int{}}).Success)
}

func TestDesktopFeedbackToTicketRBACAndFlow(t *testing.T) {
	h := setupAdminRBACTest(t)
	require.NoError(t, model.MigrateAdminRBAC(h.db))

	root := h.createUser("root", common.RoleRootUser)
	customer := h.createUser("cust", common.RoleCommonUser)
	feedbackOnly := h.createUser("fbonly", common.RoleCommonUser)
	ticketOnly := h.createUser("tkonly", common.RoleCommonUser)
	support := h.createUser("support", common.RoleCommonUser)

	createRole := func(name string, perms []string) int {
		t.Helper()
		resp := h.call(root.Id, common.RoleRootUser, http.MethodPost, "/api/admin/roles", map[string]any{
			"name":        name,
			"permissions": perms,
		})
		require.True(t, resp.Success, resp.Message)
		return int(resp.Data.(map[string]any)["id"].(float64))
	}
	fbRoleID := createRole("仅客户端反馈", []string{constant.PermDesktopFeedbackManage})
	tkRoleID := createRole("仅工单处理", []string{constant.PermTicketWrite})
	supportRoleID := createRole("反馈与工单", []string{constant.PermDesktopFeedbackManage, constant.PermTicketWrite})

	assign := func(userID, roleID int) {
		t.Helper()
		resp := h.call(root.Id, common.RoleRootUser, http.MethodPut, fmt.Sprintf("/api/user/%d/admin-roles", userID), map[string]any{
			"role_ids": []int{roleID},
		})
		require.True(t, resp.Success, resp.Message)
	}
	assign(feedbackOnly.Id, fbRoleID)
	assign(ticketOnly.Id, tkRoleID)
	assign(support.Id, supportRoleID)

	// Customer submits desktop feedback.
	submitResp := h.call(customer.Id, common.RoleCommonUser, http.MethodPost, "/api/user/desktop-feedback", map[string]any{
		"reportId":    "d7149591-4139-4c52-a0a2-1fa4ae45958b",
		"description": "客户端模型列表空白",
		"appVersion":  "0.1.110",
		"platform":    "macos",
		"context":     map[string]any{"view": "models", "tool": "dsh"},
		"errors": []map[string]any{
			{"occurredAt": "2026-12-30T01:00:00Z", "source": "ipc", "message": "HTTP 502 from models endpoint"},
		},
	})
	require.True(t, submitResp.Success, submitResp.Message)
	feedbackID := int64(submitResp.Data.(map[string]any)["id"].(float64))

	// Fill customer's 5 open ticket slots and recent creation window so we prove
	// staff conversion bypasses user anti-spam caps.
	for i := 0; i < 5; i++ {
		require.NoError(t, h.db.Create(&model.Ticket{
			UserID: customer.Id, Subject: fmt.Sprintf("existing-%d", i), Category: model.TicketCategoryOther,
			Status: model.TicketStatusOpen, CreatedAt: 1, UpdatedAt: 1, LastMessageAt: 1, StatusUpdatedAt: 1,
		}).Error)
	}

	convertPath := fmt.Sprintf("/api/desktop-feedback/%d/ticket", feedbackID)
	// Ordinary user, feedback-only staff, and ticket-only staff are all denied.
	for _, tc := range []struct {
		name string
		uid  int
		role int
	}{
		{"customer", customer.Id, common.RoleCommonUser},
		{"feedbackOnly", feedbackOnly.Id, common.RoleAdminUser},
		{"ticketOnly", ticketOnly.Id, common.RoleAdminUser},
	} {
		denied := h.call(tc.uid, tc.role, http.MethodPost, convertPath, map[string]any{})
		require.False(t, denied.Success, "%s must be denied", tc.name)
		require.Equal(t, http.StatusForbidden, denied.Code, "%s must get 403", tc.name)
	}

	// Verify staff pending counts before conversion: 1 pending feedback, 5 open tickets.
	beforeCounts := h.call(support.Id, common.RoleAdminUser, http.MethodGet, "/api/admin/ticket/unread", nil)
	require.True(t, beforeCounts.Success)
	beforeMap := beforeCounts.Data.(map[string]any)
	require.EqualValues(t, 1, beforeMap["desktop_feedback_pending_count"])
	require.EqualValues(t, 5, beforeMap["pending_count"])

	// Support staff (with both desktop_feedback.manage and ticket.write) converts feedback in one click.
	convResp := h.call(support.Id, common.RoleAdminUser, http.MethodPost, convertPath, map[string]any{})
	require.True(t, convResp.Success, convResp.Message)
	convData := convResp.Data.(map[string]any)
	require.Equal(t, true, convData["created"])
	ticketID := int(convData["ticketId"].(float64))
	require.Greater(t, ticketID, 0)
	fbDetail := convData["feedback"].(map[string]any)
	require.EqualValues(t, ticketID, fbDetail["ticketId"])
	require.Equal(t, model.DesktopFeedbackInProgress, fbDetail["status"])

	// Second click is strictly idempotent.
	convAgain := h.call(support.Id, common.RoleAdminUser, http.MethodPost, convertPath, map[string]any{})
	require.True(t, convAgain.Success)
	require.Equal(t, false, convAgain.Data.(map[string]any)["created"])
	require.EqualValues(t, ticketID, convAgain.Data.(map[string]any)["ticketId"])

	// Counts update: pending feedback drops 1->0, pending ticket increases 5->6, staff unread stays 0.
	afterCounts := h.call(support.Id, common.RoleAdminUser, http.MethodGet, "/api/admin/ticket/unread", nil)
	require.True(t, afterCounts.Success)
	afterMap := afterCounts.Data.(map[string]any)
	require.EqualValues(t, 0, afterMap["desktop_feedback_pending_count"])
	require.EqualValues(t, 6, afterMap["pending_count"])
	require.EqualValues(t, 0, afterMap["count"])

	// Customer sees 1 unread ticket and can read/reply to it without seeing admin back-link fields.
	userUnread := h.call(customer.Id, common.RoleCommonUser, http.MethodGet, "/api/ticket/unread", nil)
	require.True(t, userUnread.Success)
	require.EqualValues(t, 1, userUnread.Data.(map[string]any)["count"])

	userTicketResp := h.call(customer.Id, common.RoleCommonUser, http.MethodGet, fmt.Sprintf("/api/ticket/%d", ticketID), nil)
	require.True(t, userTicketResp.Success)
	userTicketData := userTicketResp.Data.(map[string]any)
	_, hasBackLinkForUser := userTicketData["desktop_feedback_id"]
	require.False(t, hasBackLinkForUser)
	ticketObj := userTicketData["ticket"].(map[string]any)
	require.Equal(t, model.TicketStatusInProgress, ticketObj["status"])
	require.EqualValues(t, support.Id, ticketObj["assignee"])
	require.Contains(t, ticketObj["subject"].(string), fmt.Sprintf("[客户端反馈 #%d]", feedbackID))
	userMsgs := userTicketData["messages"].([]any)
	require.GreaterOrEqual(t, len(userMsgs), 1)
	require.Contains(t, userMsgs[0].(map[string]any)["body"].(string), "HTTP 502 from models endpoint")

	// Admin with desktop_feedback.manage gets desktop_feedback_id back-link; ticket-only admin does NOT.
	supportTicketResp := h.call(support.Id, common.RoleAdminUser, http.MethodGet, fmt.Sprintf("/api/admin/ticket/%d", ticketID), nil)
	require.True(t, supportTicketResp.Success)
	require.EqualValues(t, feedbackID, supportTicketResp.Data.(map[string]any)["desktop_feedback_id"])

	ticketOnlyResp := h.call(ticketOnly.Id, common.RoleAdminUser, http.MethodGet, fmt.Sprintf("/api/admin/ticket/%d", ticketID), nil)
	require.True(t, ticketOnlyResp.Success)
	_, hasBackLinkWithoutPerm := ticketOnlyResp.Data.(map[string]any)["desktop_feedback_id"]
	require.False(t, hasBackLinkWithoutPerm)

	// Closing the ticket does not silently change the feedback status.
	closeResp := h.call(support.Id, common.RoleAdminUser, http.MethodPut, fmt.Sprintf("/api/admin/ticket/%d/status", ticketID), map[string]any{
		"status": model.TicketStatusClosed,
	})
	require.True(t, closeResp.Success)
	fbAfterClose := h.call(support.Id, common.RoleAdminUser, http.MethodGet, fmt.Sprintf("/api/desktop-feedback/%d", feedbackID), nil)
	require.True(t, fbAfterClose.Success)
	require.Equal(t, model.DesktopFeedbackInProgress, fbAfterClose.Data.(map[string]any)["status"])
	require.EqualValues(t, ticketID, fbAfterClose.Data.(map[string]any)["ticketId"])
}
