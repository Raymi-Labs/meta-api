package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestUsageLogAudienceOverAPI(t *testing.T) {
	api := setupEnterpriseAPI(t, false)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.Log{}, &model.Channel{}))
	owner, admin := api.user("log-owner"), api.user("log-root")
	require.NoError(t, db.Create(&model.Channel{Id: 94631, Name: "PRIVATE-route"}).Error)
	const meta = `{"responses_auto_continue":{"from_channel":94632,"to_channel":94631},"upstream_model_name":"PRIVATE-model","cache_tokens":5,"admin_info":{"use_channel":[94632,94631]}}`
	for _, typ := range []int{model.LogTypeConsume, model.LogTypeRefund} {
		require.NoError(t, db.Create(&model.Log{UserId: owner.Id, Type: typ, ModelName: "gpt-6.1-terra", ChannelId: 94631, RequestId: "req-local", CreatedAt: 100, Quota: 17, Other: meta, Content: "PRIVATE-route channel 94631"}).Error)
	}
	const user = common.RoleCommonUser
	api.denied(owner.Id, user, http.MethodGet, "/api/log/", nil, nil)
	api.denied(owner.Id, user, http.MethodGet, "/api/log/export?start_timestamp=1&end_timestamp=200", nil, nil)
	for i, page := range []string{"1", "2"} {
		items, total := enterprisePageItems(t, api.ok(owner.Id, user, http.MethodGet, "/api/log/self?page_size=1&p="+page+"&channel_ids=123&request_id=req-local", nil))
		require.Equal(t, 2, total)
		require.Len(t, items, 1)
		require.EqualValues(t, i+1, items[0]["id"])
		require.EqualValues(t, []int{model.LogTypeRefund, model.LogTypeConsume}[i], items[0]["type"])
		require.EqualValues(t, 0, items[0]["channel"])
		require.Empty(t, items[0]["channel_name"])
		require.Equal(t, "req-local", items[0]["request_id"])
		require.EqualValues(t, 17, items[0]["quota"])
		require.NotContains(t, items[0]["other"], "94632")
		require.NotContains(t, items[0]["other"], "PRIVATE")
		require.NotContains(t, items[0]["content"], "PRIVATE")
	}
	// Even a platform administrator receives the owner view on the self route.
	self, _ := enterprisePageItems(t, api.ok(owner.Id, common.RoleAdminUser, http.MethodGet, "/api/log/self", nil))
	require.Len(t, self, 2)
	require.EqualValues(t, 0, self[0]["channel"])
	const window = "?start_timestamp=1&end_timestamp=200"
	csv := api.csvRows(owner.Id, user, "/api/log/self/export"+window)
	require.Len(t, csv, 3)
	require.NotContains(t, csv[0], "渠道ID")
	for _, row := range csv[1:] {
		require.Contains(t, row, "req-local")
		require.NotContains(t, strings.Join(row, ","), "PRIVATE")
	}
	items, total := enterprisePageItems(t, api.ok(admin.Id, common.RoleRootUser, http.MethodGet, "/api/log/?channel_ids=94631", nil))
	require.Equal(t, 2, total)
	for _, item := range items {
		require.EqualValues(t, 94631, item["channel"])
		require.Equal(t, "PRIVATE-route", item["channel_name"])
		require.Equal(t, meta, item["other"])
		require.Contains(t, item["content"], "PRIVATE")
	}
	require.Contains(t, api.csvRows(admin.Id, common.RoleRootUser, "/api/log/export"+window)[1], "94631")
}

func TestUsageLogTokenAudiences(t *testing.T) {
	db := setupTokenQuerySecurityTestDB(t)
	seedTokenQuerySecurityUser(t, db, 107)
	token := buildQuerySecurityToken(107, "logaudiencefixtureabcdefghijklmnopqrstuvwxyz0123456789")
	require.NoError(t, db.Create(&token).Error)
	require.NoError(t, db.Create(&model.Log{UserId: 107, TokenId: token.Id, Type: model.LogTypeConsume, CreatedAt: common.GetTimestamp(), ChannelId: 94631, ModelName: "custom-model", Content: "PRIVATE-route channel 94631", Other: `{"cache_tokens":5,"upstream_model_name":"PRIVATE-model"}`}).Error)
	engine := newTokenQuerySecurityRouter()
	byToken := httptest.NewRequest("GET", "/api/log/token", nil)
	byToken.Header.Set("Authorization", "Bearer sk-"+token.Key)
	public := httptest.NewRequest("POST", "/api/usage/public_token/logs", strings.NewReader(`{"key":"sk-`+token.Key+`","period":"week"}`))
	public.Header.Set("Content-Type", "application/json")
	for _, req := range []*http.Request{byToken, public} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code)
		body := w.Body.String()
		require.Contains(t, body, "custom-model")
		require.NotContains(t, body, `"channel":94631`)
		require.NotContains(t, body, "PRIVATE")
		if req == public {
			require.Contains(t, body, `"cache_read_tokens":5`)
			require.NotContains(t, body, `"channel":`)
		} else {
			require.Contains(t, body, `"channel":0`)
		}
	}
}
