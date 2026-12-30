package controller

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDesktopFeedbackAuthorizationPersistenceAndManagement(t *testing.T) {
	db, user := setupContentSafetyControllerTest(t)
	require.NoError(t, db.AutoMigrate(&model.DesktopFeedback{}))
	role := common.RoleCommonUser
	r := gin.New()
	r.Use(sessions.Sessions("fixture", cookie.NewStore([]byte("desktop-feedback-test-session"))))
	r.Use(func(c *gin.Context) {
		if c.GetHeader("Fixture-Logged-In") == "true" {
			s := sessions.Default(c)
			s.Set("id", user.Id)
			s.Set("username", user.Username)
			s.Set("role", role)
			s.Set("status", common.UserStatusEnabled)
		}
		c.Next()
	})
	r.POST("/api/user/desktop-feedback", middleware.UserAuth(), CreateDesktopFeedback)
	r.GET("/api/desktop-feedback/", middleware.AdminAuth(), GetDesktopFeedbackList)
	r.GET("/api/desktop-feedback/:id", middleware.AdminAuth(), GetDesktopFeedback)
	r.PATCH("/api/desktop-feedback/:id", middleware.AdminAuth(), UpdateDesktopFeedback)
	request := func(method, path, body string, logged bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("New-Api-User", fmt.Sprint(user.Id))
		if logged {
			req.Header.Set("Fixture-Logged-In", "true")
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	body := `{"reportId":"a7149591-4139-4c52-a0a2-1fa4ae45958b","description":"切换模型失败","appVersion":"0.1.108","platform":"macos","context":{"view":"home","tool":"dsh"},"errors":[{"occurredAt":"2026-10-26T01:00:00Z","source":"toast","message":"failed https://meta-api.vip/api/user/models?group=private-group"}],"userId":98765,"status":"resolved"}`
	require.Equal(t, 401, request("POST", "/api/user/desktop-feedback", body, false).Code)
	w := request("POST", "/api/user/desktop-feedback", body, true)
	require.Equal(t, 200, w.Code)
	require.Contains(t, w.Body.String(), `"status":"pending"`)
	require.NotContains(t, w.Body.String(), "切换模型")
	var stored model.DesktopFeedback
	require.NoError(t, db.First(&stored).Error)
	require.Equal(t, user.Id, stored.UserID)
	require.NotContains(t, stored.Errors, "private-group")
	require.Contains(t, stored.Errors, "/api/user/models")
	w = request("POST", "/api/user/desktop-feedback", strings.ReplaceAll(body, "切换模型失败", "do-not-overwrite"), true)
	require.Contains(t, w.Body.String(), fmt.Sprintf(`"id":%d`, stored.ID))
	var count int64
	require.NoError(t, db.Model(&model.DesktopFeedback{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, db.First(&stored).Error)
	require.Equal(t, "切换模型失败", stored.Description)
	for _, path := range []string{"/api/desktop-feedback/", fmt.Sprintf("/api/desktop-feedback/%d", stored.ID)} {
		w = request("GET", path, "", true)
		require.Contains(t, w.Body.String(), `"success":false`)
		require.NotContains(t, w.Body.String(), "切换模型失败")
	}
	w = request("PATCH", fmt.Sprintf("/api/desktop-feedback/%d", stored.ID), `{"status":"resolved"}`, true)
	require.Contains(t, w.Body.String(), `"success":false`)
	role = common.RoleAdminUser
	w = request("GET", "/api/desktop-feedback/?status=pending&platform=macos&appVersion=0.1.108&userId="+fmt.Sprint(user.Id), "", true)
	require.Contains(t, w.Body.String(), `"total":1`)
	require.Contains(t, w.Body.String(), "切换模型失败")
	w = request("GET", "/api/desktop-feedback/?platform=windows", "", true)
	require.Contains(t, w.Body.String(), `"total":0`)
	w = request("GET", "/api/desktop-feedback/?p=2&page_size=1", "", true)
	require.Contains(t, w.Body.String(), `"items":[]`)
	for _, path := range []string{"?status=bad", "?platform=bad", "?userId=-1", "?page_size=-1", "?p=-2"} {
		require.Equal(t, 400, request("GET", "/api/desktop-feedback/"+path, "", true).Code)
	}
	for _, status := range []string{"in_progress", "resolved", "resolved", "pending"} {
		w = request("PATCH", fmt.Sprintf("/api/desktop-feedback/%d", stored.ID), fmt.Sprintf(`{"status":%q}`, status), true)
		require.Contains(t, w.Body.String(), fmt.Sprintf(`"status":%q`, status))
	}
	require.Equal(t, 400, request("PATCH", fmt.Sprintf("/api/desktop-feedback/%d", stored.ID), `{"status":"deleted"}`, true).Code)
	require.Equal(t, 404, request("GET", "/api/desktop-feedback/99999", "", true).Code)
	require.Equal(t, 404, request("PATCH", "/api/desktop-feedback/99999", `{"status":"resolved"}`, true).Code)
	require.Equal(t, 413, request("POST", "/api/user/desktop-feedback", strings.Repeat("x", desktopFeedbackBodyLimit+1), true).Code)
	require.Equal(t, 400, request("POST", "/api/user/desktop-feedback", "{", true).Code)
	require.NoError(t, db.Migrator().DropTable(&model.DesktopFeedback{}))
	w = request("POST", "/api/user/desktop-feedback", body, true)
	require.Equal(t, 500, w.Code)
	require.NotContains(t, w.Body.String(), "切换模型失败")
}

func TestDesktopFeedbackCreateTicketEndpoint(t *testing.T) {
	db, user := setupContentSafetyControllerTest(t)
	require.NoError(t, db.AutoMigrate(&model.DesktopFeedback{}, &model.Ticket{}, &model.TicketMessage{}))

	r := gin.New()
	r.Use(sessions.Sessions("fixture", cookie.NewStore([]byte("desktop-feedback-ticket-session"))))
	r.Use(func(c *gin.Context) {
		s := sessions.Default(c)
		s.Set("id", user.Id)
		s.Set("username", user.Username)
		s.Set("role", common.RoleAdminUser)
		s.Set("status", common.UserStatusEnabled)
		c.Next()
	})
	r.POST("/api/desktop-feedback/:id/ticket", middleware.AdminAuth(), CreateDesktopFeedbackTicket)

	feedback := &model.DesktopFeedback{
		UserID:      user.Id,
		ReportID:    "b7149591-4139-4c52-a0a2-1fa4ae45958b",
		Description: "模型切换失败",
		AppVersion:  "0.1.108",
		Platform:    "macos",
		View:        "home",
		Tool:        "dsh",
		Errors:      `[{"occurredAt":"2026-10-26T01:00:00Z","source":"toast","message":"network timeout"}]`,
		Status:      model.DesktopFeedbackPending,
		CreatedAt:   1792976400,
		UpdatedAt:   1792976400,
	}
	require.NoError(t, db.Create(feedback).Error)

	call := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("New-Api-User", fmt.Sprint(user.Id))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	require.Equal(t, 400, call("/api/desktop-feedback/bad/ticket").Code)
	require.Equal(t, 404, call("/api/desktop-feedback/99999/ticket").Code)

	w1 := call(fmt.Sprintf("/api/desktop-feedback/%d/ticket", feedback.ID))
	require.Equal(t, 200, w1.Code)
	require.Contains(t, w1.Body.String(), `"created":true`)
	require.Contains(t, w1.Body.String(), `"status":"in_progress"`)

	var resp1 struct {
		Success bool `json:"success"`
		Data    struct {
			TicketID int `json:"ticketId"`
			Created  bool `json:"created"`
			Feedback struct {
				TicketID int    `json:"ticketId"`
				Status   string `json:"status"`
			} `json:"feedback"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w1.Body.Bytes(), &resp1))
	require.True(t, resp1.Success)
	require.Greater(t, resp1.Data.TicketID, 0)
	require.Equal(t, resp1.Data.TicketID, resp1.Data.Feedback.TicketID)

	// Repeat call is idempotent and returns created=false with the same ticketId.
	w2 := call(fmt.Sprintf("/api/desktop-feedback/%d/ticket", feedback.ID))
	require.Equal(t, 200, w2.Code)
	var resp2 struct {
		Success bool `json:"success"`
		Data    struct {
			TicketID int  `json:"ticketId"`
			Created  bool `json:"created"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w2.Body.Bytes(), &resp2))
	require.True(t, resp2.Success)
	require.False(t, resp2.Data.Created)
	require.Equal(t, resp1.Data.TicketID, resp2.Data.TicketID)

	// Disabled owner cannot have a normal ticket created.
	disabledUser := &model.User{Username: "disabled_fb_owner", AffCode: "disfb1", Status: common.UserStatusDisabled, Role: common.RoleCommonUser}
	require.NoError(t, db.Create(disabledUser).Error)
	disabledFeedback := &model.DesktopFeedback{
		UserID: disabledUser.Id, ReportID: "c7149591-4139-4c52-a0a2-1fa4ae45958b",
		Description: "cannot open", AppVersion: "0.1.108", Platform: "macos", Errors: "[]", Status: model.DesktopFeedbackPending,
	}
	require.NoError(t, db.Create(disabledFeedback).Error)
	wDisabled := call(fmt.Sprintf("/api/desktop-feedback/%d/ticket", disabledFeedback.ID))
	require.Equal(t, 400, wDisabled.Code)
	require.Contains(t, wDisabled.Body.String(), "已被封禁")
}
