package service

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCancellationTransportProgress(t *testing.T) {
	for _, stage := range []string{"unknown", "waiting_headers", "waiting_body", "receiving_body", "retry"} {
		t.Run(stage, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil).WithContext(ctx)
			finish := BeginRequestCancellationObservation(c, time.Now().Add(-45*time.Second))
			defer finish()
			if stage != "unknown" {
				BeginCancellationHTTPAttempt(c)
			}
			if stage == "waiting_body" || stage == "receiving_body" || stage == "retry" {
				body := ObserveCancellationHTTPResponse(c, io.NopCloser(strings.NewReader("data: ping\n")))
				if stage != "waiting_body" {
					got, err := io.ReadAll(body)
					require.NoError(t, err)
					require.Equal(t, "data: ping\n", string(got))
				}
				require.NoError(t, body.Close())
			}
			if stage == "retry" {
				BeginCancellationHTTPAttempt(c)
			}
			cancel()
			finish()
			first := map[string]interface{}{}
			appendCancellationDiagnostics(c, types.NewClientCanceledError(), first, time.Minute)
			d := first["cancellation"].(CancellationDiagnostics)
			require.GreaterOrEqual(t, d.DurationMs, int64(45000))
			require.Less(t, d.DurationMs, int64(46000))
			want := stage
			if want == "retry" {
				want = "waiting_headers"
			}
			require.Equal(t, want, d.Phase)
			if stage == "unknown" {
				require.Nil(t, d.UpstreamResponseStarted)
			} else {
				require.NotNil(t, d.UpstreamResponseStarted)
				require.Equal(t, stage == "receiving_body", *d.UpstreamResponseStarted)
			}
			// A late read or retry must not overwrite the cancellation snapshot.
			body := ObserveCancellationHTTPResponse(c, io.NopCloser(strings.NewReader("late")))
			_, err := io.ReadAll(body)
			require.NoError(t, err)
			BeginCancellationHTTPAttempt(c)
			second := map[string]interface{}{}
			appendCancellationDiagnostics(c, types.NewClientCanceledError(), second, 2*time.Minute)
			require.Equal(t, first, second)
			finish() // idempotent cleanup; must not block
		})
	}
}

func TestCancellationDiagnosticsFinalLogAndFallback(t *testing.T) {
	c := failureLogContext(t)
	MarkRequestFailure(c, types.NewClientCanceledError())
	RecordFinalRequestFailure(c, 45*time.Second)
	var row model.Log
	require.NoError(t, model.LOG_DB.First(&row).Error)
	details, err := common.StrToMap(row.Other)
	require.NoError(t, err)
	diagnostic := details["admin_info"].(map[string]interface{})["cancellation"].(map[string]interface{})
	require.EqualValues(t, 45000, diagnostic["duration_ms"])
	require.Nil(t, diagnostic["upstream_response_started"])
	require.Equal(t, "unknown", diagnostic["phase"])
	require.NotContains(t, details, "cancellation")
	require.Equal(t, "client_canceled", details["failure_class"])
	logs, _, err := model.GetUserLogs(c.GetInt("id"), model.LogTypeError, 0, 0, "", "", 0, 20, "", "")
	require.NoError(t, err)
	require.Len(t, logs, 1)
	require.NotContains(t, logs[0].Other, "cancellation")
	admin := map[string]interface{}{}
	appendCancellationDiagnostics(c, types.NewErrorWithStatusCode(io.EOF, types.ErrorCodeBadResponseBody, 502), admin, time.Minute)
	require.Empty(t, admin)
}

func TestCancellationObservationNormalFinish(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx, cancel := context.WithCancel(context.Background())
	c.Request = httptest.NewRequest("POST", "/", nil).WithContext(ctx)
	finish := BeginRequestCancellationObservation(c, time.Now())
	finish()
	finish()
	cancel()
	finish()
	o := cancellationObservation(c)
	o.mu.Lock()
	defer o.mu.Unlock()
	require.Nil(t, o.frozen, "normal completion unregisters the observer")
}

