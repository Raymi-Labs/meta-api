package controller

import (
	"context"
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

func TestRelayOpusLongOutput(t *testing.T) {
	if runRelayMatrixInSubprocess(t) {
		return
	}
	// The safety policy must also work with the in-memory routing cache off.
	db := useRelayMatrixProcessDB(t)
	require.NoError(t, db.AutoMigrate(&model.ModelPermission{}))
	service.InitTokenEncoders()
	constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken = true, false, false
	common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite = false, true, true
	common.RetryTimes, common.ClaudeRefusalRetryEnabled = 2, true
	common.NonStreamRetryBudget = 25 * time.Minute
	operation_setting.GetGeneralSetting().PingIntervalEnabled = false
	const initial = 5_000_000
	const opus, sonnet = "claude-opus-5-5", "claude-sonnet-5-6"
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(fmt.Sprintf(`{%q:1,%q:1}`, opus, sonnet)))

	for index, tc := range []struct {
		name, reply  string
		chat, stream bool
		short, other bool
		disabled     bool
		mapped       bool
		backup       bool
		wantStatus   int
	}{
		{name: "deadline_before_selection", reply: "spent", wantStatus: 504},
		{name: "first_attempt_headers", reply: "headers", wantStatus: 504},
		{name: "first_attempt_body_chat", chat: true, reply: "body", wantStatus: 504},
		{name: "native_channel_override", reply: "override", wantStatus: 504},
		{name: "mapped_model_slow_success", mapped: true, reply: "slow", wantStatus: 200},
		{name: "provider_504", reply: "gateway", wantStatus: 504},
		{name: "provider_504_mapped_to_429", reply: "remap", wantStatus: 429},
		{name: "chat_max_completion_tokens", chat: true, reply: "gateway", wantStatus: 504},
		{name: "typed_timeout_inside_200", reply: "wrapped", wantStatus: 500},
		{name: "typed_timeout_inside_500", reply: "wrapped500", wantStatus: 500},
		{name: "bad_gateway", reply: "502", wantStatus: 502},
		{name: "body_truncated", reply: "truncated", wantStatus: 500},
		{name: "connection_lost_after_upload", reply: "disconnect", wantStatus: 500},
		{name: "adjusted_request_disconnected", reply: "adjust_disconnect", wantStatus: 500},
		{name: "adjusted_request_deadline", reply: "adjust_deadline", wantStatus: 504},
		{name: "client_cancel", reply: "cancel", wantStatus: types.StatusClientClosedRequest},
		{name: "explicit_refusal", reply: "refusal", backup: true, wantStatus: 200},
		{name: "explicit_rate_limit", reply: "rate_limit", backup: true, wantStatus: 200},
		{name: "shared_deadline_after_refusal", reply: "refusal_deadline", backup: true, wantStatus: 504},
		{name: "below_threshold", short: true, reply: "gateway", backup: true, wantStatus: 200},
		{name: "sonnet", other: true, reply: "gateway", backup: true, wantStatus: 200},
		{name: "stream", stream: true, reply: "gateway", backup: true, wantStatus: 200},
		{name: "disabled", disabled: true, reply: "gateway", backup: true, wantStatus: 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetRelayMatrixFixture(t, db)
			common.ClaudeOpusLongTimeout = 28 * time.Minute
			if tc.disabled {
				common.ClaudeOpusLongTimeout = 0
			}
			common.RelayResponseHeaderTimeout = 5
			service.InitHttpClient()
			if tc.reply == "slow" {
				service.GetHttpClient().Transport.(*http.Transport).ResponseHeaderTimeout = 50 * time.Millisecond
			}
			name, budget := opus, 65536
			if tc.other {
				name = sonnet
			}
			if tc.short {
				budget--
			}
			upstreamModel := name
			if tc.mapped {
				upstreamModel = "provider-model"
			}
			user := &model.User{Id: 998701, Username: "long-opus", Quota: initial, Status: common.UserStatusEnabled}
			token := &model.Token{Id: 998702, UserId: user.Id, Key: "long-opus-key", RemainQuota: initial, Group: "default", Status: common.TokenStatusEnabled}
			require.NoError(t, db.Create(user).Error)
			require.NoError(t, db.Create(token).Error)

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			adjust := tc.reply == "adjust_deadline" || tc.reply == "adjust_disconnect"
			var primaryCalls, backupCalls atomic.Int32
			waitForCancel := func(r *http.Request) {
				select {
				case <-r.Context().Done():
				case <-time.After(4 * time.Second):
					t.Error("gateway did not cancel upstream")
				}
			}
			success := func(w http.ResponseWriter) {
				if tc.stream {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, `data: {"type":"message_start","message":{"id":"msg_test","model":%q,"usage":{"input_tokens":20,"output_tokens":1}}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"OK"}}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

data: {"type":"message_stop"}

`, name)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"id":"msg_test","type":"message","role":"assistant","model":%q,"content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn","usage":{"input_tokens":20,"output_tokens":2}}`, upstreamModel)
			}
			primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				call := primaryCalls.Add(1)
				var input dto.ClaudeRequest
				if err := common.DecodeJson(r.Body, &input); err != nil || input.Model != upstreamModel || input.Stream != tc.stream {
					t.Errorf("unexpected upstream request: model=%s stream=%v error=%v", input.Model, input.Stream, err)
				}
				w.Header().Set("Content-Type", "application/json")
				switch tc.reply {
				case "adjust_deadline", "adjust_disconnect":
					if call == 1 {
						if input.TopP == nil || *input.TopP != 0.9 {
							t.Error("initial request omitted top_p")
						}
						w.WriteHeader(http.StatusBadRequest)
						fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Unsupported parameter: top_p"}}`)
						return
					}
					if input.TopP != nil {
						t.Error("adjusted request still includes top_p")
					}
					if tc.reply == "adjust_disconnect" {
						panic(http.ErrAbortHandler)
					}
					waitForCancel(r)
				case "headers", "body", "override", "cancel":
					if tc.reply == "body" {
						fmt.Fprint(w, `{"type":"message",`)
						w.(http.Flusher).Flush()
					}
					if tc.reply == "cancel" {
						cancel()
					}
					waitForCancel(r)
				case "slow":
					time.Sleep(150 * time.Millisecond)
					success(w)
				case "gateway", "remap":
					w.WriteHeader(http.StatusGatewayTimeout)
					fmt.Fprint(w, `{"error":{"type":"api_error","message":"gateway timeout"}}`)
				case "wrapped", "wrapped500":
					if tc.reply == "wrapped500" {
						w.WriteHeader(http.StatusInternalServerError)
					}
					fmt.Fprint(w, `{"type":"error","error":{"type":"timeout_error","message":"provider timeout"}}`)
				case "502":
					w.WriteHeader(http.StatusBadGateway)
					fmt.Fprint(w, `{"error":{"type":"api_error","message":"bad gateway"}}`)
				case "truncated":
					w.Header().Set("Content-Length", "1000")
					fmt.Fprint(w, `{"type":"message",`)
				case "disconnect":
					panic(http.ErrAbortHandler)
				case "rate_limit":
					w.WriteHeader(http.StatusTooManyRequests)
					fmt.Fprint(w, `{"error":{"type":"rate_limit_error","message":"rate limit exceeded"}}`)
				case "refusal", "refusal_deadline":
					fmt.Fprintf(w, `{"id":"msg_refusal","type":"message","model":%q,"content":[],"stop_reason":"refusal","usage":{"input_tokens":12,"output_tokens":0}}`, name)
				default:
					t.Errorf("unexpected upstream call for %s", tc.reply)
				}
			}))
			t.Cleanup(primary.Close)
			backup := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				backupCalls.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				if tc.reply == "refusal_deadline" {
					waitForCancel(r)
					return
				}
				success(w)
			}))
			t.Cleanup(backup.Close)
			var selected *model.Channel
			for i, server := range []*httptest.Server{primary, backup} {
				ch := &model.Channel{Id: 998703 + 2*index + i, Name: tc.name, Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "fixture", BaseURL: &server.URL, Group: "default", Models: name, AutoBan: common.GetPointer(0)}
				if i == 0 {
					selected = ch
					if tc.reply == "override" {
						ch.SetSetting(dto.ChannelSettings{NonStreamResponseHeaderTimeoutSec: 1})
					}
					if tc.reply == "remap" {
						ch.StatusCodeMapping = common.GetPointer(`{"504":429}`)
					}
					if tc.mapped {
						ch.ModelMapping = common.GetPointer(fmt.Sprintf(`{%q:%q}`, name, upstreamModel))
					}
				}
				require.NoError(t, db.Create(ch).Error)
				require.NoError(t, db.Create(&model.Ability{Group: ch.Group, Model: name, ChannelId: ch.Id, Enabled: true, Priority: common.GetPointer(int64(1)), Weight: 1}).Error)
			}

			path, format, field := "/v1/messages", types.RelayFormat(types.RelayFormatClaude), "max_tokens"
			if tc.chat {
				path, format, field = "/v1/chat/completions", types.RelayFormatOpenAI, "max_completion_tokens"
			}
			router := gin.New()
			router.Use(middleware.RequestFailureLog(), middleware.RouteTag("relay"))
			router.POST(path, func(c *gin.Context) {
				defer common.CleanupBodyStorage(c)
				c.Set(common.RequestIdKey, tc.name)
				common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
				common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
				common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
				require.NoError(t, middleware.SetupContextForToken(c, token))
				require.Nil(t, middleware.SetupContextForSelectedChannel(c, selected, name))
				// Simulate time already spent since ingress without waiting 28 minutes.
				switch tc.reply {
				case "spent":
					common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now().Add(-29*time.Minute))
				case "headers", "body", "refusal_deadline", "adjust_deadline":
					common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now().Add(-28*time.Minute+500*time.Millisecond))
				}
				Relay(c, format)
				require.Equal(t, tc.wantStatus == 200, service.RequestSucceeded(c))
				if tc.reply != "cancel" {
					require.NoError(t, c.Request.Context().Err())
				}
			})
			var extra string
			if adjust {
				extra = `,"top_p":0.9`
			}
			body := fmt.Sprintf(`{"model":%q,%q:%d,"messages":[{"role":"user","content":"Hello"}],"stream":%t%s}`, name, field, budget, tc.stream, extra)
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, tc.wantStatus, w.Code, w.Body.String())
			if tc.reply == "spent" {
				require.Zero(t, primaryCalls.Load())
			} else if adjust {
				require.EqualValues(t, 2, primaryCalls.Load())
			} else {
				require.EqualValues(t, 1, primaryCalls.Load())
			}
			if tc.backup {
				require.EqualValues(t, 1, backupCalls.Load())
			} else {
				require.Zero(t, backupCalls.Load())
			}

			var logs []model.Log
			require.Eventually(t, func() bool {
				return db.Where("request_id = ?", tc.name).Find(&logs).Error == nil && len(logs) == 1
			}, 2*time.Second, 10*time.Millisecond)
			log := logs[0]
			details, err := common.StrToMap(log.Other)
			require.NoError(t, err)
			admin := details["admin_info"].(map[string]any)
			if tc.stream || tc.other || tc.short || tc.disabled {
				require.NotContains(t, admin, "long_output_timeout_seconds")
			} else {
				require.EqualValues(t, 1680, admin["long_output_timeout_seconds"])
			}
			if tc.reply != "spent" {
				httpTimeout := admin["relay_http_timeout"].(map[string]any)
				require.Equal(t, tc.reply == "override", httpTimeout["channel_nonstream_override"])
				if tc.reply == "override" {
					require.EqualValues(t, 1, httpTimeout["response_header_timeout_seconds"])
				} else if !tc.stream && !tc.other && !tc.short && !tc.disabled {
					require.EqualValues(t, 1680, httpTimeout["response_header_timeout_seconds"])
				}
			}
			if tc.wantStatus == 200 {
				require.Contains(t, w.Body.String(), "OK")
				require.Equal(t, model.LogTypeConsume, log.Type)
				require.Positive(t, log.Quota)
				require.Equal(t, selected.Id+int(backupCalls.Load()), log.ChannelId)
			} else {
				require.Equal(t, model.LogTypeError, log.Type)
				require.Zero(t, log.Quota)
				require.EqualValues(t, tc.wantStatus, details["status_code"])
				attempts, _ := admin["attempts"].([]any)
				require.Len(t, attempts, int(primaryCalls.Load()+backupCalls.Load()))
				if adjust {
					require.Equal(t, "remove_top_p", attempts[0].(map[string]any)["adjustment"])
					require.EqualValues(t, tc.wantStatus, attempts[1].(map[string]any)["status_code"])
				}
			}
			switch tc.reply {
			case "spent", "headers", "body", "refusal_deadline", "adjust_deadline":
				require.Equal(t, "long_output_timeout", details["error_code"])
				require.Equal(t, "timeout", details["failure_category"])
				require.Zero(t, log.ChannelId)
				require.Contains(t, w.Body.String(), "stream=true")
				require.NotContains(t, admin, "cancellation")
				require.NotContains(t, admin, "retry_budget_seconds")
			case "override", "adjust_disconnect":
				require.Equal(t, "do_request_failed", details["error_code"])
				require.Equal(t, selected.Id, log.ChannelId)
			case "gateway", "remap", "wrapped", "wrapped500":
				if !tc.backup {
					require.Equal(t, selected.Id, log.ChannelId)
					require.Equal(t, "timeout", details["failure_category"])
					require.Contains(t, details["failure_hint"], "stream=true")
				}
			case "cancel":
				require.Equal(t, "client_canceled", details["failure_category"])
				require.Contains(t, admin, "cancellation")
			}
			require.Eventually(t, func() bool {
				var u model.User
				var tok model.Token
				return db.First(&u, user.Id).Error == nil && db.First(&tok, token.Id).Error == nil &&
					u.Quota == initial-log.Quota && tok.RemainQuota == initial-log.Quota
			}, 2*time.Second, 10*time.Millisecond)
		})
	}
}
