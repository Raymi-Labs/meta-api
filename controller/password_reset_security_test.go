package controller

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupPasswordResetSecurityTest(t *testing.T) {
	t.Helper()
	oldDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}))
	model.DB = db
	oldSender := passwordResetEmailSender
	oldAddress := system_setting.ServerAddress
	system_setting.ServerAddress = "https://meta-api.example"
	t.Cleanup(func() {
		model.DB = oldDB
		passwordResetEmailSender = oldSender
		system_setting.ServerAddress = oldAddress
	})
}

func passwordResetEmailRequest(email string) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/reset_password?email="+url.QueryEscape(email), nil)
	return c, w
}

func passwordResetSubmitRequest(email, token string) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body, _ := common.Marshal(PasswordResetRequest{Email: email, Token: token})
	c.Request = httptest.NewRequest(http.MethodPost, "/api/user/reset", strings.NewReader(string(body)))
	return c, w
}

func resetTokenFromMail(t *testing.T, content string) (string, string) {
	t.Helper()
	match := regexp.MustCompile(`href='([^']+)'`).FindStringSubmatch(content)
	require.Len(t, match, 2)
	parsed, err := url.Parse(match[1])
	require.NoError(t, err)
	return parsed.Query().Get("email"), parsed.Query().Get("token")
}

func TestPasswordResetUsesStoredAddressAndSingleUseToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupPasswordResetSecurityTest(t)
	hash, err := common.Password2Hash("old-password")
	require.NoError(t, err)
	require.NoError(t, model.DB.Create(&model.User{Id: 1, Username: "victim", Email: "Victim@Example.com", Password: hash, AffCode: "aff-victim"}).Error)

	var receiver, content string
	passwordResetEmailSender = func(_ string, gotReceiver string, gotContent string) error {
		receiver, content = gotReceiver, gotContent
		return nil
	}
	c, w := passwordResetEmailRequest(" VICTIM@example.COM ")
	SendPasswordResetEmail(c)
	require.Contains(t, w.Body.String(), `"success":true`)
	require.Equal(t, "Victim@Example.com", receiver)
	email, token := resetTokenFromMail(t, content)
	require.Equal(t, "victim@example.com", email)
	require.NotEmpty(t, token)

	c, w = passwordResetSubmitRequest("Victim@Example.com", token)
	ResetPassword(c)
	require.Contains(t, w.Body.String(), `"success":true`)
	var resetResponse struct {
		Data string `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resetResponse))
	var updated model.User
	require.NoError(t, model.DB.First(&updated, 1).Error)
	require.True(t, common.ValidatePasswordAndHash(resetResponse.Data, updated.Password))

	c, w = passwordResetSubmitRequest("victim@example.com", token)
	ResetPassword(c)
	require.Contains(t, w.Body.String(), `"success":false`)
}

func TestPasswordResetEmailResponseDoesNotRevealAccountOrDelivery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupPasswordResetSecurityTest(t)
	hash, err := common.Password2Hash("old-password")
	require.NoError(t, err)
	require.NoError(t, model.DB.Create(&model.User{Id: 1, Username: "victim", Email: "victim@example.com", Password: hash, AffCode: "aff-victim"}).Error)

	sendCount := 0
	passwordResetEmailSender = func(_ string, _ string, _ string) error {
		sendCount++
		return nil
	}
	for _, email := range []string{"missing@example.com", "víctim@example.com"} {
		c, w := passwordResetEmailRequest(email)
		SendPasswordResetEmail(c)
		require.Contains(t, w.Body.String(), `"success":true`)
	}
	require.Zero(t, sendCount)

	var failedContent string
	passwordResetEmailSender = func(_ string, _ string, content string) error {
		failedContent = content
		return errors.New("smtp unavailable")
	}
	c, w := passwordResetEmailRequest("victim@example.com")
	SendPasswordResetEmail(c)
	require.Contains(t, w.Body.String(), `"success":true`)
	email, token := resetTokenFromMail(t, failedContent)
	c, w = passwordResetSubmitRequest(email, token)
	ResetPassword(c)
	require.Contains(t, w.Body.String(), `"success":false`)
}

func TestPasswordResetDoesNotFoldGmailAliases(t *testing.T) {
	setupPasswordResetSecurityTest(t)
	oldRestriction := common.EmailAliasRestrictionEnabled
	common.EmailAliasRestrictionEnabled = true
	t.Cleanup(func() { common.EmailAliasRestrictionEnabled = oldRestriction })
	require.NoError(t, model.DB.Create(&model.User{Username: "existing", Email: "First.Last@gmail.com"}).Error)
	var recipients []string
	passwordResetEmailSender = func(_ string, to string, _ string) error {
		recipients = append(recipients, to)
		return nil
	}
	for _, email := range []string{"firstlast@gmail.com", "first.last@googlemail.com", "first.last+tag@gmail.com", "FIRST.LAST@gmail.com"} {
		c, w := passwordResetEmailRequest(email)
		SendPasswordResetEmail(c)
		require.Contains(t, w.Body.String(), `"success":true`)
	}
	require.Equal(t, []string{"First.Last@gmail.com"}, recipients)
	common.DeleteKey("first.last@gmail.com", common.PasswordResetPurpose)
}
