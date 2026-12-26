package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func contextHasAdminPermission(c *gin.Context, perm string) bool {
	if c == nil {
		return false
	}
	userID := c.GetInt("id")
	role := c.GetInt("role")
	if !model.HasAdminRBACTables() {
		return role >= common.RoleAdminUser
	}
	if role >= common.RoleRootUser {
		access, err := model.ResolveUserAdminAccess(userID, role)
		return err == nil && access != nil && access.IsActive && access.HasPermission(perm)
	}
	if raw, exists := c.Get(string(constant.ContextKeyAdminPermissions)); exists {
		if perms, ok := raw.(map[string]struct{}); ok {
			_, has := perms[perm]
			return has
		}
	}
	if userID <= 0 {
		return false
	}
	access, err := model.ResolveUserAdminAccess(userID, role)
	if err != nil || access == nil {
		return false
	}
	return access.HasPermission(perm)
}

func resolveUserLoginAdminPayload(user *model.User) (bool, []model.AdminRoleSummary, []string) {
	if user == nil || user.Id <= 0 {
		return false, []model.AdminRoleSummary{}, []string{}
	}
	access, err := model.ResolveUserAdminAccess(user.Id, user.Role)
	if err != nil || access == nil || !access.IsActive {
		return user.Role >= common.RoleRootUser, []model.AdminRoleSummary{}, []string{}
	}
	roles := access.Roles
	if roles == nil {
		roles = []model.AdminRoleSummary{}
	}
	perms := access.PermissionList
	if perms == nil {
		perms = []string{}
	}
	return access.IsRoot, roles, perms
}

type adminRoleUpsertRequest struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	Enabled     *bool    `json:"enabled"`
}

type setUserAdminRolesRequest struct {
	RoleIDs []int `json:"role_ids"`
}

func GetAdminRoleMeta(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"permissions": constant.GetAdminPermissionCatalog(),
			"templates":   constant.GetAdminRoleTemplates(),
		},
	})
}

func ListAdminRoles(c *gin.Context) {
	roles, err := model.ListAdminRoles()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    roles,
	})
}

func GetAdminRole(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "角色 ID 无效")
		return
	}
	role, err := model.GetAdminRoleByID(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    role,
	})
}

func CreateAdminRole(c *gin.Context) {
	var req adminRoleUpsertRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "参数格式错误")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	role, err := model.CreateAdminRole(req.Name, req.Code, req.Description, req.Permissions, enabled)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordLogWithAdminInfo(c.GetInt("id"), model.LogTypeSystem,
		"超级管理员新建后台角色「"+role.Name+"」",
		map[string]any{
			"admin_id":       c.GetInt("id"),
			"admin_username": c.GetString("username"),
			"role_id":        role.Id,
			"role_code":      role.Code,
			"permissions":    role.Permissions,
		},
	)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    role,
	})
}

func UpdateAdminRole(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "角色 ID 无效")
		return
	}
	var req adminRoleUpsertRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "参数格式错误")
		return
	}
	role, err := model.UpdateAdminRole(id, req.Name, req.Description, req.Permissions, req.Enabled)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordLogWithAdminInfo(c.GetInt("id"), model.LogTypeSystem,
		"超级管理员更新后台角色「"+role.Name+"」",
		map[string]any{
			"admin_id":       c.GetInt("id"),
			"admin_username": c.GetString("username"),
			"role_id":        role.Id,
			"role_code":      role.Code,
			"enabled":        role.Enabled,
			"permissions":    role.Permissions,
		},
	)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    role,
	})
}

func DeleteAdminRole(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "角色 ID 无效")
		return
	}
	existing, _ := model.GetAdminRoleByID(id)
	if err := model.DeleteAdminRole(id); err != nil {
		common.ApiError(c, err)
		return
	}
	roleName := strconv.Itoa(id)
	if existing != nil {
		roleName = existing.Name
	}
	model.RecordLogWithAdminInfo(c.GetInt("id"), model.LogTypeSystem,
		"超级管理员删除后台角色「"+roleName+"」",
		map[string]any{
			"admin_id":       c.GetInt("id"),
			"admin_username": c.GetString("username"),
			"role_id":        id,
		},
	)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

func ListAdminRoleMembers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "角色 ID 无效")
		return
	}
	members, err := model.ListAdminRoleMembers(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    members,
	})
}

func RemoveAdminRoleMember(c *gin.Context) {
	roleID, err := strconv.Atoi(c.Param("id"))
	if err != nil || roleID <= 0 {
		common.ApiErrorMsg(c, "角色 ID 无效")
		return
	}
	userID, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || userID <= 0 {
		common.ApiErrorMsg(c, "用户 ID 无效")
		return
	}
	if err := model.RemoveUserFromAdminRole(roleID, userID, c.GetInt("id"), c.GetString("username")); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

func SetUserAdminRoles(c *gin.Context) {
	userID, err := strconv.Atoi(c.Param("id"))
	if err != nil || userID <= 0 {
		common.ApiErrorMsg(c, "用户 ID 无效")
		return
	}
	var req setUserAdminRolesRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "参数格式错误")
		return
	}
	roles, newRole, err := model.SetUserAdminRoles(userID, req.RoleIDs, c.GetInt("id"), c.GetString("username"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"user_id":     userID,
			"role":        newRole,
			"admin_roles": roles,
		},
	})
}
