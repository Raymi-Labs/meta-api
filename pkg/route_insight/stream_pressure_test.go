package routeinsight

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStreamPressureBeforeFirstSample(t *testing.T) {
	useTestDB(t)
	t.Cleanup(SetHealthForTesting())
	const name = "live-only"
	for range 2 {
		t.Cleanup(MarkStreamStalled(19, name, "a"))
	}
	t.Cleanup(MarkStreamStalled(19, "other", "a"))
	t.Cleanup(MarkStreamStalled(20, name, "a"))
	require.Equal(t, StatusUnknown, Health(19, name).Status)
	end := MarkStreamStalled(19, name, "b")
	t.Cleanup(end)
	require.Equal(t, ReasonStreamStallPressure, Health(19, name).Reason)
	routes, fresh := UnhealthyRoutes()
	require.True(t, fresh)
	require.Equal(t, []UnhealthyRoute{{ChannelID: 19, Model: name, Reason: ReasonStreamStallPressure}}, routes)
	reports, err := ChannelReports(t.Context(), time.Now(), 15, name)
	require.NoError(t, err)
	require.Len(t, reports, 2)
	for _, r := range reports {
		require.Equal(t, ReasonStreamStallPressure, r.CurrentReason)
		require.Nil(t, r.SuccessRate)
		require.Zero(t, r.Window.Attempts)
		require.Zero(t, r.Window.ServiceFailure)
	}
	filtered, err := ChannelReports(t.Context(), time.Now(), 15, "other")
	require.NoError(t, err)
	require.Empty(t, filtered)
	at := snapshotAt.Swap(1)
	require.Equal(t, "stale_snapshot", Health(19, name).Reason)
	_, fresh = UnhealthyRoutes()
	require.False(t, fresh)
	snapshotAt.Store(at)
	end()
	end()
	require.Equal(t, StatusUnknown, Health(19, name).Status)
	routes, _ = UnhealthyRoutes()
	require.Empty(t, routes)
}

func TestStreamTimeoutBurstExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const name = "short-burst"
		key := routeKey{21, name}
		defer SetHealthForTesting(HealthEntry{ChannelID: 21, Model: name, Health: RouteHealth{Status: StatusUnhealthy, Reason: ReasonSlowTTFT}})()
		a := Attempt{ChannelID: 21, Model: name, Group: "pool", Outcome: OutcomeServiceFailure, StreamTimeout: true}
		for _, outcome := range []Outcome{OutcomeSuccess, OutcomeBadRequest, OutcomeClientCanceled, OutcomeLocalDelivery, OutcomeCapacityRejected} {
			ignored := a
			ignored.Outcome = outcome
			recordStreamTimeout(ignored)
		}
		probe := a
		probe.Probe = true
		recordStreamTimeout(probe)
		header := a
		header.StreamTimeout = false
		recordStreamTimeout(header)
		recordStreamTimeout(a)
		require.Equal(t, ReasonSlowTTFT, Health(21, name).Reason)
		time.Sleep(31 * time.Second)
		recordStreamTimeout(a)
		require.Equal(t, ReasonSlowTTFT, Health(21, name).Reason)
		time.Sleep(5 * time.Second)
		recordStreamTimeout(a)
		require.Equal(t, ReasonStreamTimeoutBurst, Health(21, name).Reason)
		time.Sleep(59 * time.Second)
		require.Equal(t, ReasonStreamTimeoutBurst, Health(21, name).Reason)
		time.Sleep(time.Second)
		require.Equal(t, ReasonSlowTTFT, Health(21, name).Reason, "restore snapshot even before cleanup")
		pruneStreamPressure(time.Now())
		require.NotContains(t, streams.routes, key)
	})
}

func TestConcurrentStreamPressureCleanup(t *testing.T) {
	t.Cleanup(SetHealthForTesting())
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			for range 100 {
				done := MarkStreamStalled(22, "concurrent", "g")
				Health(22, "concurrent")
				UnhealthyRoutes()
				pruneStreamPressure(time.Now())
				done()
			}
		})
	}
	wg.Wait()
	require.NotContains(t, streams.routes, routeKey{22, "concurrent"})
}
