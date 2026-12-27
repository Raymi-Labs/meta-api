package middleware

import (
	"errors"
	"fmt"

	"gorm.io/gorm"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

func validUserInfo(username string, role int) bool {
	// check username is empty
	if strings.TrimSpace(username) == "" {
		return false
	}
	if !common.IsValidateRole(role) {
		return false
	}
	return true
}

func authenticateRequest(c *gin.Context, minRole int) bool {
	session := sessions.Default(c)
	username := session.Get("username")
	role := session.Get("role")
	id := session.Get("id")
	status := session.Get("status")
	useAccessToken := false
	if username == nil {
		// Check access token
		accessToken := c.Request.Header.Get("Authorization")
		if accessToken == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"message": "无权进行此操作，未登录且未提供 access token",
			})
			c.Abort()
			return false
		}
		user := model.ValidateAccessToken(accessToken)
		if user != nil && user.Username != "" {
			if !validUserInfo(user.Username, user.Role) {
				c.JSON(http.StatusOK, gin.H{
					"success": false,
					"message": "无权进行此操作，用户信息无效",
				})
				c.Abort()
				return false
			}
			// Token is valid
			username = user.Username
			role = user.Role
			id = user.Id
			status = user.Status
			useAccessToken = true
		} else {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "无权进行此操作，access token 无效",
			})
			c.Abort()
			return false
		}
	}
	// get header New-Api-User
	apiUserIdStr := c.Request.Header.Get("New-Api-User")
	if apiUserIdStr == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "无权进行此操作，未提供 New-Api-User",
		})
		c.Abort()
		return false
	}
	apiUserId, err := strconv.Atoi(apiUserIdStr)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "无权进行此操作，New-Api-User 格式错误",
		})
		c.Abort()
		return false
	}
	if id != apiUserId {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "无权进行此操作，New-Api-User 与登录用户不匹配",
		})
		c.Abort()
		return false
	}
	if status.(int) == common.UserStatusDisabled {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "用户已被封禁",
		})
		c.Abort()
		return false
	}
	if role.(int) < minRole {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无权进行此操作，权限不足",
		})
		c.Abort()
		return false
	}
	if !validUserInfo(username.(string), role.(int)) {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无权进行此操作，用户信息无效",
		})
		c.Abort()
		return false
	}
	// 防止不同newapi版本冲突，导致数据不通用
	c.Header("Auth-Version", "864b7076dbcd0a3c01b5520316720ebf")
	c.Set("username", username)
	c.Set("role", role)
	c.Set("id", id)
	c.Set("group", session.Get("group"))
	c.Set("user_group", session.Get("group"))
	c.Set("use_access_token", useAccessToken)
	common.SetContextKey(c, constant.ContextKeyUserRole, role.(int))
	return true
}

func authHelper(c *gin.Context, minRole int) {
	if authenticateRequest(c, minRole) {
		c.Next()
	}
}

func TryUserAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		session := sessions.Default(c)
		id := session.Get("id")
		if id != nil {
			c.Set("id", id)
		}
		c.Next()
	}
}

func UserAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		authHelper(c, common.RoleCommonUser)
	}
}

func AdminAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		authHelper(c, common.RoleAdminUser)
	}
}

func RootAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		if !authenticateRequest(c, common.RoleRootUser) {
			return
		}
		if model.HasAdminRBACTables() {
			access, ok := resolveAndApplyAdminAccess(c)
			if !ok {
				return
			}
			if !access.IsRoot {
				c.JSON(http.StatusForbidden, gin.H{
					"success": false,
					"message": "无权进行此操作，仅超级管理员可执行",
				})
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

func WssAuth(c *gin.Context) {

}

// TokenOrUserAuth allows either session-based user auth or API token auth.
// Used for endpoints that need to be accessible from both the dashboard and API clients.
func TokenOrUserAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		// Try session auth first (dashboard users)
		session := sessions.Default(c)
		if id := session.Get("id"); id != nil {
			if status, ok := session.Get("status").(int); ok && status == common.UserStatusEnabled {
				c.Set("id", id)
				if role, ok := session.Get("role").(int); ok {
					c.Set("role", role)
					common.SetContextKey(c, constant.ContextKeyUserRole, role)
				}
				c.Next()
				return
			}
		}
		// Fall back to token auth (API clients)
		TokenAuth()(c)
	}
}

