package controller

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDeepSeekChannelToolProbe(t *testing.T) {
	if runRelayMatrixInSubprocess(t) {
		return
	}
	db := useRelayMatrixProcessDB(t)
	common.RedisEnabled = false
	t.Setenv("DEEPSEEK_WEB_SEARCH_MODEL", "")
	t.Setenv("DEEPSEEK_WEB_FETCH_MODEL", "")
	const search, fetch = "deepseek-web-search", "deepseek-web-fetch"
	ch := &model.Channel{
		Id: 8012, Name: "fixture", Type: constant.ChannelTypeDeepSeek, Key: "fixture-only",
		Models: search + "," + fetch + ",custom-fetch", Group: "default",
		BaseURL: common.GetPointer("https://tools.invalid/v1/"), Status: common.ChannelStatusEnabled,
	}
	require.NoError(t, db.Create(ch).Error)
	require.NoError(t, db.Create(&model.User{Id: 8011, Username: "tester", Status: common.UserStatusEnabled, Group: "default", Quota: 1500}).Error)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"deepseek-web-search":0.00075,"deepseek-web-fetch":0.00075}`))
	service.InitHttpClient()
	var calls int
	var lastURL, lastBody string
	status, response := 200, `{"results":[{"title":"result"}]}`
	service.GetHttpClient().Transport = healthTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		lastURL, lastBody = req.URL.String(), string(body)
		require.Equal(t, "POST", req.Method)
		require.Equal(t, "Bearer fixture-only", req.Header.Get("Authorization"))
		require.Equal(t, "application/json", req.Header.Get("Content-Type"))
		h := make(http.Header)
		if status == 307 {
			h.Set("Location", "https://redirect.invalid/")
		}
		return &http.Response{StatusCode: status, Header: h, Request: req, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	invoke := func(method, name string) gjson.Result {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: "8012"}}
		c.Set("id", 8011)
		c.Request = httptest.NewRequest(method, "/api/channel/test/8012?model="+url.QueryEscape(name)+"&endpoint_type=openai&stream=true", strings.NewReader(`{"url":"https://untrusted.invalid/"}`))
		TestChannel(c)
		require.Equal(t, http.StatusOK, w.Code)
		require.NotContains(t, w.Body.String(), "fixture-only")
		require.NotContains(t, w.Body.String(), "private-content")
		return gjson.ParseBytes(w.Body.Bytes())
	}
	for _, tc := range []struct{ name, path, payload, response string }{
		{search, constant.DeepSeekSearchPath, `{"query":"DeepSeek","count":1}`, `{"results":[{"title":"private-content"}]}`},
		{fetch, constant.DeepSeekFetchPath, `{"url":"https://api-docs.deepseek.com/"}`, `{"content":"private-content"}`},
	} {
		before := calls
		check := invoke("GET", tc.name)
		require.Equal(t, before, calls, "an unconfirmed probe sent %s: %s", lastURL, lastBody)
		require.Equal(t, "deepseek_tool_confirmation", check.Get("test_kind").Str)
		require.False(t, check.Get("success").Bool())
		response = tc.response
		result := invoke("POST", tc.name)
		require.True(t, result.Get("success").Bool(), result.Raw)
		require.Equal(t, before+1, calls)
		require.Equal(t, "https://tools.invalid"+tc.path, lastURL)
		require.JSONEq(t, tc.payload, lastBody)
	}
	for _, tc := range []struct {
		code int
		body string
	}{
		{200, `{"results":[{},null]}`},
		{200, `{"error":{"message":"fixture-only"},"results":[{"title":"ok"}]}`},
		{200, `not JSON`},
		{307, ``},
		{401, `{"error":"fixture-only"}`},
		{402, `payment required`},
		{429, `retry later`},
	} {
		status, response = tc.code, tc.body
		before := calls
		r := invoke("POST", search)
		require.False(t, r.Get("success").Bool(), r.Raw)
		require.NotEmpty(t, r.Get("message").Str)
		if status >= 400 {
			require.EqualValues(t, status, r.Get("status_code").Int())
		}
		require.Equal(t, before+1, calls)
	}
	status, response = 200, `{"content":"  "}`
	require.False(t, invoke("POST", fetch).Get("success").Bool())
	t.Setenv("DEEPSEEK_WEB_FETCH_MODEL", "custom-fetch")
	response = `{"content":"ok"}`
	require.True(t, invoke("POST", "custom-fetch").Get("success").Bool())
	require.Equal(t, "https://tools.invalid"+constant.DeepSeekFetchPath, lastURL)
	// Only the enabled key may be selected, even if another one is first.
	pool := model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyStatusList: map[int]int{0: common.ChannelStatusManuallyDisabled}}
	require.NoError(t, db.Model(ch).Updates(map[string]any{"key": "disabled-fixture\nfixture-only", "channel_info": pool}).Error)
	require.True(t, invoke("POST", "custom-fetch").Get("success").Bool())
	require.NoError(t, db.Model(ch).Update("channel_info", model.ChannelInfo{}).Error)
	before := calls
	for _, name := range []string{"", "deepseek-flash", fetch} {
		require.False(t, invoke("POST", name).Get("success").Bool())
	}
	require.False(t, invoke("GET", "").Get("success").Bool())
	require.True(t, testChannel(ch, 8011, "", "", nil, nil).skipHealthCheck())
	ch.TestModel = common.GetPointer("custom-fetch")
	require.True(t, testChannel(ch, 8011, "", "", nil, common.GetPointer(0)).skipHealthCheck())
	t.Setenv("DEEPSEEK_WEB_FETCH_MODEL", search)
	require.False(t, invoke("POST", search).Get("success").Bool())
	t.Setenv("DEEPSEEK_WEB_FETCH_MODEL", "")
	require.NoError(t, db.Model(ch).Update("key", "").Error)
	require.False(t, invoke("POST", search).Get("success").Bool())
	require.NoError(t, db.Model(ch).Update("key", "fixture-only").Error)
	require.NoError(t, db.Model(ch).Update("models", "deepseek-flash").Error)
	require.False(t, invoke("POST", search).Get("success").Bool())
	require.NoError(t, db.Model(ch).Updates(map[string]any{"models": search, "type": constant.ChannelTypeOpenAI}).Error)
	require.False(t, invoke("POST", search).Get("success").Bool())
	require.Equal(t, before, calls)
	var entries int64
	require.NoError(t, db.Model(&model.Log{}).Count(&entries).Error)
	require.Zero(t, entries)
	var tester model.User
	require.NoError(t, db.First(&tester, 8011).Error)
	require.Equal(t, 1500, tester.Quota)
}
