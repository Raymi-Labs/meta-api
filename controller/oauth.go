package controller

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// providerParams returns map with Provider key for i18n templates
func providerParams(name string) map[string]any {
	return map[string]any{"Provider": name}
}

// GenerateOAuthCode generates a state code for OAuth CSRF protection
func GenerateOAuthCode(c *gin.Context) {
	session := sessions.Default(c)
	bindUserID := c.GetInt(middleware.ContextKeyOAuthStateBindUserID)
	bind := c.GetString(middleware.ContextKeyOAuthStateMode) == middleware.OAuthStateModeBind
	state := issueOAuthState(c.Request.Context(), !bind && c.GetBool(middleware.ContextKeyTurnstileVerified))
	if state == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "Turnstile 校验服务暂时不可用，请稍后重试！"})
		return
	}
	if bind {
		session.Delete("aff")
		session.Set("oauth_state_mode", middleware.OAuthStateModeBind)
		session.Set("oauth_state_bind_user_id", bindUserID)
	} else {
		affCode := strings.TrimSpace(c.Query("aff"))
		if affCode != "" {
			session.Set("aff", affCode)
		} else {
			session.Delete("aff")
		}
		session.Set("oauth_state_mode", middleware.OAuthStateModeAuth)
		session.Delete("oauth_state_bind_user_id")
	}

	session.Set("oauth_state", state)
	err := session.Save()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    state,
	})
}

// HandleOAuth handles OAuth callback for all standard OAuth providers
func HandleOAuth(c *gin.Context) {
	providerName := c.Param("provider")
	provider := oauth.GetProvider(providerName)
	if provider == nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": i18n.T(c, i18n.MsgOAuthUnknownProvider),
		})
		return
	}

	session := sessions.Default(c)

	// 1. Validate state (CSRF protection)
	state := c.Query("state")
	savedState, hasSavedState := session.Get("oauth_state").(string)
	if state == "" || !hasSavedState || savedState == "" || subtle.ConstantTimeCompare([]byte(state), []byte(savedState)) != 1 {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": i18n.T(c, i18n.MsgOAuthStateInvalid),
		})
		return
	}

	// A login started in another tab must never turn an anonymous state
	// into permission to bind the provider to the newly logged-in account.
	mode, _ := session.Get("oauth_state_mode").(string)
	if session.Get("username") != nil {
		bindUserID, _ := session.Get("oauth_state_bind_user_id").(int)
		currentID, _ := session.Get("id").(int)
		status, _ := session.Get("status").(int)
		if mode != middleware.OAuthStateModeBind || bindUserID <= 0 || currentID != bindUserID || status != common.UserStatusEnabled {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": i18n.T(c, i18n.MsgOAuthStateInvalid),
			})
			return
		}
		session.Delete("oauth_state")
		session.Delete("oauth_state_mode")
		session.Delete("oauth_state_bind_user_id")
		_ = session.Save()
		handleOAuthBind(c, provider)
		return
	}

	// 2b. Anonymous OAuth login/registration must never reuse a bind-only state
	// and must atomically consume a single-use Turnstile proof when Turnstile is enabled.
	if mode == middleware.OAuthStateModeBind {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": i18n.T(c, i18n.MsgOAuthStateInvalid),
		})
		return
	}

	common.OptionMapRWMutex.RLock()
	turnstileEnabled := common.TurnstileCheckEnabled
	common.OptionMapRWMutex.RUnlock()
	if turnstileEnabled {
		if !consumeOAuthTurnstileState(c.Request.Context(), state) {
			session.Delete("oauth_state")
			session.Delete("oauth_state_mode")
			session.Delete("oauth_state_bind_user_id")
			_ = session.Save()
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "Turnstile 校验失败，请刷新重试！",
			})
			return
		}
	}

	// 3. Check if provider is enabled
	if !provider.IsEnabled() {
		common.ApiErrorI18n(c, i18n.MsgOAuthNotEnabled, providerParams(provider.GetName()))
		return
	}

	// 4. Handle error from provider
	errorCode := c.Query("error")
	if errorCode != "" {
		errorDescription := c.Query("error_description")
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": errorDescription,
		})
		return
	}

	// 5. Exchange code for token
	code := c.Query("code")
	token, err := provider.ExchangeToken(c.Request.Context(), code, c)
	if err != nil {
		handleOAuthError(c, err)
		return
	}

	// 6. Get user info
	oauthUser, err := provider.GetUserInfo(c.Request.Context(), token)
	if err != nil {
		handleOAuthError(c, err)
		return
	}

	// 7. Find or create user
	user, err := findOrCreateOAuthUser(c, provider, oauthUser, session)
	if err != nil {
		switch err.(type) {
		case *OAuthUserDeletedError:
			common.ApiErrorI18n(c, i18n.MsgOAuthUserDeleted)
		case *OAuthRegistrationDisabledError:
			common.ApiErrorI18n(c, i18n.MsgUserRegisterDisabled)
		case *OAuthLegacyBindingNotConfirmedError:
			common.ApiErrorI18n(c, i18n.MsgOAuthLegacyBindingNotConfirmed)
		case *oauth.OAuthError:
			handleOAuthError(c, err)
		default:
			common.ApiError(c, err)
		}
		return
	}

	// 8. Check user status
	if user.Status != common.UserStatusEnabled {
		setupAppealSession(user, c)
		return
	}

	// 9. Setup login
	session.Delete("aff")
	session.Delete("oauth_state")
	session.Delete("oauth_state_mode")
	session.Delete("oauth_state_bind_user_id")
	setupLogin(user, c)
}

