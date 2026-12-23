package routeinsight

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestLongMessageOccupancy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const name = "claude-test-age"
		weight := uint(1)
		peers := []*model.Channel{{Id: 1, Weight: &weight}, {Id: 2, Weight: &weight}}
		end := BeginLongMessage(1, name)
		require.Equal(t, []float64{1.5, 1}, LongMessagePenalties(peers, name))
		time.Sleep(2 * time.Minute)
		done := BeginLongMessage(1, name)
		time.Sleep(time.Minute)
		require.Equal(t, MessageLoad{Inflight: 2, TotalAge: 4 * time.Minute}, LongMessageLoad(1, name))
		require.Equal(t, []float64{2.4, 1}, LongMessagePenalties(peers, name))
		require.Empty(t, LongMessageLoad(1, "other"))
		require.Empty(t, LongMessageLoad(2, name))
		end()
		end()
		require.Equal(t, MessageLoad{Inflight: 1, TotalAge: time.Minute}, LongMessageLoad(1, name))
		time.Sleep(time.Hour)
		pruneLongMessages(time.Now())
		require.Equal(t, []float64{2, 1}, LongMessagePenalties(peers, name))
		done()
		require.Empty(t, LongMessageLoad(1, name))
		require.Equal(t, []float64{1, 1}, LongMessagePenalties(peers, name))
	})
}

func TestLongMessageHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const name = "claude-test-history"
		weight := uint(1)
		peers := []*model.Channel{{Id: 11, Weight: &weight}, {Id: 12, Weight: &weight}}
		for range 2 {
			RecordLongMessage(11, name, false, 20000, 400*time.Second)
			RecordLongMessage(12, name, false, 40000, 200*time.Second)
		}
		RecordLongMessage(11, name, false, 5, time.Second)
		require.Equal(t, []float64{1, 1}, LongMessagePenalties(peers, name), "too few long samples")
		RecordLongMessage(11, name, false, 20000, 400*time.Second)
		RecordLongMessage(12, name, false, 40000, 200*time.Second)
		require.Equal(t, 50.0, LongMessageLoad(11, name).TokensPerSecond)
		require.Equal(t, []float64{2, 1}, LongMessagePenalties(peers, name), "throughput effect is bounded")
		for range longMessageSamples {
			RecordLongMessage(11, name, true, 0, 0)
		}
		require.Equal(t, MessageLoad{Outcomes: longMessageSamples, Timeouts: longMessageSamples}, LongMessageLoad(11, name))
		require.Equal(t, []float64{3.4, 1}, LongMessagePenalties(peers, name))
		time.Sleep(longMessageWindow - time.Millisecond)
		require.Positive(t, LongMessageLoad(11, name).Timeouts)
		time.Sleep(time.Millisecond)
		require.Empty(t, LongMessageLoad(11, name))
		pruneLongMessages(time.Now())
		longMessages.RLock()
		defer longMessages.RUnlock()
		require.NotContains(t, longMessages.routes, routeKey{11, name})
	})
}

func TestLongMessageHighPressure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const name = "claude-test-busy"
		weight := uint(1)
		peers := []*model.Channel{{Id: 21, Weight: &weight}, {Id: 22, Weight: &weight}, {Id: 23}}
		for range 60 {
			defer BeginLongMessage(21, name)()
		}
		require.Equal(t, []float64{16, 1, 1}, LongMessagePenalties(peers, name))
		for range 15 {
			defer BeginLongMessage(22, name)()
		}
		time.Sleep(5 * time.Minute)
		require.Equal(t, []float64{61.0 / 16, 1, 1}, LongMessagePenalties(peers, name), "even if both are busy, keep the lower pressure route preferable")
	})
}

func TestLongMessageConcurrentCleanup(t *testing.T) {
	const name = "claude-test-parallel"
	var wg sync.WaitGroup
	for range 128 {
		wg.Go(func() {
			release := BeginLongMessage(31, name)
			defer release()
			_ = LongMessageLoad(31, name)
			pruneLongMessages(time.Now())
			release()
		})
	}
	wg.Wait()
	require.Empty(t, LongMessageLoad(31, name))
}
