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
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func chatCacheTestRequest(t *testing.T, body string) (*gin.Context, *relaycommon.RelayInfo, *dto.GeneralOpenAIRequest) {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
	common.SetContextKey(c, constant.ContextKeyChannelId, 41)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-5")
	common.SetContextKey(c, constant.ContextKeyAutoGroup, "group A")
	req, err := helper.GetAndValidateTextRequest(c, relayconstant.RelayModeChatCompletions)
	require.NoError(t, err)
	info := &relaycommon.RelayInfo{
		TokenId: 7, UsingGroup: "default", RelayMode: relayconstant.RelayModeChatCompletions,
		RelayFormat: types.RelayFormatOpenAI, RequestURLPath: c.Request.URL.Path, OriginModelName: req.Model, Request: req,
	}
	info.InitChannelMeta(c)
	return c, info, req
}

func TestChatPromptCacheKeyOutboundOnly(t *testing.T) {
	installPromptCacheTestRules(t, model.ChatPromptCacheKeyOption)
	service.InitHttpClient()
	type attempt struct{ path, body string }
	sent := make(chan attempt, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent <- attempt{r.URL.Path, string(body)}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"type":"invalid_request_error","message":"fixture refusal"}}`)
	}))
	defer server.Close()
	c, info, req := chatCacheTestRequest(t, `{"model":"gpt-5","stream":true,"messages":[{"role":"user","content":"`+strings.Repeat("abc", 1200)+`"}]}`)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, server.URL)
	common.SetContextKey(c, constant.ContextKeyChannelKey, "fixture")
	send := func(id int, path string) gjson.Result {
		common.SetContextKey(c, constant.ContextKeyChannelId, id)
		err := TextHelper(c, info)
		require.NotNil(t, err)
		require.Equal(t, http.StatusBadRequest, err.StatusCode, err)
		select {
		case a := <-sent:
			require.Equal(t, path, a.path)
			require.Equal(t, req.Stream, gjson.Get(a.body, "stream").Bool())
			return gjson.Get(a.body, "prompt_cache_key")
		default:
			t.Fatal("missing outbound request")
			return gjson.Result{}
		}
	}
	const chat = "/v1/chat/completions"
	first := send(41, chat).String()
	require.Regexp(t, "^[a-f0-9]{64}$", first)
	require.Empty(t, req.PromptCacheKey)
	require.Equal(t, "first_user", info.ChatPromptCacheKeySource)
	req.Stream = false
	require.Equal(t, first, send(42, chat).String())
	require.False(t, send(43, chat).Exists())
	require.Empty(t, info.ChatPromptCacheKeySource)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{ChatCompletionsToResponsesMode: dto.ChatCompletionsToResponsesModeEnabled})
	require.Equal(t, first, send(41, "/v1/responses").String())
	require.Empty(t, req.PromptCacheKey)
	for _, key := range []string{`"  client  "`, `""`, `null`} {
		req.PromptCacheKey = []byte(key)
		require.Equal(t, key, send(41, "/v1/responses").Raw)
		require.Empty(t, info.ChatPromptCacheKeySource)
	}
}

func TestChatPromptCacheKeyScopeAndSeeds(t *testing.T) {
	installPromptCacheTestRules(t, model.ChatPromptCacheKeyOption)
	const prefix = `{"model":"gpt-5","messages":[`
	const short = `{"role":"user","content":"hi"}`
	long := strings.Repeat("text", 700)
	system := `{"role":"developer","content":"` + long + `"}`
	user := `{"role":"user","content":[{"type":"text","text":"` + long + `"}]}`
	get := func(messages, extra, session string) string {
		c, info, req := chatCacheTestRequest(t, prefix+messages+`]`+extra+`}`)
		c.Request.Header.Set("X-Session-Id", session)
		out := *req
		service.ApplyChatPromptCacheKey(c, info, &out)
		return string(out.PromptCacheKey)
	}
	k := get(system+","+short, "", "")
	require.NotEmpty(t, k)
	require.Equal(t, k, get(system+","+user, `,"stream":true`, ""))
	require.NotEqual(t, k, get(strings.Replace(system, "text", "diff", 1)+","+short, "", ""))
	u := get(user, "", "")
	require.NotEmpty(t, u)
	require.Equal(t, u, get(strings.Replace(user, long, long+" changing suffix", 1), "", ""))
	require.Equal(t, u, get(user+`,{"role":"assistant","content":"ok"},`+short, "", ""))
	require.NotEqual(t, u, get(strings.Replace(user, "text", "diff", 1), "", ""))
	require.Empty(t, get(short, `,"metadata":{"user_id":"not-a-session"}`, ""))
	require.Empty(t, get(`{"role":"assistant","content":"a"},`+user, "", ""))
	require.Empty(t, get(strings.Replace(user, `[{`, `[{"type":"image_url","image_url":{"url":"test"}},{`, 1), "", ""))
	for _, key := range []string{`"client"`, `""`, `null`} {
		require.Equal(t, key, get(user, `,"prompt_cache_key":`+key, "s"))
	}
	s := get(short, "", "s")
	require.NotEmpty(t, s)
	require.Equal(t, s, get(user, `,"session_id":"s"`, ""))
	require.Equal(t, s, get(user, `,"conversation":{"id":"s"}`, ""))
	require.Equal(t, s, get(user, `,"metadata":{"session_id":"other"}`, "s"))
	require.Equal(t, s, get(short, `,"metadata":{"conversation_id":"s"}`, ""))
	require.NotEqual(t, s, get(short, "", "s2"))
	c, info, req := chatCacheTestRequest(t, prefix+short+`]}`)
	c.Request.Header.Set("Session_id", "s")
	key := func() string {
		out := *req
		service.ApplyChatPromptCacheKey(c, info, &out)
		return string(out.PromptCacheKey)
	}
	require.Equal(t, s, key())
	info.TokenId = 8
	require.NotEmpty(t, key())
	require.NotEqual(t, s, key())
	info.TokenId = 9
	require.Empty(t, key())
	info.TokenId = 7
	common.SetContextKey(c, constant.ContextKeyAutoGroup, "group B")
	require.Empty(t, key())
	common.SetContextKey(c, constant.ContextKeyAutoGroup, "group A")
	info.ChannelSetting.PassThroughBodyEnabled = true
	require.Empty(t, key())
	info.ChannelSetting.PassThroughBodyEnabled = false
	info.IsChannelTest = true
	require.Empty(t, key())
	info.IsChannelTest = false
	info.ChannelType = constant.ChannelTypeAnthropic
	require.Empty(t, key())
	info.ChannelType = constant.ChannelTypeAzure
	require.Equal(t, s, key())
	req.Model = "other"
	require.Empty(t, key())
	info.OriginModelName = "other"
	require.Empty(t, key())
	require.NoError(t, model.UpdateOption(model.ChatPromptCacheKeyOption, `[{"token_id":7,"channel_ids":[41],"group":"group A","model":"other"}]`))
	require.NotEmpty(t, key())
	require.NotEqual(t, s, key())
	c.Request.URL.Path = "/pg/chat/completions"
	require.Empty(t, key())
	c.Request.URL.Path = "/v1/chat/completions"
	require.NoError(t, model.UpdateOption(model.ChatPromptCacheKeyOption, "[]"))
	require.Empty(t, key())
}