// handleOAuthBind handles binding OAuth account to existing user
func handleOAuthBind(c *gin.Context, provider oauth.Provider) {
	if !provider.IsEnabled() {
		common.ApiErrorI18n(c, i18n.MsgOAuthNotEnabled, providerParams(provider.GetName()))
		return
	}

	// Exchange code for token
	code := c.Query("code")
	token, err := provider.ExchangeToken(c.Request.Context(), code, c)
	if err != nil {
		handleOAuthError(c, err)
		return
	}

	// Get user info
	oauthUser, err := provider.GetUserInfo(c.Request.Context(), token)
	if err != nil {
		handleOAuthError(c, err)
		return
	}

	// Only the immutable provider ID identifies the account. A recycled login
	// name must not block an authenticated user's explicit rebind.
	if provider.IsUserIDTaken(oauthUser.ProviderUserID) {
		common.ApiErrorI18n(c, i18n.MsgOAuthAlreadyBound, providerParams(provider.GetName()))
		return
	}

	// Get current user from session
	session := sessions.Default(c)
	id := session.Get("id")
	user := model.User{Id: id.(int)}
	err = user.FillUserById()
	if err != nil {
		common.ApiError(c, err)
		return
	}

	// Handle binding based on provider type
	if genericProvider, ok := provider.(*oauth.GenericOAuthProvider); ok {
		// Custom provider: use user_oauth_bindings table
		err = model.UpdateUserOAuthBinding(user.Id, genericProvider.GetProviderId(), oauthUser.ProviderUserID)
		if err != nil {
			common.ApiError(c, err)
			return
		}
	} else {
		// Built-in provider: update user record directly
		provider.SetProviderUserID(&user, oauthUser.ProviderUserID)
		err = user.Update(false)
		if err != nil {
			common.ApiError(c, err)
			return
		}
	}

	common.ApiSuccessI18n(c, i18n.MsgOAuthBindSuccess, nil)
}

