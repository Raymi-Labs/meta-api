package controller

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupEmailAliasFlowTest(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Log{}))

	oldDB := model.DB
	oldLogDB := model.LOG_DB
	oldUsingSQLite := common.UsingSQLite
	oldUsingMySQL := common.UsingMySQL
	oldUsingPostgreSQL := common.UsingPostgreSQL
	oldRedisEnabled := common.RedisEnabled
	oldRegisterEnabled := common.RegisterEnabled
	oldPasswordRegisterEnabled := common.PasswordRegisterEnabled
	oldEmailVerificationEnabled := common.EmailVerificationEnabled
	oldEmailDomainRestrictionEnabled := common.EmailDomainRestrictionEnabled
	oldEmailAliasRestrictionEnabled := common.EmailAliasRestrictionEnabled
	oldEmailDomainWhitelist := append([]string(nil), common.EmailDomainWhitelist...)
	oldVerificationSender := emailVerificationSender
	oldQuotaForNewUser := common.QuotaForNewUser

	model.DB = db
	model.LOG_DB = db
	common.UsingSQLite = true
	common.UsingMySQL = false
	common.UsingPostgreSQL = false
	common.RedisEnabled = false
	common.RegisterEnabled = true
	common.PasswordRegisterEnabled = true
	common.EmailVerificationEnabled = true
	common.EmailDomainRestrictionEnabled = true
	common.EmailAliasRestrictionEnabled = true
	common.EmailDomainWhitelist = []string{"gmail.com", "googlemail.com", "outlook.com"}
	common.QuotaForNewUser = 0
	emailVerificationSender = func(_, _, _ string) error {
		t.Fatal("unexpected email delivery")
		return nil
	}

	t.Cleanup(func() {
		model.DB = oldDB
		model.LOG_DB = oldLogDB
		common.UsingSQLite = oldUsingSQLite
		common.UsingMySQL = oldUsingMySQL
		common.UsingPostgreSQL = oldUsingPostgreSQL
		common.RedisEnabled = oldRedisEnabled
		common.RegisterEnabled = oldRegisterEnabled
		common.PasswordRegisterEnabled = oldPasswordRegisterEnabled
		common.EmailVerificationEnabled = oldEmailVerificationEnabled
		common.EmailDomainRestrictionEnabled = oldEmailDomainRestrictionEnabled
		common.EmailAliasRestrictionEnabled = oldEmailAliasRestrictionEnabled
		common.EmailDomainWhitelist = oldEmailDomainWhitelist
		emailVerificationSender = oldVerificationSender
		common.QuotaForNewUser = oldQuotaForNewUser
	})
}

func extractVerificationCodeFromMail(t *testing.T, content string) string {
	t.Helper()
	match := regexp.MustCompile(`<strong>([^<]+)</strong>`).FindStringSubmatch(content)
	require.Len(t, match, 2)
	return match[1]
}

func performVerificationRequest(email string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/verification?email="+url.QueryEscape(email), nil)
	SendEmailVerification(c)
	return w
}

func performRegisterRequest(t *testing.T, ip string, payload map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := common.Marshal(payload)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, "/api/user/register", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = ip + ":12345"
	req.Header.Set("User-Agent", "Mozilla/5.0")
	c.Request = req
	Register(c)
	return w
}

func decodeAPIResp(t *testing.T, body []byte) (bool, string) {
	t.Helper()
	var resp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	require.NoError(t, common.Unmarshal(body, &resp))
	return resp.Success, resp.Message
}

