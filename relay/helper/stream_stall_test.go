package helper

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestStreamStallProgressAndCleanup(t *testing.T) {
	const timeout = 80 * time.Millisecond
	for _, tc := range []struct {
		name             string
		options          StreamScannerOptions
		limit            time.Duration
		progress, cancel bool
		want             relaycommon.StreamEndReason
	}{
		{"metadata_does_not_extend", StreamScannerOptions{EffectiveOutput: func(d string) bool { return d == "token" }}, timeout, false, false, relaycommon.StreamEndReasonTimeout},
		{"effective_output_extends", StreamScannerOptions{EffectiveOutput: func(d string) bool { return d == "token" }}, timeout, true, false, relaycommon.StreamEndReasonDone},
		{"disabled", StreamScannerOptions{EffectiveOutput: func(string) bool { return false }}, 0, false, false, relaycommon.StreamEndReasonDone},
		{"untracked_protocol", StreamScannerOptions{}, timeout, false, false, relaycommon.StreamEndReasonDone},
		{"downstream_cancels", StreamScannerOptions{EffectiveOutput: func(string) bool { return false }}, timeout, false, true, relaycommon.StreamEndReasonClientGone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				c.Request = httptest.NewRequestWithContext(WithStreamStallTimeoutForTesting(ctx, tc.limit), "POST", "/v1/messages", nil)
				r, w := io.Pipe()
				info := &relaycommon.RelayInfo{DisablePing: true}
				closed := make(chan struct{})
				go func() {
					defer close(closed)
					defer w.Close()
					for i := 0; i < 4; i++ {
						if _, e := io.WriteString(w, "\n: keepalive\nevent: ping\ndata: heartbeat\n"); e != nil {
							return
						}
						if tc.progress {
							_, _ = io.WriteString(w, "data: token\n")
						}
						if tc.cancel && i == 1 {
							cancel()
							return
						}
						time.Sleep(timeout / 3)
					}
					_, _ = io.WriteString(w, "data: [DONE]\n")
				}()
				start := time.Now()
				StreamScannerWithOptions(c, &http.Response{Body: r}, info, tc.options, func(string) bool { return true })
				require.Equal(t, tc.want, info.StreamStatus.EndReason)
				if tc.want == relaycommon.StreamEndReasonTimeout {
					require.Equal(t, timeout, time.Since(start))
				}
				<-closed
			})
		})
	}
}

func TestStreamPressureExcludesDownstreamAndCompletedChat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		defer routeinsight.SetHealthForTesting()()
		for range 2 {
			defer routeinsight.MarkStreamStalled(42, "chat", "group")()
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequestWithContext(WithStreamStallTimeoutForTesting(t.Context(), 110*time.Second), "POST", "/v1/chat/completions", nil)
		r, w := io.Pipe()
		defer w.Close()
		info := &relaycommon.RelayInfo{DisablePing: true, StreamRouteModel: "chat", StreamRouteGroup: "group", ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 42}}
		completed := false
		done := make(chan struct{})
		go func() {
			defer close(done)
			StreamScannerWithOptions(c, &http.Response{Body: r}, info, StreamScannerOptions{
				EffectiveOutput: func(d string) bool { return d == "token" },
				Completed:       func() bool { return completed },
			}, func(d string) bool {
				if d == "token" {
					time.Sleep(31 * time.Second) // downstream write
				}
				completed = d == "finish"
				return true
			})
		}()
		_, err := io.WriteString(w, "data: token\n")
		require.NoError(t, err)
		time.Sleep(60 * time.Second)
		synctest.Wait()
		require.Equal(t, routeinsight.StatusUnknown, routeinsight.Health(42, "chat").Status)
		time.Sleep(time.Second)
		synctest.Wait()
		require.Equal(t, routeinsight.ReasonStreamStallPressure, routeinsight.Health(42, "chat").Reason)
		_, err = io.WriteString(w, "data: finish\n")
		require.NoError(t, err)
		synctest.Wait()
		require.Equal(t, routeinsight.StatusUnknown, routeinsight.Health(42, "chat").Status)
		time.Sleep(31 * time.Second)
		synctest.Wait()
		require.Equal(t, routeinsight.StatusUnknown, routeinsight.Health(42, "chat").Status)
		_, err = io.WriteString(w, "data: [DONE]\n")
		require.NoError(t, err)
		<-done
		require.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
	})
}

func TestStreamFirstOutputAndSubsequentDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name    string
		finish  bool
		want    relaycommon.StreamEndReason
		elapsed time.Duration
	}{
		{"late_first_output_completes", true, relaycommon.StreamEndReasonDone, 601 * time.Second},
		{"second_delta_renews_shorter_deadline", false, relaycommon.StreamEndReasonTimeout, 879 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequestWithContext(t.Context(), "POST", "/v1/messages", nil)
				reader, writer := io.Pipe()
				info := &relaycommon.RelayInfo{DisablePing: true}
				finished := make(chan struct{})
				defer func() { <-finished }()
				go func() {
					defer close(finished)
					defer writer.Close()
					for range 5 {
						if _, err := io.WriteString(writer, "data: ping\n\n"); err != nil {
							return
						}
						time.Sleep(119 * time.Second)
					}
					time.Sleep(4 * time.Second)
					_, _ = io.WriteString(writer, "data: token\n\n") // t=599s
					if tc.finish {
						time.Sleep(2 * time.Second)
						_, _ = io.WriteString(writer, "data: [DONE]\n\n")
						return
					}
					time.Sleep(100 * time.Second)
					_, _ = io.WriteString(writer, "data: token\n\n") // t=699s
					time.Sleep(100 * time.Second)
					_, _ = io.WriteString(writer, "data: ping\n\n")
					time.Sleep(100 * time.Second)
				}()
				start := time.Now()
				StreamScannerWithOptions(c, &http.Response{Body: reader}, info, StreamScannerOptions{
					EffectiveOutput: func(data string) bool { return data == "token" },
				}, func(string) bool { return true })
				require.Equal(t, tc.want, info.StreamStatus.EndReason)
				require.Equal(t, tc.elapsed, time.Since(start))
			})
		})
	}
}
