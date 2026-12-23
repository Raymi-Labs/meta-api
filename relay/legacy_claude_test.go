package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestLegacyClaudeAdaptersRejectUnsupportedConversion(t *testing.T) {
	global := model_setting.GetGlobalSettings()
	oldPass, oldPolicy := global.PassThroughRequestEnabled, global.ChatCompletionsToResponsesPolicy
	t.Cleanup(func() {
		global.PassThroughRequestEnabled, global.ChatCompletionsToResponsesPolicy = oldPass, oldPolicy
	})
	global.PassThroughRequestEnabled = false
	global.ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	chat, _ := gin.CreateTestContext(httptest.NewRecorder())
	chat.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	for _, channelType := range []int{
		constant.ChannelTypeCohere, constant.ChannelTypeBaidu, constant.ChannelTypeMokaAI,
		constant.ChannelTypePaLM, constant.ChannelTypeTencent, constant.ChannelTypeZhipu,
		constant.ChannelTypeXunfei, constant.ChannelCloudflare, constant.ChannelTypeJina,
		constant.ChannelTypeMistral, constant.ChannelTypeDify,
	} {
		t.Run(constant.GetChannelTypeName(channelType), func(t *testing.T) {
			api, ok := common.ChannelType2APIType(channelType)
			require.True(t, ok)
			adaptor := GetAdaptor(api)
			require.NotNil(t, adaptor)
			converted, err := adaptor.ConvertClaudeRequest(ctx, &relaycommon.RelayInfo{}, &dto.ClaudeRequest{})
			require.Nil(t, converted)
			require.Error(t, err)
			wrapped := types.NewError(err, types.ErrorCodeConvertRequestFailed)
			require.Equal(t, http.StatusBadRequest, wrapped.StatusCode)
			require.Equal(t, types.ErrorCode("unsupported_endpoint"), wrapped.GetErrorCode())
			require.True(t, types.IsSkipRetryError(wrapped))

			ch := &model.Channel{Type: channelType}
			require.Nil(t, service.ChannelInputCapabilityError(chat, ch, "alias"))
			rejection := service.ChannelInputCapabilityError(ctx, ch, "alias")
			require.NotNil(t, rejection)
			require.Equal(t, wrapped.Error(), rejection.Error())
			ch.SetSetting(dto.ChannelSettings{PassThroughBodyEnabled: true})
			require.Nil(t, service.ChannelInputCapabilityError(ctx, ch, "alias"))
			ch.SetSetting(dto.ChannelSettings{ChatCompletionsToResponsesMode: dto.ChatCompletionsToResponsesModeEnabled})
			bridgeErr := service.ChannelInputCapabilityError(ctx, ch, "alias")
			if channelType == constant.ChannelCloudflare {
				require.Nil(t, bridgeErr)
			} else {
				require.NotNil(t, bridgeErr)
			}
		})
	}
	for _, channelType := range []int{constant.ChannelTypeBaiduV2, constant.ChannelTypeZhipu_v4} {
		require.Nil(t, service.ChannelInputCapabilityError(ctx, &model.Channel{Type: channelType}, "alias"))
	}
	invalid := `{"pass_through_body_enabled":true,"chat_completions_to_responses_mode":42}`
	ch := &model.Channel{Type: constant.ChannelTypeDify, Setting: &invalid}
	require.NotNil(t, service.ChannelInputCapabilityError(ctx, ch, "alias"))
	require.Same(t, &invalid, ch.Setting)
	global.PassThroughRequestEnabled = true
	require.Nil(t, service.ChannelInputCapabilityError(ctx, ch, "alias"))
}

func TestCloudflareClaudeResponsesBridge(t *testing.T) {
	global := model_setting.GetGlobalSettings()
	oldPass, oldPolicy := global.PassThroughRequestEnabled, global.ChatCompletionsToResponsesPolicy
	t.Cleanup(func() {
		global.PassThroughRequestEnabled, global.ChatCompletionsToResponsesPolicy = oldPass, oldPolicy
	})
	global.PassThroughRequestEnabled = false
	global.ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{
		Enabled: true, ChannelIDs: []int{123}, ModelPatterns: []string{"^alias$"},
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	mapping := `{"alias":"gpt-5"}`
	ctx.Set("model_mapping", mapping)
	for _, tc := range []struct {
		id        int
		requested string
		mode      dto.ChatCompletionsToResponsesMode
		want      bool
	}{
		{123, "alias", dto.ChatCompletionsToResponsesModeInherit, true},
		{123, "other", dto.ChatCompletionsToResponsesModeInherit, false},
		{124, "alias", dto.ChatCompletionsToResponsesModeInherit, false},
		{123, "alias", dto.ChatCompletionsToResponsesModeDisabled, false},
		{124, "other", dto.ChatCompletionsToResponsesModeEnabled, true},
	} {
		ch := &model.Channel{Id: tc.id, Type: constant.ChannelCloudflare, ModelMapping: &mapping}
		ch.SetSetting(dto.ChannelSettings{ChatCompletionsToResponsesMode: tc.mode})
		info := &relaycommon.RelayInfo{
			OriginModelName: tc.requested,
			ChannelMeta: &relaycommon.ChannelMeta{
				ChannelId: ch.Id, ChannelType: ch.Type, ChannelSetting: ch.GetSetting(), UpstreamModelName: "gpt-5",
			},
		}
		require.Equal(t, tc.want, shouldUseResponsesBridgeForClaude(info), "%+v", tc)
		require.Equal(t, tc.want, service.ChannelInputCapabilityError(ctx, ch, tc.requested) == nil, "%+v", tc)
	}

	service.InitHttpClient()
	resp := newResponsesRetryNonStreamSuccessHTTPResponse(t, "bridge-ok")
	defer resp.Body.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/client/v4/accounts/acct/ai/v1/responses" {
			http.NotFound(w, r)
			return
		}
		var upstream dto.OpenAIResponsesRequest
		if err := common.DecodeJson(r.Body, &upstream); err != nil || upstream.Model != "gpt-5" {
			http.Error(w, "expected mapped Responses model", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.Copy(w, resp.Body)
	}))
	defer server.Close()
	request := &dto.ClaudeRequest{Model: "alias", MaxTokens: 10, Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeChatCompletions, RelayFormat: types.RelayFormatClaude,
		OriginModelName: request.Model, Request: request,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelId: 123, ChannelType: constant.ChannelCloudflare, ChannelBaseUrl: server.URL,
			ApiVersion: "acct", ApiType: constant.APITypeCloudflare,
		},
	}
	mapped := *request
	require.NoError(t, helper.ModelMappedHelper(ctx, info, &mapped))
	require.True(t, shouldUseResponsesBridgeForClaude(info))
	chat, err := service.ClaudeToOpenAIRequestForProtocol(ctx, mapped, info, "responses")
	require.NoError(t, err)
	usage, bridgeErr := chatCompletionsViaResponses(ctx, info, GetAdaptor(info.ApiType), chat)
	require.Nil(t, bridgeErr)
	require.NotNil(t, usage)
	require.Contains(t, recorder.Body.String(), "bridge-ok")
	require.Contains(t, recorder.Body.String(), `"type":"message"`)
}