// TokenAuthQuery 用于令牌查询类接口。
// 它沿用令牌可用性校验，但不会把 key 后缀解释成指定渠道参数。
func TokenAuthQuery() func(c *gin.Context) {
	return func(c *gin.Context) {
		raw := c.Request.Header.Get("Authorization")
		if raw == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"message": "未提供 Authorization 请求头",
			})
			c.Abort()
			return
		}
		key, _ := common.ParseTokenKey(raw)
		if key == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"message": "无效的令牌",
			})
			c.Abort()
			return
		}

		token, err := model.ValidateUserToken(key)
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusUnauthorized, err.Error())
			return
		}

		userCache, err := model.GetUserCache(token.UserId)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			abortWithOpenAiMessage(c, http.StatusUnauthorized, "无效的令牌")
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": err.Error(),
			})
			c.Abort()
			return
		}
		if userCache.Status != common.UserStatusEnabled {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "用户已被封禁",
			})
			c.Abort()
			return
		}

		userCache.WriteContext(c)
		enterprise, err := ResolveEnterpriseToken(token)
		if err != nil {
			abortEnterpriseToken(c, err)
			return
		}
		if enterprise != nil {
			enterprise.WriteContext(c)
		}
		if err := SetupContextForToken(c, token); err != nil {
			return
		}
		if enterprise != nil {
			enterprise.ApplyModelPolicy(c)
		}
		c.Next()
	}
}

// TokenAuthReadOnly 保留兼容入口，行为与 TokenAuthQuery 一致。
func TokenAuthReadOnly() func(c *gin.Context) {
	return TokenAuthQuery()
}

func TokenAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		// 先检测是否为ws
		if c.Request.Header.Get("Sec-WebSocket-Protocol") != "" {
			// Sec-WebSocket-Protocol: realtime, openai-insecure-api-key.sk-xxx, openai-beta.realtime-v1
			// read sk from Sec-WebSocket-Protocol
			key := c.Request.Header.Get("Sec-WebSocket-Protocol")
			parts := strings.Split(key, ",")
			for _, part := range parts {
				part = strings.TrimSpace(part)
				if strings.HasPrefix(part, "openai-insecure-api-key") {
					key = strings.TrimPrefix(part, "openai-insecure-api-key.")
					break
				}
			}
			c.Request.Header.Set("Authorization", "Bearer "+key)
		}
		// 检查path包含/v1/messages 或 /v1/models
		if strings.Contains(c.Request.URL.Path, "/v1/messages") || strings.Contains(c.Request.URL.Path, "/v1/models") {
			anthropicKey := c.Request.Header.Get("x-api-key")
			if anthropicKey != "" {
				c.Request.Header.Set("Authorization", "Bearer "+anthropicKey)
			}
		}
		// gemini api 从query中获取key
		if strings.HasPrefix(c.Request.URL.Path, "/v1beta/models") ||
			strings.HasPrefix(c.Request.URL.Path, "/v1beta/openai/models") ||
			strings.HasPrefix(c.Request.URL.Path, "/v1/models/") {
			skKey := c.Query("key")
			if skKey != "" {
				c.Request.Header.Set("Authorization", "Bearer "+skKey)
			}
			// 从x-goog-api-key header中获取key
			xGoogKey := c.Request.Header.Get("x-goog-api-key")
			if xGoogKey != "" {
				c.Request.Header.Set("Authorization", "Bearer "+xGoogKey)
			}
		}
		key := c.Request.Header.Get("Authorization")
		parts := make([]string, 0)
		if key == "" || key == "midjourney-proxy" {
			key = c.Request.Header.Get("mj-api-secret")
			key, parts = common.ParseTokenKey(key)
		} else {
			key, parts = common.ParseTokenKey(key)
		}
		token, err := model.ValidateUserToken(key)
		if token != nil {
			c.Set("token_id", token.Id)
			c.Set("token_name", token.Name)
			id := c.GetInt("id")
			if id == 0 {
				c.Set("id", token.UserId)
			}
		}
		if err != nil {
			if token != nil && token.Status == common.TokenStatusDisabled {
				service.MarkDisabledTokenAuthRejection(c)
			}
			if len(parts) > 1 {
				c.Set("quota_notice_specific_channel", parts[1])
			}
			service.MarkQuotaNoticeAuthRejection(c, token, err)
			abortWithOpenAiMessage(c, http.StatusUnauthorized, err.Error())
			return
		}

		allowIps := token.GetIpLimits()
		if len(allowIps) > 0 {
			clientIp := c.ClientIP()
			logger.LogDebug(c, "Token has IP restrictions, checking client IP %s", clientIp)
			ip := net.ParseIP(clientIp)
			if ip == nil {
				abortWithOpenAiMessage(c, http.StatusForbidden, "无法解析客户端 IP 地址")
				return
			}
			if common.IsIpInCIDRList(ip, allowIps) == false {
				abortWithOpenAiMessage(c, http.StatusForbidden, "您的 IP 不在令牌允许访问的列表中", types.ErrorCodeAccessDenied)
				return
			}
			logger.LogDebug(c, "Client IP %s passed the token IP restrictions check", clientIp)
		}

		userCache, err := model.GetUserCache(token.UserId)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			abortWithOpenAiMessage(c, http.StatusUnauthorized, "无效的令牌")
			return
		}
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusInternalServerError, err.Error())
			return
		}
		userEnabled := userCache.Status == common.UserStatusEnabled
		if !userEnabled {
			abortWithOpenAiMessage(c, http.StatusForbidden, "用户已被封禁")
			return
		}

		userCache.WriteContext(c)

		userGroup := userCache.Group
		// 企业令牌与个人令牌使用相同API入口；先确认成员关系与企业状态。
		// 通过后只切换价格身份与付款方；个人授权组继续决定渠道范围。
		enterprise, err := ResolveEnterpriseToken(token)
		if err != nil {
			abortEnterpriseToken(c, err)
			return
		}
		if enterprise != nil {
			enterprise.WriteContext(c)
		}
		tokenGroup := service.ResolveTokenGroup(userGroup, token.Group)
		if tokenGroup != "" && token.RoutingConfig == "" {
			// check common.UserUsableGroups[userGroup]
			if _, ok := service.GetUserUsableGroups(userGroup)[tokenGroup]; !ok {
				abortWithOpenAiMessage(c, http.StatusForbidden, fmt.Sprintf("无权访问 %s 分组", tokenGroup))
				return
			}
			// check group in common.GroupRatio
			if !ratio_setting.ContainsGroupRatio(tokenGroup) {
				if tokenGroup != "auto" {
					abortWithOpenAiMessage(c, http.StatusForbidden, fmt.Sprintf("分组 %s 已被弃用", tokenGroup))
					return
				}
			}
			userGroup = tokenGroup
		}
		common.SetContextKey(c, constant.ContextKeyUsingGroup, userGroup)

		err = SetupContextForToken(c, token, parts...)
		if err != nil {
			return
		}
		if enterprise != nil {
			enterprise.ApplyModelPolicy(c)
		}
		service.MarkTokenQuotaIdentity(c, token)
		c.Next()
	}
}