func TestSendEmailVerification_AllowsDottedGmailAndBlocksPlusAndCanonicalDuplicates(t *testing.T) {
	setupEmailAliasFlowTest(t)

	var sentTo, sentContent string
	sendCount := 0
	emailVerificationSender = func(_ string, receiver string, content string) error {
		sendCount++
		sentTo = receiver
		sentContent = content
		return nil
	}

	// Valid dotted Gmail is accepted and preserves the user's dot-formatted address.
	w := performVerificationRequest("First.Last@Gmail.com")
	ok, msg := decodeAPIResp(t, w.Body.Bytes())
	require.True(t, ok, "unexpected failure: %s", msg)
	require.Equal(t, 1, sendCount)
	require.Equal(t, "First.Last@gmail.com", sentTo)
	require.NotEmpty(t, extractVerificationCodeFromMail(t, sentContent))

	// Invalid dot placements and '+' aliases remain rejected without sending mail.
	for _, rejected := range []string{
		".first@gmail.com",
		"first.@gmail.com",
		"first..last@gmail.com",
		"firstlast+tag@gmail.com",
		"user+tag@outlook.com",
		strings.Repeat("a", 45) + "@gmail.com",
	} {
		w = performVerificationRequest(rejected)
		ok, _ = decodeAPIResp(t, w.Body.Bytes())
		require.False(t, ok, "expected rejection for %s", rejected)
	}
	require.Equal(t, 1, sendCount)

	// Once first.last@gmail.com is registered, all canonical Gmail variants are blocked.
	require.NoError(t, model.DB.Create(&model.User{
		Username: "existing_user",
		Password: "hashed-password",
		Email:    "first.last@gmail.com",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		AffCode:  "aff-existing",
	}).Error)

	for _, dup := range []string{
		"firstlast@gmail.com",
		"f.i.r.s.t.l.a.s.t@gmail.com",
		"first.last@googlemail.com",
	} {
		w = performVerificationRequest(dup)
		ok, msg = decodeAPIResp(t, w.Body.Bytes())
		require.False(t, ok, "expected duplicate rejection for %s", dup)
		require.Equal(t, common.TranslateMessage(nil, i18n.MsgUserEmailExists), msg)
	}
	require.Equal(t, 1, sendCount)

	// SMTP delivery failure cleans up the temporary verification code.
	var failedCode string
	emailVerificationSender = func(_ string, _ string, content string) error {
		failedCode = extractVerificationCodeFromMail(t, content)
		return errors.New("smtp temporary failure")
	}
	w = performVerificationRequest("clean.user@gmail.com")
	ok, _ = decodeAPIResp(t, w.Body.Bytes())
	require.False(t, ok)
	require.False(t, common.VerifyCodeWithKey("clean.user@gmail.com", failedCode, common.EmailVerificationPurpose))
}

func TestRegister_AllowsDottedGmailAndSerializesConcurrentDotVariants(t *testing.T) {
	setupEmailAliasFlowTest(t)

	codes := map[string]string{}
	emailVerificationSender = func(_ string, receiver string, content string) error {
		codes[receiver] = extractVerificationCodeFromMail(t, content)
		return nil
	}

	// Normal dotted Gmail registration succeeds and consumes its single-use code.
	w := performVerificationRequest("alice.smith@gmail.com")
	ok, msg := decodeAPIResp(t, w.Body.Bytes())
	require.True(t, ok, msg)

	w = performRegisterRequest(t, "198.51.100.1", map[string]any{
		"username":          "alice_smith",
		"password":          "StrongPass123",
		"email":             "alice.smith@gmail.com",
		"verification_code": codes["alice.smith@gmail.com"],
	})
	ok, msg = decodeAPIResp(t, w.Body.Bytes())
	require.True(t, ok, msg)

	var created model.User
	require.NoError(t, model.DB.Where("username = ?", "alice_smith").First(&created).Error)
	require.Equal(t, "alice.smith@gmail.com", created.Email)
	require.False(t, common.VerifyCodeWithKey("alice.smith@gmail.com", codes["alice.smith@gmail.com"], common.EmailVerificationPurpose))

	// Pre-issue valid codes for two dot variants of the same unregistered Gmail,
	// then fire concurrent Register calls: at most one may succeed.
	for _, variant := range []string{"a.b.c@gmail.com", "abc@gmail.com"} {
		w = performVerificationRequest(variant)
		ok, msg = decodeAPIResp(t, w.Body.Bytes())
		require.True(t, ok, msg)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]bool, 2)
	attempts := []struct {
		ip       string
		username string
		email    string
	}{
		{ip: "198.51.100.11", username: "race_user_1", email: "a.b.c@gmail.com"},
		{ip: "198.51.100.12", username: "race_user_2", email: "abc@gmail.com"},
	}
	for i, attempt := range attempts {
		wg.Add(1)
		go func(idx int, a struct {
			ip       string
			username string
			email    string
		}) {
			defer wg.Done()
			<-start
			resp := performRegisterRequest(t, a.ip, map[string]any{
				"username":          a.username,
				"password":          "StrongPass123",
				"email":             a.email,
				"verification_code": codes[a.email],
			})
			results[idx], _ = decodeAPIResp(t, resp.Body.Bytes())
		}(i, attempt)
	}
	close(start)
	wg.Wait()

	successCount := 0
	for _, succeeded := range results {
		if succeeded {
			successCount++
		}
	}
	require.Equal(t, 1, successCount)

	taken, err := model.IsRegistrationEmailTaken("abc@gmail.com")
	require.NoError(t, err)
	require.True(t, taken)

	var count int64
	require.NoError(t, model.DB.Model(&model.User{}).Where("username IN ?", []string{"race_user_1", "race_user_2"}).Count(&count).Error)
	require.Equal(t, int64(1), count)
}

