package controller

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestNewAPINativeTextRelay(t *testing.T) {
	db := useControllerCapacityTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Log{}, &model.ContentSafetyViolation{}, &model.PulseWalletReservation{}, &model.PulseFundingLedger{}))
	oldRedis, oldCount, oldBatch, oldConsume, oldSQLite := common.RedisEnabled, constant.CountToken, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite
	common.RedisEnabled, constant.CountToken, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite = false, false, false, true, true
	t.Cleanup(func() {
		common.RedisEnabled, constant.CountToken, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite = oldRedis, oldCount, oldBatch, oldConsume, oldSQLite
	})
	user := model.User{Id: 992461, Username: "native-protocol-test", Quota: 1000000, Status: common.UserStatusEnabled}
	token := model.Token{Id: 992462, UserId: user.Id, Key: "native-fixture", RemainQuota: 1000000, Status: common.TokenStatusEnabled}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&token).Error)
	oldRatio := ratio_setting.ModelRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"alias":1,"claude-opus-5-5":1}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio)) })
	service.InitTokenEncoders()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	for _, protocol := range []types.RelayFormat{types.RelayFormatOpenAI, types.RelayFormatClaude} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", protocol, stream), func(t *testing.T) {
				chat := protocol == types.RelayFormatOpenAI
				path := "/v1/messages?beta=true"
				params := `"thinking":{"type":"adaptive"},"output_config":{"effort":"high"},"tools":[{"name":"lookup","input_schema":{"type":"object"}}]`
				usage := `{"input_tokens":11,"output_tokens":7,"cache_read_input_tokens":3}`
				reply := `{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"tool_use","id":"tool_1","name":"lookup","input":{}}],"stop_reason":"tool_use","usage":` + usage + `}`
				if chat {
					path = "/v1/chat/completions"
					params = `"reasoning_effort":"high","tools":[{"type":"function","function":{"name":"lookup","parameters":{"type":"object"}}}]`
					usage = `{"prompt_tokens":11,"completion_tokens":7,"total_tokens":18,"prompt_tokens_details":{"cached_tokens":3}}`
					reply = `{"id":"chat_1","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"type":"function","id":"tool_1","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":` + usage + `}`
				}
				if stream && chat {
					params += `,"stream_options":{"include_usage":true}`
				}
				type captured struct {
					url     string
					headers http.Header
					body    []byte
				}
				capturedRequests := make(chan captured, 4)
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, _ := io.ReadAll(r.Body)
					capturedRequests <- captured{r.URL.RequestURI(), r.Header.Clone(), b}
					if !stream {
						w.Header().Set("Content-Type", "application/json")
						fmt.Fprint(w, reply)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					if chat {
						fmt.Fprint(w, "data: "+strings.Replace(reply, `"message":`, `"delta":`, 1)+"\n\ndata: [DONE]\n\n")
					} else {
						fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: %s\n\ndata: %s\n\n",
							`{"type":"message_start","message":{"id":"msg_1","model":"claude-opus-5-5","usage":`+usage+`}}`,
							`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tool_1","name":"lookup","input":{}}}`,
							`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`, `{"type":"message_stop"}`)
					}
				}))
				defer server.Close()
				ch := model.Channel{Id: 992460, Name: "native", Type: constant.ChannelTypeNewAPI, Status: common.ChannelStatusEnabled, Key: "upstream-test", BaseURL: common.GetPointer(server.URL + "/gateway/v1/"), ModelMapping: common.GetPointer(`{"alias":"claude-opus-5-5"}`)}
				// A migrated channel may still carry its previous bridge override.
				ch.SetSetting(dto.ChannelSettings{ChatCompletionsToResponsesMode: dto.ChatCompletionsToResponsesModeEnabled})
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest("POST", path, strings.NewReader(fmt.Sprintf(`{"model":"alias","messages":[{"role":"user","content":"OK"}],"max_tokens":64,"stream":%t,%s}`, stream, params)))
				c.Request.Header.Set("Content-Type", "application/json")
				c.Request.Header.Set("Authorization", "Bearer client-test")
				c.Request.Header.Set("X-Api-Key", "client-test")
				c.Request.Header.Set("Anthropic-Beta", "tools-fixture")
				c.Request.Header.Set("Anthropic-Version", "2023-06-01")
				requestID := fmt.Sprintf("native-%s-%t", protocol, stream)
				c.Set(common.RequestIdKey, requestID)
				common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
				common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
				common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
				common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
				require.Nil(t, middleware.SetupContextForSelectedChannel(c, &ch, "alias"))
				Relay(c, protocol)
				common.CleanupBodyStorage(c)
				require.Equal(t, 200, w.Code, w.Body.String())
				var logs []model.Log
				require.NoError(t, db.Where("request_id = ? AND type = ?", requestID, model.LogTypeConsume).Find(&logs).Error)
				require.Len(t, logs, 1)
				require.Equal(t, 7, logs[0].CompletionTokens)
				require.EqualValues(t, 3, gjson.Get(logs[0].Other, "cache_tokens").Int())
				require.Positive(t, logs[0].Quota)
				require.Len(t, capturedRequests, 1)
				got := <-capturedRequests
				require.Equal(t, "/gateway"+path, got.url)
				require.Equal(t, "Bearer upstream-test", got.headers.Get("Authorization"))
				require.Equal(t, "claude-opus-5-5", gjson.GetBytes(got.body, "model").String())
				require.Contains(t, w.Body.String(), "tool_1")
				if chat {
					require.Empty(t, got.headers.Get("X-Api-Key"))
					require.Equal(t, "high", gjson.GetBytes(got.body, "reasoning_effort").String())
					require.False(t, gjson.GetBytes(got.body, "thinking").Exists())
					require.Equal(t, "lookup", gjson.GetBytes(got.body, "tools.0.function.name").String())
					require.Contains(t, w.Body.String(), `"completion_tokens":7`)
					if stream {
						require.Contains(t, w.Body.String(), "[DONE]")
						require.True(t, gjson.GetBytes(got.body, "stream_options.include_usage").Bool())
					}
				} else {
					require.Equal(t, "upstream-test", got.headers.Get("X-Api-Key"))
					require.Equal(t, "tools-fixture", got.headers.Get("Anthropic-Beta"))
					require.Equal(t, "adaptive", gjson.GetBytes(got.body, "thinking.type").String())
					require.Equal(t, "high", gjson.GetBytes(got.body, "output_config.effort").String())
					require.Equal(t, "lookup", gjson.GetBytes(got.body, "tools.0.name").String())
					require.Contains(t, w.Body.String(), `"output_tokens":7`)
					if stream {
						require.Contains(t, w.Body.String(), "message_stop")
					}
				}
			})
		}
	}
}