func SetupContextForToken(c *gin.Context, token *model.Token, parts ...string) error {
	if token == nil {
		return fmt.Errorf("token is nil")
	}
	if _, err := model.ParseTokenRoutingConfig(token.RoutingConfig); err != nil {
		abortWithOpenAiMessage(c, http.StatusForbidden, err.Error())
		return err
	}
	common.SetContextKey(c, constant.ContextKeyTokenRoutingConfig, token.RoutingConfig)
	c.Set("id", token.UserId)
	c.Set("token_id", token.Id)
	c.Set("token_key", token.Key)
	c.Set("token_name", token.Name)
	c.Set("token_unlimited_quota", token.UnlimitedQuota)
	if !token.UnlimitedQuota {
		c.Set("token_quota", token.RemainQuota)
	}
	common.SetContextKey(c, constant.ContextKeyTokenPackageEnabled, token.PackageEnabled)
	common.SetContextKey(c, constant.ContextKeyTokenBillingMode, token.BillingMode)
	common.SetContextKey(c, constant.ContextKeyTokenSourceType, token.SourceType)
	common.SetContextKey(c, constant.ContextKeyTokenMaxConcurrency, token.MaxConcurrency)
	common.SetContextKey(c, constant.ContextKeyTokenWindowRequestLimit, token.WindowRequestLimit)
	common.SetContextKey(c, constant.ContextKeyTokenWindowSeconds, token.WindowSeconds)
	if token.ModelLimitsEnabled {
		c.Set("token_model_limit_enabled", true)
		c.Set("token_model_limit", token.GetModelLimitsMap())
	} else {
		c.Set("token_model_limit_enabled", false)
	}
	ownOnly := false
	if token.ChannelLimitsEnabled || len(parts) > 1 {
		var err error
		ownOnly, err = model.TokenChannelOwnOnly(token.UserId)
		if err != nil || (len(parts) > 1 && !model.HasAdminRBACTables() && !model.UserHasAdminPermission(token.UserId, constant.PermRelaySpecifyChannel)) {
			c.Header("specific_channel_version", "701e3ae1dc3f7975556d354e0675168d004891c8")
			abortWithOpenAiMessage(c, http.StatusForbidden, "无权指定渠道")
			return errors.New("无权指定渠道")
		}
	}
	if token.ChannelLimitsEnabled {
		limitMap := token.GetChannelLimitsMap()
		if ownOnly {
			var err error
			limitMap, err = model.OwnedChannelIDs(token.GetChannelLimitIDs(), token.UserId)
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusInternalServerError, "渠道权限校验失败")
				return err
			}
		}
		// Some routing paths treat an empty list as unbounded. Stop here
		// when the final allowed channel was transferred or deleted.
		if len(limitMap) == 0 {
			abortWithOpenAiMessage(c, http.StatusForbidden, "令牌没有可用的指定渠道")
			return model.ErrChannelScope
		}
		common.SetContextKey(c, constant.ContextKeyTokenChannelLimitEnabled, true)
		common.SetContextKey(c, constant.ContextKeyTokenChannelLimit, limitMap)
	} else {
		common.SetContextKey(c, constant.ContextKeyTokenChannelLimitEnabled, false)
	}
	// Keep the effective inherited group consistent for relay retries and rate limits.
	common.SetContextKey(c, constant.ContextKeyTokenGroup, service.ResolveTokenGroup(common.GetContextKeyString(c, constant.ContextKeyUserGroup), token.Group))
	common.SetContextKey(c, constant.ContextKeyTokenCrossGroupRetry, token.CrossGroupRetry)
	common.SetContextKey(c, constant.ContextKeyTokenAutoGroupFallback, token.AllowsGroupFallback())
	if len(parts) > 1 {
		if ownOnly {
			chID, parseErr := strconv.Atoi(parts[1])
			if parseErr != nil || !model.IsChannelOwnedByUser(chID, token.UserId) {
				abortWithOpenAiMessage(c, http.StatusForbidden, model.ErrChannelScope.Error())
				return model.ErrChannelScope
			}
		}
		c.Set("specific_channel_id", parts[1])
	}
	return nil
}