func TestRegisterRechecksEmailPolicyBeforeUsingCode(t *testing.T) {
	setupEmailAliasFlowTest(t)
	for _, email := range []string{"box+tag@gmail.com", "first.last@blocked.example", "bad..dots@gmail.com"} {
		common.RegisterVerificationCodeWithKey(email, "abcdef", common.EmailVerificationPurpose)
		resp := performRegisterRequest(t, "198.51.100.4", map[string]any{
			"username": "blocked", "password": "StrongPass123", "email": email, "verification_code": "abcdef",
		})
		ok, _ := decodeAPIResp(t, resp.Body.Bytes())
		require.False(t, ok, email)
		require.True(t, common.ConsumeCodeWithKey(email, "abcdef", common.EmailVerificationPurpose))
	}
	// An equivalent address is not authorization to spend a code issued to
	// a different spelling. This also protects legacy account recovery.
	common.RegisterVerificationCodeWithKey("a.box@gmail.com", "abcdef", common.EmailVerificationPurpose)
	resp := performRegisterRequest(t, "198.51.100.4", map[string]any{
		"username": "blocked", "password": "StrongPass123", "email": "abox@gmail.com", "verification_code": "abcdef",
	})
	ok, _ := decodeAPIResp(t, resp.Body.Bytes())
	require.False(t, ok)
	require.True(t, common.ConsumeCodeWithKey("a.box@gmail.com", "abcdef", common.EmailVerificationPurpose))
}

