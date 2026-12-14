package controller

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRelayChatOverloadAfterHeartbeat(t *testing.T) {
	if runRelayMatrixInSubprocess(t) {
		return
	}
	db := useRelayMatrixProcessDB(t)
	service.InitTokenEncoders()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken = true, false, false
	common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite = false, true, true
	general := operation_setting.GetGeneralSetting()
	general.PingIntervalEnabled, general.PingIntervalSeconds = true, 1
	const path = "/v1/chat/completions"
	const initial = 1_000_000
	const overloadBody = `{"error":{"message":"Our servers are currently overloaded. Please try again later.","type":"server_error","code":null}}`
	const overload = "data: " + overloadBody + "\n\n"
	for index, scenario := range []struct {
		name          string
		retries       int
		beforeHeaders bool
		noBackup      bool
		backupFailure string
		fixed         bool
		store         bool
		firstDelta    string
		wantBackup    bool
	}{
		{name: "waiting_for_headers", retries: 1, beforeHeaders: true, wantBackup: true},
		{name: "reading_stream", retries: 1, wantBackup: true},
		{name: "exhausted", retries: 1, backupFailure: "stream", wantBackup: true},
		{name: "backup_http_error", retries: 1, backupFailure: "http", wantBackup: true},
		{name: "no_candidate", retries: 5, noBackup: true},
		{name: "disabled"},
		{name: "fixed_channel", retries: 1, fixed: true},
		{name: "stored_request", retries: 1, store: true},
		{name: "assistant_role", retries: 1, firstDelta: `"role":"assistant"`},
		{name: "partial_output", retries: 1, firstDelta: `"content":"partial"`},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			resetRelayMatrixFixture(t, db)
			common.RetryTimes = scenario.retries
			modelName := "chat-overload-" + scenario.name
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(fmt.Sprintf(`{%q:1}`, modelName)))
			user := &model.User{Id: 998201, Username: "overload", Quota: initial, Status: common.UserStatusEnabled}
			token := &model.Token{Id: 998202, UserId: user.Id, Key: "overload-fixture", RemainQuota: initial, Status: common.TokenStatusEnabled}
			require.NoError(t, db.Create(user).Error)
			require.NoError(t, db.Create(token).Error)

			var primaryCalls, backupCalls atomic.Int32
			heartbeat := make(chan struct{})
			primary := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				primaryCalls.Add(1)
				_, _ = io.Copy(io.Discard, request.Body)
				writer.Header().Set("Content-Type", "text/event-stream")
				if !scenario.beforeHeaders {
					writer.(http.Flusher).Flush()
				}
				select {
				case <-heartbeat:
				case <-request.Context().Done():
					return
				case <-time.After(8 * time.Second):
					t.Error("no downstream heartbeat")
					return
				}
				if scenario.firstDelta != "" {
					fmt.Fprintf(writer, `data: {"choices":[{"index":0,"delta":{%s}}]}`+"\n\n", scenario.firstDelta)
				}
				io.WriteString(writer, overload)
			}))
			t.Cleanup(primary.Close)
			backup := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				backupCalls.Add(1)
				payload, err := io.ReadAll(request.Body)
				if err != nil || !strings.Contains(string(payload), "hello") || request.URL.Path != path {
					t.Errorf("unexpected replay: %s %s %v", request.URL.Path, payload, err)
				}
				if scenario.backupFailure == "http" {
					writer.Header().Set("Content-Type", "application/json")
					writer.WriteHeader(http.StatusServiceUnavailable)
					io.WriteString(writer, overloadBody)
					return
				}
				writer.Header().Set("Content-Type", "text/event-stream")
				if scenario.backupFailure == "stream" {
					io.WriteString(writer, overload)
					return
				}
				fmt.Fprintf(writer, `data: {"id":"chat_fixture","model":%q,"choices":[{"index":0,"delta":{"role":"assistant","content":"recovered"}}]}`+"\n\n", modelName)
				fmt.Fprintf(writer, `data: {"id":"chat_fixture","model":%q,"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":2,"total_tokens":14}}`+"\n\ndata: [DONE]\n\n", modelName)
			}))
			t.Cleanup(backup.Close)
			var selected *model.Channel
			for offset, upstream := range []*httptest.Server{primary, backup} {
				if offset == 1 && scenario.noBackup {
					break
				}
				channel := &model.Channel{Id: 998203 + 2*index + offset, Name: modelName, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "fixture", BaseURL: &upstream.URL, Group: "default", Models: modelName, AutoBan: common.GetPointer(0)}
				channel.SetSetting(dto.ChannelSettings{ChatCompletionsToResponsesMode: dto.ChatCompletionsToResponsesModeDisabled})
				require.NoError(t, db.Create(channel).Error)
				require.NoError(t, db.Create(&model.Ability{Group: channel.Group, Model: modelName, ChannelId: channel.Id, Enabled: true, Priority: common.GetPointer(int64(1)), Weight: 1}).Error)
				if offset == 0 {
					selected = channel
				}
			}
			router := gin.New()
			router.Use(middleware.RequestFailureLog(), middleware.RouteTag("relay"))
			router.POST(path, func(ctx *gin.Context) {
				defer common.CleanupBodyStorage(ctx)
				common.SetContextKey(ctx, constant.ContextKeyUserId, user.Id)
				common.SetContextKey(ctx, constant.ContextKeyTokenId, token.Id)
				common.SetContextKey(ctx, constant.ContextKeyTokenKey, token.Key)
				common.SetContextKey(ctx, constant.ContextKeyUsingGroup, "default")
				common.SetContextKey(ctx, constant.ContextKeyTokenGroup, "default")
				common.SetContextKey(ctx, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
				ctx.Set(common.RequestIdKey, modelName)
				if scenario.fixed {
					ctx.Set("specific_channel_id", selected.Id)
				}
				if setupErr := middleware.SetupContextForSelectedChannel(ctx, selected, modelName); setupErr != nil {
					t.Error(setupErr)
					return
				}
				Relay(ctx, types.RelayFormatOpenAI)
			})
			gateway := httptest.NewServer(router)
			t.Cleanup(gateway.Close)
			client := gateway.Client()
			client.Timeout = 10 * time.Second
			body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hello"}],"stream":true,"store":%t}`, modelName, scenario.store)
			response, err := client.Post(gateway.URL+path, "application/json", strings.NewReader(body))
			require.NoError(t, err)
			defer response.Body.Close()
			reader := bufio.NewReader(response.Body)
			line, err := reader.ReadString('\n')
			close(heartbeat)
			require.NoError(t, err)
			require.Equal(t, ": PING\n", line)
			require.Equal(t, http.StatusOK, response.StatusCode)
			rest, err := io.ReadAll(reader)
			require.NoError(t, err)
			stream := string(rest)
			require.EqualValues(t, 1, primaryCalls.Load(), stream)
			if scenario.wantBackup {
				require.EqualValues(t, 1, backupCalls.Load(), stream)
			} else {
				require.Zero(t, backupCalls.Load(), stream)
			}
			var logs []model.Log
			require.Eventually(t, func() bool {
				return db.Where("request_id = ?", modelName).Find(&logs).Error == nil && len(logs) == 1
			}, 2*time.Second, 10*time.Millisecond)
			log := logs[0]
			details, err := common.StrToMap(log.Other)
			require.NoError(t, err)
			if scenario.wantBackup && scenario.backupFailure == "" {
				require.Equal(t, 1, strings.Count(stream, "recovered"))
				require.Equal(t, 1, strings.Count(stream, "data: [DONE]"))
				require.NotContains(t, stream, `"error"`)
				require.Equal(t, model.LogTypeConsume, log.Type)
				require.Equal(t, selected.Id+1, log.ChannelId)
				require.Positive(t, log.Quota)
				attempts := details["admin_info"].(map[string]any)["attempts"].([]any)
				require.Len(t, attempts, 1)
				require.EqualValues(t, 503, attempts[0].(map[string]any)["status_code"])
			} else {
				if scenario.firstDelta != "" {
					require.Equal(t, 1, strings.Count(stream, scenario.firstDelta), stream)
				}
				require.Equal(t, 1, strings.Count(stream, `"error":`), stream)
				require.NotContains(t, stream, "[DONE]")
				require.Equal(t, model.LogTypeError, log.Type)
				require.Equal(t, "模型服务暂时过载", log.Content)
				require.Zero(t, log.Quota)
				require.EqualValues(t, 503, details["status_code"])
				require.EqualValues(t, 200, details["http_status"])
			}
			require.Eventually(t, func() bool {
				var persistedUser model.User
				var persistedToken model.Token
				return db.First(&persistedUser, user.Id).Error == nil && db.First(&persistedToken, token.Id).Error == nil &&
					persistedUser.Quota == initial-log.Quota && persistedToken.RemainQuota == initial-log.Quota
			}, 2*time.Second, 10*time.Millisecond)
		})
	}
}
