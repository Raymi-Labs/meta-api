package middleware

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func resolveAndApplyAdminAccess(c *gin.Context) (*model.ResolvedAdminAccess, bool) {
	userID := c.GetInt("id")
	sessionRole := c.GetInt("role")
	access, err := model.ResolveUserAdminAccess(userID, sessionRole)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "权限校验失败，请稍后重试",
		})
		c.Abort()
		return nil, false
	}
	if access == nil || !access.IsActive {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "账号已被封禁或状态已变更，请重新登录",
		})
		c.Abort()
		return nil, false
	}
	c.Set("role", access.LiveRole)
	common.SetContextKey(c, constant.ContextKeyUserRole, access.LiveRole)
	common.SetContextKey(c, constant.ContextKeyAdminPermissions, access.Permissions)
	common.SetContextKey(c, constant.ContextKeyAdminRoles, access.Roles)
	return access, true
}

// RequireAdminPermission authenticates the user and enforces that they are Root
// or hold at least one of the listed admin permissions.
func RequireAdminPermission(perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !authenticateRequest(c, common.RoleCommonUser) {
			return
		}
		access, ok := resolveAndApplyAdminAccess(c)
		if !ok {
			return
		}
		if len(perms) == 0 {
			if !access.HasAnyAdminAccess() {
				c.JSON(http.StatusForbidden, gin.H{
					"success": false,
					"message": "无权进行此操作，权限不足",
				})
				c.Abort()
				return
			}
		} else if !access.HasAnyPermission(perms...) {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "无权进行此操作，权限不足",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

// RequireAnyAdminAccess requires Root or any active admin role granting at least one permission.
func RequireAnyAdminAccess() gin.HandlerFunc {
	return RequireAdminPermission()
}

// ContextHasAdminPermission inspects permissions populated by RequireAdminPermission,
// falling back to live resolution if the route only ran UserAuth.
func ContextHasAdminPermission(c *gin.Context, perm string) bool {
	if c == nil {
		return false
	}
	if !model.HasAdminRBACTables() {
		return c.GetInt("role") >= common.RoleAdminUser
	}
	if c.GetInt("role") >= common.RoleRootUser {
		access, err := model.ResolveUserAdminAccess(c.GetInt("id"), c.GetInt("role"))
		return err == nil && access != nil && access.IsActive && access.HasPermission(perm)
	}
	if raw, exists := c.Get(string(constant.ContextKeyAdminPermissions)); exists {
		if perms, ok := raw.(map[string]struct{}); ok {
			_, has := perms[perm]
			return has
		}
	}
	userID := c.GetInt("id")
	if userID <= 0 {
		return false
	}
	access, err := model.ResolveUserAdminAccess(userID, c.GetInt("role"))
	if err != nil || access == nil {
		return false
	}
	return access.HasPermission(perm)
}
