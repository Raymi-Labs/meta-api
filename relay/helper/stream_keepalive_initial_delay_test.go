package helper

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// setInitialStreamPingDelayForTest must not be combined with t.Parallel: the
// value is read synchronously by StartStreamKeepAlive.
func setInitialStreamPingDelayForTest(t *testing.T, delay time.Duration) {
	t.Helper()
	previous := initialStreamPingDelay
	initialStreamPingDelay = delay
	t.Cleanup(func() { initialStreamPingDelay = previous })
}

func TestInitialStreamPingWait(t *testing.T) {
	require.Equal(t, 3*time.Second, DefaultInitialStreamPingDelay)
	require.Equal(t, DefaultInitialStreamPingDelay, initialStreamPingDelay)
	// Historical production callers disconnected at ~4s of silence.
	require.Less(t, DefaultInitialStreamPingDelay, 4*time.Second)
	require.Equal(t, 5*time.Second, MaxPingInterval, "the steady heartbeat interval is unchanged")
	for _, tc := range []struct {
		interval time.Duration
		want     time.Duration
	}{
		{1200 * time.Second, 3 * time.Second}, // legacy oversized value normalizes to 5s
		{0, 3 * time.Second},                  // default interval
		{MaxPingInterval, 3 * time.Second},
		{3 * time.Second, 3 * time.Second},
		{2 * time.Second, 2 * time.Second},
		{time.Second, time.Second},
		{10 * time.Millisecond, 10 * time.Millisecond},
	} {
		require.Equal(t, tc.want, initialStreamPingWait(NormalizeStreamPingInterval(tc.interval)), "interval=%s", tc.interval)
	}
}

func TestInitialStreamPingWaitDefensiveFallbacks(t *testing.T) {
	// An unnormalized period falls back to the default interval, capped by grace.
	for _, period := range []time.Duration{0, -time.Second} {
		require.Equal(t, min(DefaultPingInterval, DefaultInitialStreamPingDelay), initialStreamPingWait(period), "period=%s", period)
	}
	// A broken grace override must not make the first heartbeat fire at once.
	for _, delay := range []time.Duration{0, -time.Millisecond} {
		setInitialStreamPingDelayForTest(t, delay)
		require.Equal(t, DefaultInitialStreamPingDelay, initialStreamPingWait(MaxPingInterval), "delay=%s", delay)
		require.Equal(t, time.Second, initialStreamPingWait(time.Second), "delay=%s", delay)
		require.Equal(t, min(DefaultPingInterval, DefaultInitialStreamPingDelay), initialStreamPingWait(0), "delay=%s", delay)
	}
}

func TestStreamKeepAliveFirstPingTiming(t *testing.T) {
	const grace = 400 * time.Millisecond
	setInitialStreamPingDelayForTest(t, grace)
	for _, tc := range []struct {
		name     string
		interval time.Duration
		// silent is a window in which no ping may be written.
		silent time.Duration
		// within bounds when the first ping must have been written.
		within time.Duration
	}{
		{"period above grace waits for grace", MaxPingInterval, grace / 2, 3 * time.Second},
		{"period below grace pings by period", 20 * time.Millisecond, 0, grace - 100*time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			probe := &deliveryProbeWriter{ResponseWriter: c.Writer, writeReady: make(chan struct{}, 8)}
			c.Writer = probe
			start := time.Now()
			stop := StartStreamKeepAlive(c, tc.interval, types.RelayFormatClaude)
			defer stop()
			if tc.silent > 0 {
				select {
				case <-probe.writeReady:
					t.Fatalf("ping written after %s, before the %s grace", time.Since(start), grace)
				case <-time.After(tc.silent):
				}
			}
			select {
			case <-probe.writeReady:
			case <-time.After(tc.within - time.Since(start)):
				t.Fatalf("first ping not written within %s", tc.within)
			}
			elapsed := time.Since(start)
			if tc.silent > 0 {
				require.GreaterOrEqual(t, elapsed, grace-50*time.Millisecond)
			} else {
				require.Less(t, elapsed, grace)
			}
		})
	}
}
