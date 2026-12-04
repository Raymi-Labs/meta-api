package router

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func ratioPointer(value float64) *float64 { return &value }

func TestPartnerApplicationUserAndAdminRoutes(t *testing.T) {
	api := setupTicketAPI(t)
	user := api.uniqueUser("partner-user", common.UserStatusEnabled)
	admin := api.uniqueUser("partner-admin", common.UserStatusEnabled)
	admin.Role = common.RoleAdminUser
	require.NoError(t, model.DB.Model(admin).Update("role", admin.Role).Error)
	stranger := api.uniqueUser("partner-stranger", common.UserStatusEnabled)

	payload := dto.CreatePartnerApplicationRequest{
		SiteName: "测试上游", SiteURL: "https://example.com", Contact: "sk-zhangsan",
		Groups: []dto.PartnerApplicationGroupInput{{Name: "标准组", Platform: "openai", Ratio: ratioPointer(1.2), Models: []string{"gpt-4.1"}}},
	}
	api.denied(0, 0, http.MethodPost, "/api/partner-apply", payload)
	api.denied(user.Id, user.Role, http.MethodGet, "/api/admin/partner-apply", nil)
	api.denied(stranger.Id, stranger.Role, http.MethodGet, "/api/admin/partner-apply", nil)

	created := api.ok(user.Id, user.Role, http.MethodPost, "/api/partner-apply", payload)
	createdData := created.object()
	id := int64(createdData["id"].(float64))
	require.Equal(t, "wechat", createdData["contact_type"])
	require.NotContains(t, createdData, "admin_note")
	require.NotContains(t, createdData, "reviewer_id")
	require.NotContains(t, createdData, "reviewed_at")

	mine := api.ok(user.Id, user.Role, http.MethodGet, "/api/partner-apply?page=1&page_size=10", nil).object()
	require.EqualValues(t, 1, mine["total"])
	otherMine := api.ok(stranger.Id, stranger.Role, http.MethodGet, "/api/partner-apply", nil).object()
	require.EqualValues(t, 0, otherMine["total"])

	list := api.ok(admin.Id, admin.Role, http.MethodGet, "/api/admin/partner-apply?status=pending&platform=openai&keyword=%E6%B5%8B&user_id="+strconv.Itoa(user.Id), nil).object()
	require.EqualValues(t, 1, list["total"])
	items := list["items"].([]any)
	require.Len(t, items, 1)
	adminItem := items[0].(map[string]any)
	require.EqualValues(t, user.Id, adminItem["user_id"])
	require.Contains(t, adminItem, "admin_note")

	detailPath := "/api/admin/partner-apply/" + strconv.FormatInt(id, 10)
	api.denied(user.Id, user.Role, http.MethodGet, detailPath, nil)
	api.denied(user.Id, user.Role, http.MethodPatch, detailPath, map[string]any{"status": model.PartnerApplicationApproved})
	updated := api.ok(admin.Id, admin.Role, http.MethodPatch, detailPath, map[string]any{
		"status": model.PartnerApplicationContacted, "admin_note": "已联系上游",
	}).object()
	require.Equal(t, model.PartnerApplicationContacted, updated["status"])
	require.Equal(t, "已联系上游", updated["admin_note"])
	require.NotContains(t, updated["site_name"], "private")
	updatedAgain := api.ok(admin.Id, admin.Role, http.MethodPatch, detailPath, map[string]any{
		"status": model.PartnerApplicationContacted, "admin_note": "已联系上游",
	}).object()
	require.Equal(t, updated["updated_at"], updatedAgain["updated_at"])
	userView := api.ok(user.Id, user.Role, http.MethodGet, "/api/partner-apply", nil).object()["items"].([]any)[0].(map[string]any)
	require.Equal(t, model.PartnerApplicationContacted, userView["status"])
	require.NotContains(t, userView, "admin_note")
}

func TestPartnerApplicationRejectsSecretsAndOversizedBody(t *testing.T) {
	api := setupTicketAPI(t)
	user := api.uniqueUser("partner-security", common.UserStatusEnabled)
	payload := dto.CreatePartnerApplicationRequest{
		SiteName: "测试上游", Contact: "ordinary-contact",
		Groups: []dto.PartnerApplicationGroupInput{{Name: "默认组", Platform: "openai", Ratio: ratioPointer(1)}},
	}
	payload.Note = "sk-proj-" + strings.Repeat("x", 40)
	resp := api.call(user.Id, user.Role, http.MethodPost, "/api/partner-apply", payload)
	require.Equal(t, http.StatusBadRequest, resp.Code, resp.Message)

	body := []byte(`{"site_name":"x","padding":"` + strings.Repeat("a", 64*1024) + `"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/partner-apply", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", strconv.Itoa(user.Id))
	req.Header.Set("X-Test-Role", strconv.Itoa(common.RoleCommonUser))
	req.Header.Set("New-Api-User", strconv.Itoa(user.Id))
	w := httptest.NewRecorder()
	api.engine.ServeHTTP(w, req)
	require.Equal(t, http.StatusRequestEntityTooLarge, w.Code)

	rows, total, err := model.ListUserPartnerApplications(req.Context(), user.Id, 0, 20)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, rows)
}

func TestPartnerApplicationAdminListAcceptsSingleCharacterKeyword(t *testing.T) {
	api := setupTicketAPI(t)
	user := api.uniqueUser("partner-search", common.UserStatusEnabled)
	admin := api.uniqueUser("partner-search-admin", common.UserStatusEnabled)
	admin.Role = common.RoleAdminUser
	require.NoError(t, model.DB.Model(admin).Update("role", admin.Role).Error)
	require.NoError(t, model.DB.Create(&model.PartnerApplication{
		UserID: user.Id, SiteName: "A站", ContactType: "wechat", Contact: "abc",
		GroupsJSON: "[]", Platforms: ",openai,", Status: model.PartnerApplicationPending,
	}).Error)
	resp := api.ok(admin.Id, admin.Role, http.MethodGet, "/api/admin/partner-apply?keyword=A", nil).object()
	require.EqualValues(t, 1, resp["total"])
}
