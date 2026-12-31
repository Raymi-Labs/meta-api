package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	openaichannel "github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
)

func installResponsesCacheTestRules(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	oldDB, oldMap := model.DB, common.OptionMap
	model.DB, common.OptionMap = db, map[string]string{}
	t.Cleanup(func() {
		raw := oldMap[model.ResponsesPromptCacheKeyOption]
		if raw == "" {
			raw = "[]"
		}
		require.NoError(t, model.UpdateOption(model.ResponsesPromptCacheKeyOption, raw))
		model.DB, common.OptionMap = oldDB, oldMap
		_ = sqlDB.Close()
	})
	require.NoError(t, model.UpdateOption(model.ResponsesPromptCacheKeyOption, `[
        {"token_id":7,"channel_ids":[41,42],"group":"group A","model":"gpt-5"},
        {"token_id":8,"channel_ids":[41],"group":"group A","model":"gpt-5"}
    ]`))
}

func TestResponsesPromptCacheKeyOutboundOnly(t *testing.T) {
	installResponsesCacheTestRules(t)
	service.InitHttpClient()
	bodies := make(chan string, 8)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		bodies <- string(payload)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_encrypted_content","type":"invalid_request_error","message":"test rejection"}}`))
	}))
	t.Cleanup(upstream.Close)
	c := newResponsesRecoveryContext(t)
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelId, 41)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, upstream.URL)
	common.SetContextKey(c, constant.ContextKeyChannelKey, "test-key")
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5")
	common.SetContextKey(c, constant.ContextKeyAutoGroup, "group A")
	const first = `{"role":"user","content":"Find this particular parcel in the test fixture and then use the lookup tool to retrieve its label."}`
	req := &dto.OpenAIResponsesRequest{Model: "gpt-5", Stream: true, Input: []byte("[" + first + "]")}
	info := &relaycommon.RelayInfo{
		TokenId: 7, UsingGroup: "default", RelayMode: relayconstant.RelayModeResponses,
		RelayFormat: types.RelayFormatOpenAI, RequestURLPath: "/v1/responses", OriginModelName: "gpt-5", Request: req,
	}
	send := func() string {
		err := ResponsesHelper(c, info)
		require.NotNil(t, err)
		require.Equal(t, http.StatusBadRequest, err.StatusCode)
		select {
		case body := <-bodies:
			return body
		default:
			t.Fatal("missing outbound request")
			return ""
		}
	}
	original := send()
	firstKey := gjson.Get(original, "prompt_cache_key").String()
	require.Regexp(t, "^[a-f0-9]{64}$", firstKey)
	require.Empty(t, req.PromptCacheKey)
	require.Equal(t, "first_user", info.ResponsesPromptCacheKeySource)
	req.Input = []byte("[" + first + `,{"type":"reasoning","encrypted_content":"test-opaque-value"},{"type":"function_call","call_id":"call_1","name":"lookup","arguments":"{}"},{"type":"function_call_output","call_id":"call_1","output":"BLUE"}]`)
	req.Stream = false
	common.SetContextKey(c, constant.ContextKeyChannelId, 42)
	follow := send()
	require.Equal(t, firstKey, gjson.Get(follow, "prompt_cache_key").String())
	require.JSONEq(t, string(req.Input), gjson.Get(follow, "input").Raw)
	require.Empty(t, req.PromptCacheKey)
	body, err := buildResponsesRequestBody(c, info, &openaichannel.Adaptor{}, req, true)
	require.NoError(t, err)
	data, err := io.ReadAll(body)
	require.NoError(t, err)
	require.Equal(t, firstKey, gjson.GetBytes(data, "prompt_cache_key").String())
	common.SetContextKey(c, constant.ContextKeyChannelId, 43)
	require.False(t, gjson.Get(send(), "prompt_cache_key").Exists())
	require.Empty(t, info.ResponsesPromptCacheKeySource)
	common.SetContextKey(c, constant.ContextKeyChannelId, 41)
	req.PromptCacheKey = []byte(`"client-value"`)
	require.Equal(t, "client-value", gjson.Get(send(), "prompt_cache_key").String())
	require.Empty(t, info.ResponsesPromptCacheKeySource)
}

func TestResponsesPromptCacheKeyScopeAndSeeds(t *testing.T) {
	installResponsesCacheTestRules(t)
	c := newResponsesRecoveryContext(t)
	req := &dto.OpenAIResponsesRequest{Model: "gpt-5", Input: []byte(`"ok"`)}
	info := &relaycommon.RelayInfo{
		TokenId: 7, UsingGroup: "group A", OriginModelName: "gpt-5", RelayMode: relayconstant.RelayModeResponses,
		Request: req, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 41},
	}
	key := func() string {
		out := *req
		service.ApplyResponsesPromptCacheKey(c, info, &out)
		return string(out.PromptCacheKey)
	}
	require.Empty(t, key())
	req.Instructions = []byte(`"` + strings.Repeat("shared", 500) + `"`)
	req.Metadata = []byte(`{"user_id":"one-user"}`)
	require.Empty(t, key())
	c.Request.Header.Set("X-Session-Id", "session-a")
	fromSession := key()
	require.NotEmpty(t, fromSession)
	require.NotContains(t, fromSession, "session-a")
	req.Input = []byte(`"` + strings.Repeat("x", 90) + `"`)
	require.Equal(t, fromSession, key())
	c.Request.Header.Del("X-Session-Id")
	req.Metadata = []byte(`{"session_id":"session-a"}`)
	require.Equal(t, fromSession, key())
	req.Metadata = nil
	req.Conversation = []byte(`{"id":"session-a"}`)
	require.Equal(t, fromSession, key())
	req.Conversation = []byte(`"session-b"`)
	require.NotEqual(t, fromSession, key())
	req.Conversation = nil
	a := key()
	require.NotEmpty(t, a)
	info.TokenId = 8
	require.NotEmpty(t, key())
	require.NotEqual(t, a, key())
	info.TokenId = 9
	require.Empty(t, key())
	info.TokenId = 7
	req.Input = []byte(`[{"role":"user","content":[{"type":"input_text","text":"` + strings.Repeat("x", 90) + `"}]}]`)
	require.Equal(t, a, key())
	req.Input = []byte(`"` + strings.Repeat("y", 90) + `"`)
	require.NotEqual(t, a, key())
	req.PreviousResponseID = "resp_prev"
	require.Empty(t, key())
	req.PreviousResponseID = ""
	for _, v := range []string{`""`, `null`, `"keep"`} {
		req.PromptCacheKey = []byte(v)
		require.Equal(t, v, key())
	}
	req.PromptCacheKey = nil
	info.IsChannelTest = true
	require.Empty(t, key())
	info.IsChannelTest = false
	info.ChannelSetting.PassThroughBodyEnabled = true
	require.Empty(t, key())
	info.ChannelSetting.PassThroughBodyEnabled = false
	common.SetContextKey(c, constant.ContextKeyAutoGroup, "other")
	require.Empty(t, key())
	common.SetContextKey(c, constant.ContextKeyAutoGroup, "group A")
	info.RelayMode = relayconstant.RelayModeResponsesCompact
	require.Empty(t, key())
	info.RelayMode = relayconstant.RelayModeResponses
	c.Request.URL.Path = "/v1/chat/completions"
	require.Empty(t, key())
	c.Request.URL.Path = "/v1/responses"
	req.Model = "gpt-other"
	require.Empty(t, key())
	req.Model = "gpt-5"
	require.NotEmpty(t, key())
	require.NoError(t, model.UpdateOption(model.ResponsesPromptCacheKeyOption, "[]"))
	require.Empty(t, key())
}