func TestCancellationFreezesDownstreamDelivery(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx, cancel := context.WithCancel(context.Background())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil).WithContext(ctx)
	finish := BeginRequestCancellationObservation(c, time.Now().Add(-time.Second))
	defer finish()
	common.ObserveStreamDelivery(c, true, false, nil)
	common.ObserveStreamDelivery(c, false, true, nil)
	cancel()
	finish()
	admin := map[string]interface{}{}
	appendCancellationDiagnostics(c, types.NewClientCanceledError(), admin, time.Second)
	d := admin["cancellation"].(CancellationDiagnostics)
	require.NotNil(t, d.Delivery)
	require.EqualValues(t, 1, d.Delivery.Heartbeats)
	require.EqualValues(t, 1, d.Delivery.EffectiveFrames)
	require.GreaterOrEqual(t, *d.Delivery.FirstEffectiveMs, int64(1000))
	common.ObserveStreamDelivery(c, false, true, nil)
	again := map[string]interface{}{}
	appendCancellationDiagnostics(c, types.NewClientCanceledError(), again, time.Minute)
	require.Equal(t, admin, again)
}

func TestConsumeLogClientGoneFrozenDelivery(t *testing.T) {
	c := failureLogContext(t)
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}, StreamStatus: relaycommon.NewStreamStatus()}
	info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonClientGone, nil)
	generate := func() map[string]interface{} { return GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 1, 1, 1) }
	require.NotContains(t, generate()["admin_info"], "cancellation")
	start := time.Now().Add(-time.Second)
	finish := BeginRequestCancellationObservation(c, start)
	defer finish()
	body := ObserveCancellationHTTPResponse(c, io.NopCloser(strings.NewReader("received")))
	_, err := io.ReadAll(body)
	require.NoError(t, err)
	require.NoError(t, body.Close())
	common.ObserveStreamDelivery(c, true, false, nil)
	common.ObserveStreamDelivery(c, false, true, nil)
	common.ObserveStreamDelivery(c, false, false, io.ErrClosedPipe)
	other := generate()
	o := other["admin_info"].(map[string]interface{})["cancellation"].(CancellationDiagnostics)
	require.Equal(t, "receiving_body", o.Phase)
	require.True(t, *o.UpstreamResponseStarted)
	require.GreaterOrEqual(t, o.DurationMs, int64(1000))
	require.True(t, o.Delivery.Observed)
	require.True(t, o.Delivery.WriteFailed)
	require.EqualValues(t, 1, o.Delivery.Heartbeats)
	require.EqualValues(t, 1, o.Delivery.EffectiveFrames)
	require.NotNil(t, o.Delivery.FirstHeartbeatMs)
	require.NotNil(t, o.Delivery.FirstEffectiveMs)
	require.NotNil(t, o.Delivery.LastEffectiveAgoMs)
	common.ObserveStreamDelivery(c, true, false, nil)
	require.Equal(t, other["admin_info"], generate()["admin_info"])
	info.StreamStatus = relaycommon.NewStreamStatus()
	info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonDone, nil)
	require.NotContains(t, generate()["admin_info"], "cancellation")
	old := common.LogConsumeEnabled
	common.LogConsumeEnabled = true
	t.Cleanup(func() { common.LogConsumeEnabled = old })
	model.RecordConsumeLog(c, c.GetInt("id"), model.RecordConsumeLogParams{Quota: 3, Other: other, IsStream: true})
	var row model.Log
	require.NoError(t, model.LOG_DB.Where("type = ?", model.LogTypeConsume).First(&row).Error)
	require.Contains(t, row.Other, `"first_heartbeat_ms"`)
	require.Contains(t, row.Other, `"delivery"`)
	rows, _, err := model.GetUserLogs(c.GetInt("id"), model.LogTypeConsume, 0, 0, "", "", 0, 20, "", "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotContains(t, rows[0].Other, "admin_info")
	require.NotContains(t, rows[0].Other, "delivery")
	require.NotContains(t, rows[0].Other, "cancellation")
}
