package helper

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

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
