package controller

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestRelayClaudeThinkingSignatureHeal(t *testing.T) {
	if runRelayMatrixInSubprocess(t) {
		return
	}
	db := useRelayMatrixProcessDB(t)
	service.InitTokenEncoders()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}

	type testCase struct {
		name             string
		stream           bool
		errorType        string
		errorCode        string
		errorMessage     string
		rejectionStatus  int
		beforeError      string
		wantWireStream   bool
		alwaysFail       bool
		passthrough      bool
		thinkingOnly     bool
		globalHealOff    bool
		channelHealMode  dto.CapabilityMode
		waitPingOnCall   int32
		wantCalls        int
		wantHealed       bool
		wantSuccess      bool
		wantAfterPing    bool
		wantHeaderOmit   bool
		wantFailCategory string
	}

	const (
		relaySigMsg  = "messages.1.content.0: Invalid `signature` in `thinking` block (request id: 20261218relay01)"
		maskedSigMsg = "***.***.content.0: Invalid `signature` in `thinking` block (request id: hop-1) (request id: hop-2)"
	)

	cases := []testCase{
		{
			name: "non_stream/legacy_masked_unknown_error", errorType: "<nil>",
			errorMessage: maskedSigMsg, wantCalls: 2, wantHealed: true, wantSuccess: true,
		},
		{
			name: "non_stream/wrapped_invalid_request", errorType: "invalid_request_error",
			rejectionStatus: 500, errorMessage: relaySigMsg, wantCalls: 2, wantHealed: true, wantSuccess: true,
		},
		{
			name: "non_stream/channel_disabled_wrapped", errorType: "invalid_request_error",
			rejectionStatus: 500, errorMessage: relaySigMsg, wantCalls: 1,
			channelHealMode: dto.CapabilityModeDisabled, wantFailCategory: "thinking_signature",
		},
		{
			name: "stream/global_disabled_initial_rejection", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, errorMessage: relaySigMsg, wantCalls: 1,
			globalHealOff: true, wantFailCategory: "thinking_signature",
		},
		{
			name: "stream/initial_rejection", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, errorMessage: maskedSigMsg, wantCalls: 2, wantHealed: true, wantSuccess: true,
		},
		{
			name: "stream/rejection_after_gateway_ping", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, waitPingOnCall: 1, errorMessage: maskedSigMsg, wantCalls: 2, wantHealed: true, wantSuccess: true,
			wantHeaderOmit: true, wantAfterPing: true,
		},
		{
			name: "stream/rejection_after_upstream_ping", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, beforeError: `{"type": "ping"}`, errorMessage: relaySigMsg,
			wantCalls: 2, wantHealed: true, wantSuccess: true, wantHeaderOmit: true, wantAfterPing: true,
		},
		{
			name: "stream/no_retry_after_message_start", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, beforeError: `{"type":"message_start","message":{"id":"msg_first","usage":{"input_tokens":1}}}`,
			errorMessage: maskedSigMsg, wantCalls: 1, wantWireStream: true,
		},
		{
			name: "stream/no_retry_after_text", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, beforeError: `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"visible"}}`,
			errorMessage: maskedSigMsg, wantCalls: 1, wantWireStream: true,
		},
		{
			name: "stream/no_retry_after_tool_start", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, beforeError: `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"tool_1","name":"read","input":{}}}`,
			errorMessage: maskedSigMsg, wantCalls: 1, wantWireStream: true,
		},
		{
			name: "stream/no_retry_on_conflicting_error_code", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, errorCode: "invalid_api_key", errorMessage: maskedSigMsg, wantCalls: 1,
		},
		{
			name: "stream/no_retry_without_signed_history", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, errorMessage: "messages.2.content.0: Invalid `signature` in `thinking` block", wantCalls: 1,
		},
		{
			name: "stream/rejection_twice", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, errorMessage: maskedSigMsg, alwaysFail: true, wantCalls: 2, wantHealed: true,
		},
		{
			name: "stream/rejection_twice_after_ping", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, waitPingOnCall: 1, errorMessage: maskedSigMsg, alwaysFail: true, wantCalls: 2, wantHealed: true,
			wantWireStream: true, wantHeaderOmit: true, wantAfterPing: true,
		},
		{
			name: "stream/passthrough", stream: true, errorType: "invalid_request_error",
			rejectionStatus: 200, errorMessage: maskedSigMsg, passthrough: true, wantCalls: 1,
		},
		{
			name:         "non_stream/relay_healed",
			stream:       false,
			errorType:    "new_api_error",
			errorMessage: relaySigMsg,
			wantCalls:    2,
			wantHealed:   true,
			wantSuccess:  true,
		},
		{
			name:         "stream/relay_healed",
			stream:       true,
			errorType:    "new_api_error",
			errorMessage: relaySigMsg,
			wantCalls:    2,
			wantHealed:   true,
			wantSuccess:  true,
		},
		{
			name:         "stream/masked_relay_healed",
			stream:       true,
			errorType:    "upstream_error",
			errorCode:    "upstream_error",
			errorMessage: maskedSigMsg,
			wantCalls:    2,
			wantHealed:   true,
			wantSuccess:  true,
		},
		{
			name:           "stream/healed_after_ping",
			stream:         true,
			errorType:      "new_api_error",
			errorMessage:   relaySigMsg,
			waitPingOnCall: 1,
			wantCalls:      2,
			wantHealed:     true,
			wantSuccess:    true,
			wantAfterPing:  true,
			wantHeaderOmit: true,
		},
		{
			name:           "stream/healed_after_replay_ping",
			stream:         true,
			errorType:      "new_api_error",
			errorMessage:   relaySigMsg,
			waitPingOnCall: 2,
			wantCalls:      2,
			wantHealed:     true,
			wantSuccess:    true,
			wantAfterPing:  false,
			wantHeaderOmit: true,
		},
		{
			name:             "non_stream/thinking_only_assistant_not_stripped",
			stream:           false,
			errorType:        "new_api_error",
			errorMessage:     relaySigMsg,
			thinkingOnly:     true,
			wantCalls:        1,
			wantHealed:       false,
			wantSuccess:      false,
			wantFailCategory: "thinking_signature",
		},
		{
			name:         "non_stream/final_failure_bounded",
			stream:       false,
			errorType:    "new_api_error",
			errorMessage: relaySigMsg,
			alwaysFail:   true,
			wantCalls:    2,
			wantHealed:   true,
			wantSuccess:  false,
		},
		{
			name:             "non_stream/passthrough_skipped",
			stream:           false,
			errorType:        "new_api_error",
			errorMessage:     relaySigMsg,
			passthrough:      true,
			wantCalls:        1,
			wantHealed:       false,
			wantSuccess:      false,
			wantFailCategory: "thinking_signature",
		},
		{
			name:             "non_stream/channel_disabled_returns_400",
			stream:           false,
			errorType:        "invalid_request_error",
			errorMessage:     relaySigMsg,
			channelHealMode:  dto.CapabilityModeDisabled,
			wantCalls:        1,
			wantHealed:       false,
			wantSuccess:      false,
			wantFailCategory: "thinking_signature",
		},
		{
			name:             "non_stream/global_disabled_inherit_returns_400",
			stream:           false,
			errorType:        "invalid_request_error",
			errorMessage:     relaySigMsg,
			globalHealOff:    true,
			wantCalls:        1,
			wantHealed:       false,
			wantSuccess:      false,
			wantFailCategory: "thinking_signature",
		},
		{
			name:            "non_stream/global_disabled_channel_enabled_heals",
			stream:          false,
			errorType:       "invalid_request_error",
			errorMessage:    relaySigMsg,
			globalHealOff:   true,
			channelHealMode: dto.CapabilityModeEnabled,
			wantCalls:       2,
			wantHealed:      true,
			wantSuccess:     true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetRelayMatrixFixture(t, db)
			oldError, oldRedis, oldCount, oldRetry, oldBatch, oldConsume, oldSQLite := constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite
			constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite = true, false, false, 0, false, true, true
			t.Cleanup(func() {
				constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite = oldError, oldRedis, oldCount, oldRetry, oldBatch, oldConsume, oldSQLite
			})

			withPing := tc.waitPingOnCall > 0 || tc.beforeError != ""
			general := operation_setting.GetGeneralSetting()
			oldPing, oldInterval := general.PingIntervalEnabled, general.PingIntervalSeconds
			general.PingIntervalEnabled, general.PingIntervalSeconds = withPing, 1
			t.Cleanup(func() { general.PingIntervalEnabled, general.PingIntervalSeconds = oldPing, oldInterval })

			global := model_setting.GetGlobalSettings()
			oldPass := global.PassThroughRequestEnabled
			global.PassThroughRequestEnabled = false
			t.Cleanup(func() { global.PassThroughRequestEnabled = oldPass })

			claudeSetting := model_setting.GetClaudeSettings()
			oldGlobalHeal := claudeSetting.ThinkingSignatureHealEnabled
			claudeSetting.ThinkingSignatureHealEnabled = !tc.globalHealOff
			t.Cleanup(func() { claudeSetting.ThinkingSignatureHealEnabled = oldGlobalHeal })

			oldRatio, oldCompletion := ratio_setting.ModelRatio2JSONString(), ratio_setting.CompletionRatio2JSONString()
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"claude-opus-5-5":1}`))
			require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"claude-opus-5-5":1}`))
			t.Cleanup(func() {
				require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio))
				require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(oldCompletion))
			})

			pingObserved := make(chan struct{})
			var mu sync.Mutex
			var requests []string
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				callNum := calls.Add(1)
				if tc.waitPingOnCall == callNum {
					select {
					case <-pingObserved:
					case <-r.Context().Done():
					case <-time.After(3 * time.Second):
					}
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				mu.Lock()
				requests = append(requests, string(body))
				mu.Unlock()

				w.Header().Set(common.RequestIdKey, fmt.Sprintf("sig-upstream-fixture-%d", callNum))
				if callNum == 1 || tc.alwaysFail {
					payload, _ := common.Marshal(map[string]any{
						"type": "error",
						"error": map[string]any{
							"type":    tc.errorType,
							"code":    tc.errorCode,
							"message": tc.errorMessage,
						},
					})
					if tc.rejectionStatus == http.StatusOK {
						w.Header().Set("Content-Type", "text/event-stream")
						if tc.beforeError != "" {
							fmt.Fprintf(w, "data: %s\n\n", tc.beforeError)
						}
						fmt.Fprintf(w, "event: error\ndata: %s\n\n", payload)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					status := tc.rejectionStatus
					if status == 0 {
						status = http.StatusBadRequest
					}
					w.WriteHeader(status)
					_, _ = w.Write(payload)
					return
				}
				if tc.stream {
					w.Header().Set("Content-Type", "text/event-stream")
					w.WriteHeader(http.StatusOK)
					_, _ = io.WriteString(w,
						`event: message_start`+"\n"+
							`data: {"type":"message_start","message":{"id":"msg_healed","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`+"\n\n"+
							`event: content_block_start`+"\n"+
							`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`+"\n\n"+
							`event: content_block_delta`+"\n"+
							`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"OK"}}`+"\n\n"+
							`event: content_block_stop`+"\n"+
							`data: {"type":"content_block_stop","index":0}`+"\n\n"+
							`event: message_delta`+"\n"+
							`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}`+"\n\n"+
							`event: message_stop`+"\n"+
							`data: {"type":"message_stop"}`+"\n\n",
					)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, `{"type":"message","id":"msg_healed","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`)
			}))
			t.Cleanup(upstream.Close)

			const initial = 1000000
			user := model.User{Id: 998801, Username: "sig-heal-fixture", Quota: initial, Status: common.UserStatusEnabled}
			token := model.Token{Id: 998802, UserId: user.Id, Key: "sig-heal-fixture", RemainQuota: initial, Status: common.TokenStatusEnabled}
			ch := model.Channel{
				Id:      998803,
				Type:    constant.ChannelTypeAnthropic,
				Status:  common.ChannelStatusEnabled,
				Key:     "fixture",
				BaseURL: common.GetPointer(upstream.URL),
				Group:   "default",
				Models:  "claude-opus-5-5",
				AutoBan: common.GetPointer(0),
			}
			settingObj := dto.ChannelSettings{
				PassThroughBodyEnabled:          tc.passthrough,
				ClaudeThinkingSignatureHealMode: tc.channelHealMode,
			}
			if tc.passthrough || tc.channelHealMode != "" {
				rawSetting, marshalErr := common.Marshal(settingObj)
				require.NoError(t, marshalErr)
				ch.Setting = common.GetPointer(string(rawSetting))
			}
			for _, row := range []any{&user, &token, &ch} {
				require.NoError(t, db.Create(row).Error)
			}

			assistantContent := `[{"type":"thinking","thinking":"step","signature":"sig-bad"},{"type":"redacted_thinking","data":"opaque"},{"type":"text","text":"prior answer"}]`
			if tc.thinkingOnly {
				assistantContent = `[{"type":"thinking","thinking":"only","signature":"sig-bad"}]`
			}
			requestBody := fmt.Sprintf(
				`{"model":"claude-opus-5-5","max_tokens":128,"thinking":{"type":"enabled","budget_tokens":1024},"messages":[{"role":"user","content":"first"},{"role":"assistant","content":%s},{"role":"user","content":"next"}],"stream":%t}`,
				assistantContent,
				tc.stream,
			)

			var requestID string
			w := httptest.NewRecorder()
			r := gin.New()
			r.Use(middleware.RequestId(), middleware.RequestFailureLog(), middleware.RouteTag("relay"))
			r.POST("/v1/messages", func(c *gin.Context) {
				storage, err := common.GetBodyStorage(c)
				require.NoError(t, err)
				c.Request.Body = io.NopCloser(storage)
				requestID = c.GetString(common.RequestIdKey)
				common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
				common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
				common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
				common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
				common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
				require.Nil(t, middleware.SetupContextForSelectedChannel(c, &ch, "claude-opus-5-5"))
				defer common.CleanupBodyStorage(c)
				Relay(c, types.RelayFormatClaude)
			})

			req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(requestBody))
			req.Header.Set("Content-Type", "application/json")
			var clientWriter http.ResponseWriter = w
			if withPing {
				clientWriter = &deepSeekPingObserver{ResponseWriter: w, observed: pingObserved}
			}
			r.ServeHTTP(clientWriter, req)

			mu.Lock()
			gotRequests := append([]string(nil), requests...)
			mu.Unlock()

			require.NotEmpty(t, requestID)
			require.Len(t, gotRequests, tc.wantCalls)
			require.Equal(t, "sig-bad", gjson.Get(gotRequests[0], "messages.1.content.0.signature").String())

			if tc.wantHealed {
				require.JSONEq(t, gjson.Get(gotRequests[0], "thinking").Raw, gjson.Get(gotRequests[1], "thinking").Raw)
				require.Equal(t, 1, int(gjson.Get(gotRequests[1], "messages.1.content.#").Int()))
				require.Equal(t, "text", gjson.Get(gotRequests[1], "messages.1.content.0.type").String())
				require.Equal(t, "prior answer", gjson.Get(gotRequests[1], "messages.1.content.0.text").String())
				if tc.wantHeaderOmit {
					require.Empty(t, w.Result().Header.Get("X-Request-Adjusted"))
					require.Contains(t, w.Body.String(), "event: ping")
				} else {
					require.Equal(t, "claude_thinking_signature_stripped", w.Header().Get("X-Request-Adjusted"))
				}
			} else {
				require.Empty(t, w.Header().Get("X-Request-Adjusted"))
			}

			charged := 0
			if tc.wantSuccess {
				charged = 15
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				require.Contains(t, w.Body.String(), "OK")
				if tc.stream {
					require.Equal(t, 1, strings.Count(w.Body.String(), "event: message_stop"))
					require.NotContains(t, w.Body.String(), "event: error")
				}
			} else if tc.wantWireStream {
				require.Equal(t, http.StatusOK, w.Code)
				require.Equal(t, 1, strings.Count(w.Body.String(), "event: error"))
				require.NotContains(t, w.Body.String(), "message_stop")
			} else {
				require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
				require.Equal(t, "error", gjson.Get(w.Body.String(), "type").Str)
				require.Equal(t, "invalid_request_error", gjson.Get(w.Body.String(), "error.type").Str)
			}

			require.Eventually(t, func() bool {
				var u model.User
				var tok model.Token
				if db.First(&u, user.Id).Error != nil || db.First(&tok, token.Id).Error != nil {
					return false
				}
				return u.Quota == initial-charged && u.UsedQuota == charged && tok.RemainQuota == initial-charged
			}, 2*time.Second, 10*time.Millisecond)

			var logs []model.Log
			require.Eventually(t, func() bool {
				return db.Where("request_id = ?", requestID).Find(&logs).Error == nil && len(logs) == 1
			}, time.Second, time.Millisecond)
			require.Equal(t, charged, logs[0].Quota)

			if tc.wantSuccess {
				require.Equal(t, model.LogTypeConsume, logs[0].Type)
				require.False(t, gjson.Get(logs[0].Other, "admin_info.claude_stream_diagnostics").Exists())
			} else {
				require.Equal(t, model.LogTypeError, logs[0].Type)
				if tc.wantFailCategory != "" {
					require.Equal(t, tc.wantFailCategory, gjson.Get(logs[0].Other, "failure_category").String())
				}
			}

			attempts := gjson.Get(logs[0].Other, "admin_info.attempts").Array()
			if tc.wantHealed {
				require.NotEmpty(t, attempts)
				require.Equal(t, "request_adjustment", attempts[0].Get("retry_kind").String())
				require.Equal(t, "claude_thinking_signature_stripped", attempts[0].Get("adjustment").String())
				require.Equal(t, tc.wantAfterPing, attempts[0].Get("after_keepalive").Bool())
				require.Equal(t, tc.wantHeaderOmit, attempts[0].Get("adjustment_header_not_delivered").Bool())
				require.Equal(t, "sig-upstream-fixture-1", attempts[0].Get("upstream.request_id").String())
				if tc.rejectionStatus != 0 {
					require.EqualValues(t, tc.rejectionStatus, attempts[0].Get("upstream_status_code").Int())
					require.EqualValues(t, 400, attempts[0].Get("status_code").Int())
				}
				if tc.wantSuccess {
					require.Len(t, attempts, 1)
				} else {
					require.Len(t, attempts, 2)
				}
			}

			public, total, err := model.GetUserLogs(user.Id, model.LogTypeUnknown, 0, 0, "", "", 0, 10, "", requestID)
			require.NoError(t, err)
			require.EqualValues(t, 1, total)
			require.NotContains(t, public[0].Other, "admin_info")
			require.NotContains(t, public[0].Other, "sig-upstream-fixture")
		})
	}
}