// findOrCreateOAuthUser finds existing user or creates new user
func findOrCreateOAuthUser(c *gin.Context, provider oauth.Provider, oauthUser *oauth.OAuthUser, session sessions.Session) (*model.User, error) {
	user := &model.User{}

	// Check if user already exists with new ID
	if provider.IsUserIDTaken(oauthUser.ProviderUserID) {
		err := provider.FillUserByProviderID(user, oauthUser.ProviderUserID)
		if err != nil {
			return nil, err
		}
		// Check if user has been deleted
		if user.Id == 0 {
			return nil, &OAuthUserDeletedError{}
		}
		return user, nil
	}

	// A GitHub login name is mutable and can belong to a different person.
	// This session-based branch has no atomic second-factor migration flow:
	// require an existing login before explicitly rebinding in account settings.
	if _, github := provider.(*oauth.GitHubProvider); github {
		legacyID, _ := oauthUser.Extra["legacy_id"].(string)
		if strings.ContainsFunc(legacyID, func(r rune) bool { return r < '0' || r > '9' }) && provider.IsUserIDTaken(legacyID) {
			return nil, &OAuthLegacyBindingNotConfirmedError{}
		}
	}

	// User doesn't exist, create new user if registration is enabled
	if !common.RegisterEnabled {
		return nil, &OAuthRegistrationDisabledError{}
	}

	// Only new Gmail registrations participate. Existing users authenticate
	// by provider ID above, never by a matching email from another provider.
	email := oauthUser.Email
	if common.RestrictGmailAliases(email) {
		email = common.NormalizeEmailAddress(email)
		if common.ValidateEmailAddress(email) != nil {
			return nil, oauth.NewOAuthError(i18n.MsgSettingEmailInvalid, nil)
		}
		if common.EmailHasPlusAlias(email) {
			return nil, oauth.NewOAuthError(i18n.MsgUserEmailAliasRestricted, nil)
		}
		unlock := lockCanonicalEmail(email)
		defer unlock()
		taken, err := model.IsRegistrationEmailTaken(email)
		if err != nil {
			common.SysError("OAuth email lookup failed: " + err.Error())
			return nil, oauth.NewOAuthError(i18n.MsgDatabaseError, nil)
		}
		if taken {
			return nil, oauth.NewOAuthError(i18n.MsgOAuthEmailConflict, nil)
		}
	}

	if err := enforceUserRegisterRisk(c, &model.User{Email: email}); err != nil {
		if errors.Is(err, errRegisterRiskBlocked) {
			return nil, err
		}
		common.SysLog(fmt.Sprintf("OAuth enforceUserRegisterRisk error: %v", err))
		return nil, oauth.NewOAuthError(i18n.MsgDatabaseError, nil)
	}

	// Set up new user
	user.Username = provider.GetProviderPrefix() + strconv.Itoa(model.GetMaxUserId()+1)

	if oauthUser.Username != "" {
		if exists, err := model.CheckUserExistOrDeleted(oauthUser.Username, ""); err == nil && !exists {
			// 防止索引退化
			if len(oauthUser.Username) <= model.UserNameMaxLength {
				user.Username = oauthUser.Username
			}
		}
	}

	if oauthUser.DisplayName != "" {
		user.DisplayName = oauthUser.DisplayName
	} else if oauthUser.Username != "" {
		user.DisplayName = oauthUser.Username
	} else {
		user.DisplayName = provider.GetName() + " User"
	}
	user.Email = email
	user.Role = common.RoleCommonUser
	user.Status = common.UserStatusEnabled
	applyUserRegisterAudit(c, user, oauthRegisterSource(provider))

	// Handle affiliate code
	affCode := session.Get("aff")
	inviterId := 0
	if affCode != nil {
		if affCodeStr, ok := affCode.(string); ok {
			inviterId = resolveInviterIDByAffCode(affCodeStr)
		}
	}

	// Use transaction to ensure user creation and OAuth binding are atomic
	if genericProvider, ok := provider.(*oauth.GenericOAuthProvider); ok {
		// Custom provider: create user and binding in a transaction
		err := model.DB.Transaction(func(tx *gorm.DB) error {
			// Create user
			if err := user.InsertWithTx(tx, inviterId); err != nil {
				return err
			}

			// Create OAuth binding
			binding := &model.UserOAuthBinding{
				UserId:         user.Id,
				ProviderId:     genericProvider.GetProviderId(),
				ProviderUserId: oauthUser.ProviderUserID,
			}
			if err := model.CreateUserOAuthBindingWithTx(tx, binding); err != nil {
				return err
			}

			return nil
		})
		if err != nil {
			return nil, err
		}

		// Perform post-transaction tasks (logs, sidebar config, inviter rewards)
		user.FinalizeOAuthUserCreation(inviterId)
	} else {
		// Built-in provider: create user and update provider ID in a transaction
		err := model.DB.Transaction(func(tx *gorm.DB) error {
			// Create user
			if err := user.InsertWithTx(tx, inviterId); err != nil {
				return err
			}

			// Set the provider user ID on the user model and update
			provider.SetProviderUserID(user, oauthUser.ProviderUserID)
			if err := tx.Model(user).Updates(map[string]interface{}{
				"github_id":   user.GitHubId,
				"discord_id":  user.DiscordId,
				"oidc_id":     user.OidcId,
				"linux_do_id": user.LinuxDOId,
				"wechat_id":   user.WeChatId,
				"telegram_id": user.TelegramId,
			}).Error; err != nil {
				return err
			}

			return nil
		})
		if err != nil {
			return nil, err
		}

		// Perform post-transaction tasks
		user.FinalizeOAuthUserCreation(inviterId)
	}

	return user, nil
}

// Error types for OAuth
type OAuthUserDeletedError struct{}

func (e *OAuthUserDeletedError) Error() string {
	return "user has been deleted"
}

type OAuthRegistrationDisabledError struct{}

type OAuthLegacyBindingNotConfirmedError struct{}

func (e *OAuthLegacyBindingNotConfirmedError) Error() string {
	return "legacy GitHub binding requires an authenticated rebind"
}

func (e *OAuthRegistrationDisabledError) Error() string {
	return "registration is disabled"
}

// handleOAuthError handles OAuth errors and returns translated message
func handleOAuthError(c *gin.Context, err error) {
	switch e := err.(type) {
	case *oauth.OAuthError:
		if e.Params != nil {
			common.ApiErrorI18n(c, e.MsgKey, e.Params)
		} else {
			common.ApiErrorI18n(c, e.MsgKey)
		}
	case *oauth.AccessDeniedError:
		common.ApiErrorMsg(c, e.Message)
	case *oauth.TrustLevelError:
		common.ApiErrorI18n(c, i18n.MsgOAuthTrustLevelLow)
	default:
		common.ApiError(c, err)
	}
}
