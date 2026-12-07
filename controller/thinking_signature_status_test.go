package controller

import (
	"fmt"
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
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestMessagesThinkingSignatureStatus(t *testing.T) {
	user, token := setupPrivacyMessages(t)
	old := constant.ErrorLogEnabled
	constant.ErrorLogEnabled = true
	t.Cleanup(func() { constant.ErrorLogEnabled = old })
	oldRetries := common.RetryTimes
	common.RetryTimes = 2
	t.Cleanup(func() { common.RetryTimes = oldRetries })
	const sig = "Invalid `signature` in `thinking` block"
	for _, tc := range []struct {
		name   string
		status int
		msg    string
		wire   int
	}{
		{"json500", 500, "messages.1.content.0: " + sig, 400},
		{"json400", 400, "messages.1.content.0: " + sig, 400},
		{"masked500", 500, "***.***.content.0: " + sig, 400},
		{"committedSSE", 200, "***.***.content.0: " + sig, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body, _ := common.Marshal(map[string]any{"type": "error", "error": map[string]any{"type": "api_error", "message": tc.msg + " (request id: synthetic-vendor)"}})
				if tc.status == 200 {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_demo\",\"model\":\"claude-opus-5-5\",\"usage\":{\"input_tokens\":1}}}\n\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"visible\"}}\n\ndata: "+string(body)+"\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				w.Write(body)
			}))
			t.Cleanup(srv.Close)
			ch := model.Channel{Id: 910299, Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "fixture", BaseURL: common.GetPointer(srv.URL)}
			ch.SetSetting(dto.ChannelSettings{PassThroughBodyEnabled: true})
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			id := "local-" + tc.name
			c.Request = httptest.NewRequest("POST", "/v1/messages", strings.NewReader(fmt.Sprintf(`{"model":"claude-opus-5-5","messages":[{"role":"user","content":"first"},{"role":"assistant","content":[{"type":"thinking","thinking":"","signature":"fixture"},{"type":"text","text":"ok"}]},{"role":"user","content":"next"}],"max_tokens":16,"stream":%t}`, tc.status == 200)))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set(common.RequestIdKey, id)
			common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
			common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
			common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
			common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, &ch, "claude-opus-5-5"))
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			Relay(c, types.RelayFormatClaude)
			wire := rec.Body.String()
			require.Equal(t, tc.wire, rec.Code)
			require.Contains(t, wire, "invalid_request_error")
			require.Contains(t, wire, id)
			require.NotContains(t, wire, "synthetic-vendor")
			require.EqualValues(t, 1, calls.Load())
			if tc.status == 200 {
				require.Contains(t, wire, "visible")
				require.Equal(t, 1, strings.Count(wire, "event: error"))
				require.NotContains(t, wire, "message_stop")
			}
			service.RecordFinalRequestFailure(c, time.Second)
			var row model.Log
			require.NoError(t, model.LOG_DB.Where("request_id = ? AND type = ?", id, model.LogTypeError).First(&row).Error)
			d, e := common.StrToMap(row.Other)
			require.NoError(t, e)
			require.Equal(t, "user_request", d["failure_class"])
			require.Equal(t, "thinking_signature", d["failure_category"])
			require.EqualValues(t, tc.wire, d["http_status"])
			require.EqualValues(t, 400, d["status_code"])
			admin := d["admin_info"].(map[string]any)
			require.EqualValues(t, tc.status, admin["upstream_status_code"])
			require.Contains(t, admin["error_message"], "synthetic-vendor")
			require.Len(t, admin["attempts"], 1)
			logs, err := model.GetLogByTokenId(token.Id)
			require.NoError(t, err)
			found := false
			for _, r := range logs {
				if r.RequestId == id {
					found = true
					require.Equal(t, types.ThinkingSignatureMessage, r.Content)
					require.NotContains(t, r.Other, "synthetic-vendor")
					require.NotContains(t, r.Other, "upstream_status_code")
					require.Contains(t, r.Other, `"error_code":"invalid_request_error"`)
				}
			}
			require.True(t, found)
		})
	}
}
