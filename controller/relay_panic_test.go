package controller

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
)

func TestRelayPanicRefundAndFailureLog(t *testing.T) {
	service.InitTokenEncoders()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}
	oldLog, oldRedis, oldCount, oldRetry := constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes
	oldBatch, oldConsume, oldSQLite := common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite
	constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes = true, false, false, 3
	common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite = false, true, true
	general := operation_setting.GetGeneralSetting()
	oldPing := general.PingIntervalEnabled
	general.PingIntervalEnabled = false
	oldRatio := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes = oldLog, oldRedis, oldCount, oldRetry
		common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite = oldBatch, oldConsume, oldSQLite
		general.PingIntervalEnabled = oldPing
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio))
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"claude-panic-fixture":1}`))

	for _, tc := range []struct {
		name            string
		panicAt         int
		stream, settled bool
	}{
		{name: "first_attempt", panicAt: 1},
		{name: "after_upstream_failure", panicAt: 2},
		{name: "after_stream_ping", panicAt: 1, stream: true},
		{name: "after_settlement", panicAt: 1, settled: true},
		{name: "after_stream_settlement", panicAt: 1, stream: true, settled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := useControllerCapacityTestDB(t)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { sqlDB.Close() })
			require.NoError(t, db.AutoMigrate(
				&model.Ability{}, &model.User{}, &model.Token{}, &model.Log{},
				&model.ContentSafetyViolation{}, &model.PulseWalletReservation{}, &model.PulseFundingLedger{},
			))

			const initial = 1000000
			user := model.User{Id: 994701, Username: "panic-fixture", Quota: initial, Status: common.UserStatusEnabled}
			token := model.Token{Id: 994702, UserId: user.Id, Key: "panic-fixture-token", RemainQuota: initial, Status: common.TokenStatusEnabled}
			require.NoError(t, db.Create(&user).Error)
			require.NoError(t, db.Create(&token).Error)
			// Leave a spare eligible channel even when the second attempt panics.
			var first *model.Channel
			for i := 0; i < 3; i++ {
				ch := &model.Channel{
					Id: 994703 + i, Name: "panic-fixture", Type: constant.ChannelTypeAnthropic,
					Key: "fixture", Status: common.ChannelStatusEnabled, Models: "claude-panic-fixture",
					Group: "default", BaseURL: common.GetPointer(fmt.Sprintf("https://fixture-%d.invalid", i)),
				}
				require.NoError(t, db.Create(ch).Error)
				require.NoError(t, db.Create(&model.Ability{
					Group: ch.Group, Model: ch.Models, ChannelId: ch.Id,
					Enabled: true, Priority: common.GetPointer(int64(1)), Weight: 1,
				}).Error)
				if i == 0 {
					first = ch
				}
			}

			const privateMarker = "private-panic-value-do-not-expose"
			requestID := "panic-" + tc.name
			var called []string
			var held, charged int
			if tc.settled {
				// Claude has already sent the response and settled by the time
				// it writes its consumption log. Fail before opening the log transaction.
				require.NoError(t, db.Callback().Create().Before("gorm:begin_transaction").Register("test:panic_after_settlement", func(tx *gorm.DB) {
					if row, ok := tx.Statement.Dest.(*model.Log); ok && row.Type == model.LogTypeConsume {
						charged = row.Quota
						panic(privateMarker)
					}
				}))
			}
			router := gin.New()
			router.Use(middleware.PanicRecover(), middleware.RequestFailureLog(), middleware.RouteTag("relay"))
			router.POST("/v1/messages", func(c *gin.Context) {
				c.Set(common.RequestIdKey, requestID)
				common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
				common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
				common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, first.Group)
				common.SetContextKey(c, constant.ContextKeyTokenGroup, first.Group)
				common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
				require.Nil(t, middleware.SetupContextForSelectedChannel(c, first, first.Models))
				defer common.CleanupBodyStorage(c)
				client := service.GetHttpClient()
				previous := client.Transport
				defer func() { client.Transport = previous }()
				client.Transport = healthTestTransport(func(r *http.Request) (*http.Response, error) {
					defer r.Body.Close()
					called = append(called, strconv.Itoa(c.GetInt("channel_id")))
					var u model.User
					var tok model.Token
					require.NoError(t, db.First(&u, user.Id).Error)
					require.NoError(t, db.First(&tok, token.Id).Error)
					if len(called) == 1 {
						held = initial - u.Quota
						require.Positive(t, held)
					}
					require.Equal(t, held, initial-u.Quota)
					require.Equal(t, held, initial-tok.RemainQuota)
					if len(called) < tc.panicAt {
						return &http.Response{
							Request: r, StatusCode: http.StatusBadGateway, Header: make(http.Header),
							Body: io.NopCloser(strings.NewReader(`{"error":{"type":"api_error","message":"fixture outage"}}`)),
						}, nil
					}
					if tc.settled {
						return relayPanicCompletedMessage(r, tc.stream), nil
					}
					if tc.stream {
						require.NoError(t, helper.ClaudeData(c, dto.ClaudeResponse{Type: "ping"}))
					}
					panic(privateMarker)
				})
				Relay(c, types.RelayFormatClaude)
				require.False(t, service.RequestSucceeded(c))
				require.Equal(t, false, c.MustGet(service.RequestOutcomeKey))
			})
			body := fmt.Sprintf(`{"model":"claude-panic-fixture","max_tokens":100,"messages":[{"role":"user","content":"test"}],"stream":%t}`, tc.stream)
			req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Len(t, called, tc.panicAt, w.Body.String())
			if tc.settled {
				require.Positive(t, charged)
			}
			verifyRelayPanicBilling(t, db, requestID, user, token, held, charged)
			require.NotContains(t, w.Body.String(), privateMarker)
			if tc.stream {
				require.Equal(t, http.StatusOK, w.Code)
				require.Contains(t, w.Header().Get("Content-Type"), "text/event-stream")
				if tc.settled {
					require.Equal(t, 1, strings.Count(w.Body.String(), "event: message_stop\n"))
					require.NotContains(t, w.Body.String(), "event: error")
				} else {
					require.Contains(t, w.Body.String(), "event: ping\n")
					require.Equal(t, 1, strings.Count(w.Body.String(), "event: error\n"))
					require.NotContains(t, w.Body.String(), "message_stop")
				}
			} else {
				var response dto.ClaudeResponse
				require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
				if tc.settled {
					require.Equal(t, http.StatusOK, w.Code)
					require.Equal(t, "message", response.Type)
					require.Equal(t, "msg_fixture", response.Id)
					require.Nil(t, response.Error)
				} else {
					require.Equal(t, http.StatusInternalServerError, w.Code)
					require.Equal(t, "error", response.Type)
					require.NotNil(t, response.Error)
				}
			}
			var logs []model.Log
			require.NoError(t, db.Where("request_id = ?", requestID).Find(&logs).Error)
			require.Len(t, logs, 1)
			row := logs[0]
			require.Equal(t, model.LogTypeError, row.Type)
			require.Zero(t, row.ChannelId)
			require.Zero(t, row.Quota)
			require.NotContains(t, row.Content+row.Other, privateMarker)
			detail := gjson.Parse(row.Other)
			require.Equal(t, model.LocalFailureCategory, detail.Get("failure_category").String())
			require.Equal(t, "new_api_panic", detail.Get("error_code").String())
			require.EqualValues(t, 500, detail.Get("status_code").Int())
			require.EqualValues(t, w.Code, detail.Get("http_status").Int())
			chain := detail.Get("admin_info.use_channel").Array()
			require.Len(t, chain, len(called))
			for i, id := range called {
				require.Equal(t, id, chain[i].String())
			}
			if tc.panicAt == 2 {
				require.NotEqual(t, called[0], called[1])
				require.Equal(t, called[0], detail.Get("admin_info.attempts.0.channel_id").String())
				require.EqualValues(t, http.StatusBadGateway, detail.Get("admin_info.attempts.0.status_code").Int())
			}
		})
	}
}

func relayPanicCompletedMessage(r *http.Request, stream bool) *http.Response {
	contentType := "application/json"
	body := `{"id":"msg_fixture","type":"message","role":"assistant","model":"claude-panic-fixture","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`
	if stream {
		contentType = "text/event-stream"
		body = `data: {"type":"message_start","message":{"id":"msg_fixture","model":"claude-panic-fixture","usage":{"input_tokens":10,"output_tokens":1}}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}

data: {"type":"message_stop"}

`
	}
	return &http.Response{
		Request: r, StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {contentType}},
		Body: io.NopCloser(strings.NewReader(body)),
	}
}

func verifyRelayPanicBilling(t *testing.T, db *gorm.DB, requestID string, user model.User, token model.Token, held, charged int) {
	t.Helper()
	status := "refunded"
	if charged > 0 {
		status = "settled"
	}
	// Refunds run asynchronously. Both balances must match the final reservation.
	require.Eventually(t, func() bool {
		var u model.User
		var tok model.Token
		var reservation model.PulseWalletReservation
		return db.First(&u, user.Id).Error == nil && db.First(&tok, token.Id).Error == nil &&
			db.Where("request_id = ?", requestID).First(&reservation).Error == nil &&
			reservation.Status == status && reservation.Quota == int64(charged) &&
			u.Quota == user.Quota-charged && tok.RemainQuota == token.RemainQuota-charged
	}, 2*time.Second, 10*time.Millisecond, "wallet, token and reservation must all reflect the same charge")
	var refunds []model.PulseFundingLedger
	require.NoError(t, db.Where("kind = ?", "refunded").Find(&refunds).Error)
	if charged > 0 {
		require.Empty(t, refunds)
	} else {
		require.Len(t, refunds, 1)
		require.EqualValues(t, held, refunds[0].QuotaDelta)
	}
}