func TestEmailBind_EnforcesAliasPolicyCanonicalConflictAndSingleUseCode(t *testing.T) {
	setupEmailAliasFlowTest(t)

	require.NoError(t, model.DB.Create(&[]model.User{
		{Id: 10, Username: "bind_owner", Password: "hashed-password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "aff-10"},
		{Id: 11, Username: "bind_other", Password: "hashed-password", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, AffCode: "aff-11"},
	}).Error)

	router := gin.New()
	router.Use(sessions.Sessions("bindtest", cookie.NewStore([]byte("email-bind-test-secret-key-1234"))))
	router.GET("/test-login/:id", func(c *gin.Context) {
		session := sessions.Default(c)
		id, err := strconv.Atoi(c.Param("id"))
		require.NoError(t, err)
		session.Set("id", id)
		session.Set("username", "fixture")
		session.Set("role", common.RoleCommonUser)
		session.Set("status", common.UserStatusEnabled)
		require.NoError(t, session.Save())
		c.Status(http.StatusOK)
	})
	router.GET("/api/verification", middleware.TryUserAuth(), SendEmailVerification)
	router.POST("/api/oauth/email/bind", middleware.UserAuth(), EmailBind)
	router.GET("/api/oauth/email/bind", middleware.UserAuth(), EmailBind)

	loginCookie := func(id string) string {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test-login/"+id, nil))
		require.Equal(t, http.StatusOK, w.Code)
		return w.Header().Get("Set-Cookie")
	}

	ownerCookie := loginCookie("10")
	otherCookie := loginCookie("11")
	sendRequest := func(req *http.Request, cookieHeader string) *httptest.ResponseRecorder {
		if cookieHeader != "" {
			req.Header.Set("Cookie", cookieHeader)
			if cookieHeader == ownerCookie {
				req.Header.Set("New-Api-User", "10")
			} else {
				req.Header.Set("New-Api-User", "11")
			}
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	postBind := func(cookieHeader string, email string, code string) *httptest.ResponseRecorder {
		body, err := common.Marshal(map[string]string{"email": email, "code": code})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/oauth/email/bind", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		return sendRequest(req, cookieHeader)
	}

	// Unauthenticated bind fails closed with 401 instead of panicking.
	w := postBind("", "owner.box@gmail.com", "123456")
	require.Equal(t, http.StatusUnauthorized, w.Code)

	// '+' alias is blocked even if a code exists.
	common.RegisterVerificationCodeWithKey("owner+tag@gmail.com", "111111", common.EmailVerificationPurpose)
	w = postBind(ownerCookie, "owner+tag@gmail.com", "111111")
	ok, msg := decodeAPIResp(t, w.Body.Bytes())
	require.False(t, ok)
	require.Equal(t, common.TranslateMessage(nil, i18n.MsgUserEmailAliasRestricted), msg)

	// Owner binds dotted Gmail successfully; code is consumed so replay fails.
	common.RegisterVerificationCodeWithKey("owner.box@gmail.com", "222222", common.EmailVerificationPurpose)
	w = postBind(ownerCookie, "owner.box@gmail.com", "222222")
	ok, msg = decodeAPIResp(t, w.Body.Bytes())
	require.True(t, ok, msg)

	w = postBind(ownerCookie, "owner.box@gmail.com", "222222")
	ok, _ = decodeAPIResp(t, w.Body.Bytes())
	require.False(t, ok)

	// Another user with a pre-issued code for the undotted variant is blocked by canonical conflict.
	common.RegisterVerificationCodeWithKey("ownerbox@gmail.com", "333333", common.EmailVerificationPurpose)
	w = postBind(otherCookie, "ownerbox@gmail.com", "333333")
	ok, _ = decodeAPIResp(t, w.Body.Bytes())
	require.False(t, ok)

	var other model.User
	require.NoError(t, model.DB.First(&other, 11).Error)
	require.Empty(t, other.Email)

	// A different spelling of the owner's mailbox must be available from
	// the start of the bind flow, with the exclusion taken from the session.
	var sentCode string
	emailVerificationSender = func(_ string, receiver string, content string) error {
		require.Equal(t, "ownerbox@gmail.com", receiver)
		sentCode = extractVerificationCodeFromMail(t, content)
		return nil
	}
	const verify = "/api/verification?email=ownerbox%40gmail.com"
	for _, tc := range []struct{ target, cookie string }{
		{verify, ownerCookie},
		{verify + "&purpose=bind&user_id=10", otherCookie},
		{verify + "&purpose=bind&user_id=10", ""},
	} {
		w = sendRequest(httptest.NewRequest(http.MethodGet, tc.target, nil), tc.cookie)
		ok, _ = decodeAPIResp(t, w.Body.Bytes())
		require.False(t, ok)
		require.Empty(t, sentCode)
	}
	w = sendRequest(httptest.NewRequest(http.MethodGet, verify+"&purpose=bind", nil), ownerCookie)
	ok, msg = decodeAPIResp(t, w.Body.Bytes())
	require.True(t, ok, msg)
	require.NotEmpty(t, sentCode)
	w = postBind(ownerCookie, "ownerbox@gmail.com", sentCode)
	ok, msg = decodeAPIResp(t, w.Body.Bytes())
	require.True(t, ok, msg)
	var owner model.User
	require.NoError(t, model.DB.First(&owner, 10).Error)
	require.Equal(t, "ownerbox@gmail.com", owner.Email)

	// Legacy GET must require an explicit matching user header as well.
	common.RegisterVerificationCodeWithKey("legacy.box@gmail.com", "a123bc", common.EmailVerificationPurpose)
	const legacy = "/api/oauth/email/bind?email=legacy.box%40gmail.com&code=a123bc"
	for _, header := range []string{"", "11"} {
		req := httptest.NewRequest(http.MethodGet, legacy, nil)
		req.Header.Set("Cookie", ownerCookie)
		req.Header.Set("New-Api-User", header)
		w = httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusUnauthorized, w.Code)
	}
	w = sendRequest(httptest.NewRequest(http.MethodGet, legacy, nil), ownerCookie)
	ok, msg = decodeAPIResp(t, w.Body.Bytes())
	require.True(t, ok, msg)

	// Revoking an account also revokes its old session's ability to bind.
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 11).Update("status", common.UserStatusDisabled).Error)
	common.RegisterVerificationCodeWithKey("new.mail@gmail.com", "abcdef", common.EmailVerificationPurpose)
	w = postBind(otherCookie, "new.mail@gmail.com", "abcdef")
	ok, _ = decodeAPIResp(t, w.Body.Bytes())
	require.False(t, ok)
	require.NoError(t, model.DB.First(&other, 11).Error)
	require.Empty(t, other.Email)
}

