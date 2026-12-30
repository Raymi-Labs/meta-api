package middleware

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

const (
	ContextKeyTurnstileVerified    = "turnstile_verified"
	ContextKeyOAuthStateMode       = "oauth_state_mode"
	ContextKeyOAuthStateBindUserID = "oauth_state_bind_user_id"

	OAuthStateModeAuth = "auth"
	OAuthStateModeBind = "bind"
)

var (
	turnstileVerifyURL  = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	turnstileHTTPClient = &http.Client{Timeout: 8 * time.Second}
)

type turnstileCheckResponse struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"`
	Hostname   string   `json:"hostname"`
}

func readTurnstileConfig() (bool, string) {
	common.OptionMapRWMutex.RLock()
	enabled := common.TurnstileCheckEnabled
	secretKey := strings.TrimSpace(common.TurnstileSecretKey)
	common.OptionMapRWMutex.RUnlock()
	return enabled, secretKey
}

func verifyTurnstileRequest(c *gin.Context) bool {
	enabled, secretKey := readTurnstileConfig()
	if !enabled {
		return true
	}
	if secretKey == "" {
		common.SysError("turnstile verification rejected: TurnstileCheckEnabled is true but TurnstileSecretKey is empty")
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Turnstile 配置不完整，请联系管理员",
		})
		c.Abort()
		return false
	}

	response := strings.TrimSpace(c.Query("turnstile"))
	if response == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Turnstile token 为空",
		})
		c.Abort()
		return false
	}

	form := url.Values{
		"secret":   {secretKey},
		"response": {response},
		"remoteip": {c.ClientIP()},
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, turnstileVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		common.SysError(fmt.Sprintf("turnstile verify request build failed: %v", err))
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Turnstile 校验服务暂时不可用，请稍后重试！",
		})
		c.Abort()
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rawRes, err := turnstileHTTPClient.Do(req)
	if err != nil {
		common.SysError(fmt.Sprintf("turnstile siteverify request failed: %v", err))
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Turnstile 校验服务暂时不可用，请稍后重试！",
		})
		c.Abort()
		return false
	}
	defer rawRes.Body.Close()

	if rawRes.StatusCode != http.StatusOK {
		common.SysError(fmt.Sprintf("turnstile siteverify unexpected status: %d", rawRes.StatusCode))
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Turnstile 校验服务暂时不可用，请稍后重试！",
		})
		c.Abort()
		return false
	}

	var res turnstileCheckResponse
	if err = common.DecodeJson(rawRes.Body, &res); err != nil {
		common.SysError(fmt.Sprintf("turnstile siteverify decode failed: %v", err))
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Turnstile 校验服务暂时不可用，请稍后重试！",
		})
		c.Abort()
		return false
	}
	if !res.Success {
		common.SysLog(fmt.Sprintf(
			"turnstile verification failed: ip=%s hostname=%s error_codes=%v",
			c.ClientIP(),
			res.Hostname,
			res.ErrorCodes,
		))
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Turnstile 校验失败，请刷新重试！",
		})
		c.Abort()
		return false
	}

	c.Set(ContextKeyTurnstileVerified, true)
	return true
}

func TurnstileCheck() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !verifyTurnstileRequest(c) {
			return
		}
		c.Next()
	}
}

func RegisterTurnstileCheck() gin.HandlerFunc {
	return TurnstileCheck()
}

// OAuthStateTurnstileCheck requires Turnstile for unauthenticated OAuth
// initiation (which may register a new user), while allowing authenticated
// users to initiate OAuth account binding from Personal Settings.
func OAuthStateTurnstileCheck() gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, hasSession := c.Get(sessions.DefaultKey); hasSession {
			session := sessions.Default(c)
			id, hasID := session.Get("id").(int)
			username, hasUsername := session.Get("username").(string)
			status, hasStatus := session.Get("status").(int)
			if hasID && id > 0 && hasUsername && strings.TrimSpace(username) != "" && hasStatus && status == common.UserStatusEnabled {
				c.Set(ContextKeyOAuthStateMode, OAuthStateModeBind)
				c.Set(ContextKeyOAuthStateBindUserID, id)
				c.Next()
				return
			}
		}

		if !verifyTurnstileRequest(c) {
			return
		}
		c.Set(ContextKeyOAuthStateMode, OAuthStateModeAuth)
		c.Next()
	}
}
