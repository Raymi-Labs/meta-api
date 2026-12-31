package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const countPath = "/v1/messages/count_tokens"
const countBody = `{"model":"model-a","messages":[{"role":"user","content":[{"type":"text","text":"question"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA=="}}]}],"system":"instruction","tools":[{"name":"test","input_schema":{"type":"object","properties":{"z":{"const":9007199254740993},"a":{"type":"string"}}}}],"custom_beta":{"preserve":true}}`

func TestClaudeCountTokensRoute(t *testing.T) {
	api := setupEnterpriseAPI(t, true)
	api.engine.Use(middleware.RequestId(), middleware.PoweredBy())
	type call struct {
		path, body string
		header     http.Header
	}
	seen := make(chan call, 10)
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen <- call{r.URL.RequestURI(), string(b), r.Header.Clone()}
		w.Header().Set("X-New-Api-Version", "another-gateway")
		w.Header().Set("Via", "private")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"input_tokens":138,"debug":"private"}`)
	})
	user := api.user("counter")
	require.NoError(t, model.DB.Model(user).Update("quota", 123456).Error)
	token := api.token(user, "count", model.TokenPayerPersonal, nil)
	// A generation-only channel must never be used, even before any other candidates exist.
	w := api.relayCall(token, "POST", countPath, countBody)
	require.Equal(t, 400, w.Code, w.Body.String())
	require.Equal(t, "invalid_request_error", gjson.Get(w.Body.String(), "error.type").Str)
	var ch model.Channel
	require.NoError(t, model.DB.First(&ch, 1).Error)
	ch.Type = constant.ChannelTypeAnthropic
	ch.ModelMapping = common.GetPointer(`{"model-a":"claude-test"}`)
	ch.ParamOverride = common.GetPointer(`{"max_tokens":1024,"stream":true}`)
	ch.SetSetting(dto.ChannelSettings{SystemPrompt: "prefix", SystemPromptOverride: true})
	require.NoError(t, model.DB.Save(&ch).Error)

	for _, body := range []string{
		countBody,
		`{"model":"model-a","messages":[{"role":"user","content":"hi"}],"max_tokens":0}`,
		`{"model":"model-a","messages":[{"role":"user","content":"hi"}],"MAX_TOKENS":16}`,
	} {
		w = api.relayCall(token, "POST", "/v1/messages", body)
		require.Equal(t, 400, w.Code, w.Body.String())
		require.Equal(t, "invalid_request_error", gjson.Get(w.Body.String(), "error.type").Str)
		require.Contains(t, w.Body.String(), "max_tokens")
	}
	for _, body := range []string{
		`{}`, `{"model":"model-a","messages":[]}`, `{"model":"model-a"`,
		`{"model":"model-a","messages":[{"role":"user","content":"hi"}],"stream":true}`,
		`{"model":"model-b","model":"model-a","messages":[{"role":"user","content":"hi"}]}`,
		`{"model":"model-b","MODEL":"model-a","messages":[{"role":"user","content":"hi"}]}`,
	} {
		w = api.relayCall(token, "POST", countPath, body)
		require.Equal(t, 400, w.Code, w.Body.String())
		require.Equal(t, "invalid_request_error", gjson.Get(w.Body.String(), "error.type").Str)
	}
	limited := api.token(user, "limited", model.TokenPayerPersonal, map[string]any{"model_limits_enabled": true, "model_limits": "model-b"})
	w = api.relayCall(limited, "POST", countPath, countBody)
	require.Equal(t, 403, w.Code, w.Body.String())
	require.Equal(t, "permission_error", gjson.Get(w.Body.String(), "error.type").Str)
	require.Zero(t, calls.Load())

	req := httptest.NewRequest("POST", countPath+"?beta=true&key=private", strings.NewReader(countBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", "sk-"+token.Key)
	req.Header.Set("Anthropic-Version", "2023-06-01")
	req.Header.Set("Anthropic-Beta", "example")
	w = httptest.NewRecorder()
	api.engine.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.JSONEq(t, `{"input_tokens":138}`, w.Body.String())
	require.Empty(t, w.Header().Get("Via"))
	require.NotEqual(t, "another-gateway", w.Header().Get("X-New-Api-Version"))
	require.NotEmpty(t, w.Header().Get(common.RequestIdKey))
	require.EqualValues(t, 1, calls.Load())
	got := <-seen
	require.Equal(t, countPath+"?beta=true", got.path)
	require.Equal(t, ch.Key, got.header.Get("X-Api-Key"))
	require.Empty(t, got.header.Get("Authorization"))
	require.Equal(t, "example", got.header.Get("Anthropic-Beta"))
	require.Equal(t, "2023-06-01", got.header.Get("Anthropic-Version"))
	require.Equal(t, "claude-test", gjson.Get(got.body, "model").Str)
	require.Equal(t, "prefix\ninstruction", gjson.Get(got.body, "system").Str)
	require.False(t, gjson.Get(got.body, "max_tokens").Exists())
	require.False(t, gjson.Get(got.body, "stream").Exists())
	for _, key := range []string{"messages", "tools", "custom_beta"} {
		require.Equal(t, gjson.Get(countBody, key).Raw, gjson.Get(got.body, key).Raw)
	}
	_, capture := service.ContentLogProtocolForRelay(types.RelayFormatClaude, countPath)
	require.False(t, capture)

	ch.Type = constant.ChannelTypeNewAPI
	ch.BaseURL = common.GetPointer(*ch.BaseURL + "/gateway/v1/")
	ch.SetSetting(dto.ChannelSettings{PassThroughBodyEnabled: true})
	require.NoError(t, model.DB.Save(&ch).Error)
	root, owner := api.user("root"), api.user("owner")
	ent := api.org(root, "count tenant", owner)
	api.ok(root.Id, common.RoleRootUser, http.MethodPost, "/api/enterprise/admin/enterprises/"+strconv.Itoa(ent)+"/credit", map[string]any{"amount": 100000, "voucher": "BANK-COUNT"})
	api.join(ent, owner, user, model.EnterpriseRoleMember, 50000)
	enterprise := api.token(user, "tenant", model.TokenPayerEnterprise, nil)
	w = api.relayCall(enterprise, "POST", countPath, countBody)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.EqualValues(t, 2, calls.Load())
	got = <-seen
	require.Equal(t, "/gateway"+countPath, got.path)
	require.Equal(t, "Bearer "+ch.Key, got.header.Get("Authorization"))
	require.Equal(t, countBody, got.body)
	require.Equal(t, 123456, api.personalQuota(user))
	var rows int64
	require.NoError(t, model.DB.Model(&model.Log{}).Where("type = ?", model.LogTypeConsume).Count(&rows).Error)
	require.Zero(t, rows)
	require.NoError(t, model.DB.Model(&model.EnterpriseReservation{}).Count(&rows).Error)
	require.Zero(t, rows)
}

func TestClaudeCountTokensFallbackAndErrors(t *testing.T) {
	api := setupEnterpriseAPI(t, true)
	api.engine.Use(middleware.RequestId())
	oldRetries := common.RetryTimes
	common.RetryTimes = 1
	t.Cleanup(func() { common.RetryTimes = oldRetries })
	// Use an explicit queue so the HTTP server never shares mutable response
	// settings with the requesting goroutine.
	type response struct {
		status int
		body   string
	}
	answers := make(chan response, 32)
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != countPath {
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			w.WriteHeader(500)
			return
		}
		select {
		case ans := <-answers:
			w.Header().Set("Location", "/v1/messages")
			w.Header().Set("Retry-After", "7")
			w.Header().Set("Via", "private")
			w.WriteHeader(ans.status)
			_, _ = io.WriteString(w, ans.body)
		default:
			t.Error("unexpected retry")
			w.WriteHeader(500)
		}
	})
	user := api.user("counter")
	token := api.token(user, "count", model.TokenPayerPersonal, nil)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = 1").Updates(map[string]any{"type": constant.ChannelTypeAnthropic, "priority": 100, "model_mapping": `{"model-a":"first"}`}).Error)
	require.NoError(t, model.DB.Model(&model.Ability{}).Where("channel_id = 1").Update("priority", 100).Error)
	used := make(chan string, 8)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		used <- r.URL.Path + " " + r.Header.Get("X-Api-Key") + " " + gjson.GetBytes(b, "model").Str
		_, _ = io.WriteString(w, `{"input_tokens":0}`)
	}))
	t.Cleanup(other.Close)
	ch := model.Channel{Id: 2, Name: "fallback", Type: constant.ChannelTypeAnthropic, Group: "default", Models: "model-a", BaseURL: &other.URL, Key: "second-key", Status: common.ChannelStatusEnabled, Priority: common.GetPointer[int64](10), ModelMapping: common.GetPointer(`{"model-a":"second"}`)}
	require.NoError(t, model.DB.Create(&ch).Error)
	require.NoError(t, model.DB.Create(&model.Ability{ChannelId: 2, Group: "default", Model: "model-a", Enabled: true, Priority: ch.Priority, Weight: 100}).Error)
	for _, status := range []int{404, 405, 501} {
		answers <- response{status, `{"error":{"type":"not_found_error","message":"unsupported"}}`}
		w := api.relayCall(token, "POST", countPath, countBody)
		require.Equal(t, 200, w.Code, w.Body.String())
		require.JSONEq(t, `{"input_tokens":0}`, w.Body.String())
		require.Len(t, used, 1)
		require.Equal(t, countPath+" second-key second", <-used)
	}
	require.EqualValues(t, 3, calls.Load())
	require.NoError(t, model.DB.Model(token).Updates(map[string]any{"channel_limits_enabled": true, "channel_limits": "1"}).Error)
	answers <- response{404, `{"error":{"type":"not_found_error","message":"unsupported"}}`}
	w := api.relayCall(token, "POST", countPath, countBody)
	require.Equal(t, 404, w.Code, w.Body.String())
	require.Equal(t, "not_found_error", gjson.Get(w.Body.String(), "error.type").Str)
	require.Empty(t, used)
	require.NoError(t, model.DB.Model(token).Update("channel_limits_enabled", false).Error)
	common.RetryTimes = 0
	answers <- response{404, `{"error":{"type":"not_found_error","message":"unsupported"}}`}
	w = api.relayCall(token, "POST", countPath, countBody)
	require.Equal(t, 404, w.Code, w.Body.String())
	require.Empty(t, used)
	common.RetryTimes = 1

	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   int
		kind   string
	}{
		{"bad request", 400, `{"type":"error","error":{"type":"invalid_request_error","message":"private-provider"}}`, 400, "invalid_request_error"},
		{"rate limit", 429, `{"error":{"type":"rate_limit_error","message":"private-provider"}}`, 429, "rate_limit_error"},
		{"redirect", 307, "", 502, "api_error"},
		{"no count", 200, `{"usage":{"input_tokens":123}}`, 502, "api_error"},
		{"wrong field", 200, `{"INPUT_TOKENS":123}`, 502, "api_error"},
		{"generation", 200, `{"type":"message","input_tokens":123,"content":[]}`, 502, "api_error"},
		{"negative", 200, `{"input_tokens":-3}`, 502, "api_error"},
		{"fraction", 200, `{"input_tokens":1.5}`, 502, "api_error"},
		{"string", 200, `{"input_tokens":"6"}`, 502, "api_error"},
		{"embedded error", 200, `{"input_tokens":123,"error":{"message":"private-provider"}}`, 502, "api_error"},
		{"malformed", 200, `{"input_tokens":5}{}`, 502, "api_error"},
		{"oversize", 200, strings.Repeat(" ", 65536) + `{"input_tokens":5}`, 502, "api_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := calls.Load()
			answers <- response{tc.status, tc.body}
			w := api.relayCall(token, "POST", countPath, countBody)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			require.Equal(t, "error", gjson.Get(w.Body.String(), "type").Str)
			require.Equal(t, tc.kind, gjson.Get(w.Body.String(), "error.type").Str)
			require.NotContains(t, w.Body.String(), "private-provider")
			require.Empty(t, w.Header().Get("Location"))
			require.Empty(t, w.Header().Get("Via"))
			if tc.status == 429 {
				require.Equal(t, "7", w.Header().Get("Retry-After"))
			}
			require.Equal(t, start+1, calls.Load())
			require.Empty(t, used)
		})
	}
}

func TestClaudeCountTokensCapacity(t *testing.T) {
	api := setupEnterpriseAPI(t, true)
	t.Setenv("CHANNEL_CONCURRENCY_ENABLED", "")
	settings := operation_setting.GetChannelConcurrencySetting()
	previous := *settings
	settings.Enabled = true
	settings.WaitTimeoutMs = 1
	settings.PollIntervalMs = 1
	t.Cleanup(func() { *settings = previous })

	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		if n, err := middleware.QueryChannelConcurrency(1); err != nil || n != 1 {
			t.Errorf("expected one active count, got %d, err %v", n, err)
		}
		w.WriteHeader(http.StatusBadRequest)
	})
	token := api.token(api.user("counter"), "count", model.TokenPayerPersonal, nil)
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = 1").Updates(map[string]any{
		"type": constant.ChannelTypeNewAPI, "setting": `{"max_concurrency":1}`,
	}).Error)

	release, ok := middleware.TryAcquireChannelSlot(1, 1)
	require.True(t, ok)
	w := api.relayCall(token, "POST", countPath, countBody)
	release()
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	require.NotEmpty(t, w.Header().Get("Retry-After"))
	require.Zero(t, calls.Load())

	w = api.relayCall(token, "POST", countPath, countBody)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.EqualValues(t, 1, calls.Load())
	n, err := middleware.QueryChannelConcurrency(1)
	require.NoError(t, err)
	require.Zero(t, n)
}