func TestOAuthGmailCreationHonorsAliasPolicyAndExistingProviderID(t *testing.T) {
	setupEmailAliasFlowTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.UserOAuthBinding{}))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/api/oauth/github", nil)
	sessions.Sessions("fixture", cookie.NewStore([]byte("oauth-test-key")))(c)
	provider := &oauth.GitHubProvider{}
	ipSeq := 1
	create := func(id, email string) (*model.User, error) {
		ipSeq++
		c.Request.RemoteAddr = "198.51.100." + strconv.Itoa(ipSeq) + ":1234"
		return findOrCreateOAuthUser(c, provider, &oauth.OAuthUser{
			ProviderUserID: id, Username: "gh_" + id, Email: email,
		}, sessions.Default(c))
	}
	owner, err := create("101", "First.Last@gmail.com")
	require.NoError(t, err)
	require.Equal(t, "First.Last@gmail.com", owner.Email)
	for _, email := range []string{"firstlast@googlemail.com", "f.irstlast@gmail.com", "another+tag@gmail.com"} {
		duplicate, err := create("102", email)
		require.Error(t, err)
		require.Nil(t, duplicate)
	}
	// Provider identity wins on login. No linking or rewriting based on email.
	login, err := create("101", "changed+legacy@gmail.com")
	require.NoError(t, err)
	require.Equal(t, owner.Id, login.Id)
	require.Equal(t, owner.Email, login.Email)
	google := oauth.NewGenericOAuthProvider(&model.CustomOAuthProvider{Id: 7, Name: "Google", Slug: "google"})
	_, err = findOrCreateOAuthUser(c, google, &oauth.OAuthUser{
		ProviderUserID: "google-id", Email: "firstlast@gmail.com",
	}, sessions.Default(c))
	require.ErrorContains(t, err, i18n.MsgOAuthEmailConflict)
	require.False(t, google.IsUserIDTaken("google-id"))
	var count int64
	require.NoError(t, model.DB.Model(&model.User{}).Count(&count).Error)
	require.Equal(t, int64(1), count)
	_, err = create("103", "")
	require.NoError(t, err)
	common.EmailAliasRestrictionEnabled = false
	_, err = create("104", "firstlast+other@gmail.com")
	require.NoError(t, err)
}

func TestSendEmailVerificationFailsClosedOnDatabaseError(t *testing.T) {
	setupEmailAliasFlowTest(t)
	sqlDB, err := model.DB.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())
	w := performVerificationRequest("closed.db@gmail.com")
	ok, msg := decodeAPIResp(t, w.Body.Bytes())
	require.False(t, ok)
	require.Equal(t, common.TranslateMessage(nil, i18n.MsgDatabaseError), msg)
}
