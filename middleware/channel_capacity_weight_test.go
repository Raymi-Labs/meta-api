package middleware

import (
	"math/rand"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/stretchr/testify/require"
)

func TestCapacityRoutingUsesZeroWeightAfterPositiveCapacityIsFull(t *testing.T) {
	forceMemoryMode(t)
	config := `{"max_concurrency":1}`
	high := &model.Channel{Id: 992601, Setting: &config, Weight: common.GetPointer(uint(5))}
	fallback := &model.Channel{Id: 992602, Setting: &config, Weight: common.GetPointer(uint(0))}
	channels := []*model.Channel{fallback, high}
	require.Equal(t, high.Id, RankChannelsByCapacityAndWeight(channels)[0].Id)
	admission := TryAcquireChannelCapacity(high.Id, 1, 0, time.Minute, "weighted-regression")
	require.True(t, admission.Acquired)
	t.Cleanup(admission.Release)
	ranked := RankChannelsByCapacityAndWeight(channels)
	require.Equal(t, fallback.Id, ranked[0].Id, "未满零权重渠道是满载正权重渠道的备用")
	require.Equal(t, high.Id, ranked[1].Id, "快照满载候选仍需保留，供原子准入复核")
	require.Equal(t, fallback.Id, channels[0].Id, "排序不能修改调用方候选顺序")
}

func TestCapacityRoutingWeightedShareAcrossNonFullPressure(t *testing.T) {
	config := `{"max_concurrency":100,"rpm_limit":100}`
	for _, tc := range []struct {
		name    string
		weights [2]uint
		usage   map[int]ChannelCapacityUsage
		want    float64
	}{
		{"idle", [2]uint{5, 1}, nil, 5.0 / 6},
		{"unequal pressure", [2]uint{5, 1}, map[int]ChannelCapacityUsage{1: {Inflight: 80, RpmUsed: 80}, 2: {Inflight: 10, RpmUsed: 10}}, 5.0 / 6},
		{"positive before zero", [2]uint{5, 0}, nil, 1},
		{"all zero", [2]uint{0, 0}, nil, 0.5},
		{"large weights", [2]uint{^uint(0), (^uint(0)) / 2}, nil, 2.0 / 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channels := []*model.Channel{{Id: 1, Setting: &config, Weight: &tc.weights[0]}, {Id: 2, Setting: &config, Weight: &tc.weights[1]}}
			rng := rand.New(rand.NewSource(10611))
			const trials = 12000
			first := 0
			for i := 0; i < trials; i++ {
				ranked := rankChannelsByCapacityAndWeight(channels, nil, tc.usage, rng.ExpFloat64, "")
				require.Len(t, ranked, 2)
				require.NotEqual(t, ranked[0].Id, ranked[1].Id)
				if ranked[0].Id == 1 {
					first++
				}
			}
			require.InDelta(t, tc.want, float64(first)/trials, 0.02)
			require.Equal(t, 1, channels[0].Id)
		})
	}
}

func TestCapacityRoutingCapacityPrecedesWeight(t *testing.T) {
	config := `{"max_concurrency":10,"rpm_limit":10}`
	channels := []*model.Channel{
		{Id: 1, Setting: &config, Weight: common.GetPointer(uint(100))},
		{Id: 2, Setting: &config, Weight: common.GetPointer(uint(0))},
	}
	for _, tc := range []struct {
		name   string
		usage  ChannelCapacityUsage
		limits map[int]int
	}{
		{"concurrency full", ChannelCapacityUsage{Inflight: 10}, nil},
		{"rpm full", ChannelCapacityUsage{RpmUsed: 10}, nil},
		{"over limit", ChannelCapacityUsage{Inflight: 20}, nil},
		{"dynamic zero", ChannelCapacityUsage{}, map[int]int{1: 0}},
		{"dynamic shrink", ChannelCapacityUsage{Inflight: 2}, map[int]int{1: 2}},
		{"dynamic cannot raise static", ChannelCapacityUsage{Inflight: 10}, map[int]int{1: 20}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ranked := rankChannelsByCapacityAndWeight(channels, tc.limits, map[int]ChannelCapacityUsage{1: tc.usage}, func() float64 { return 1 }, "")
			require.Equal(t, 2, ranked[0].Id)
			require.Equal(t, 1, ranked[1].Id, "快照已满也保留候选，让原子准入复核新释放的容量")
		})
	}
}

func TestCapacityRoutingSnapshotFailureKeepsWeightAndRejectsAdmission(t *testing.T) {
	oldEnabled, oldClient := common.RedisEnabled, common.RDB
	common.RedisEnabled, common.RDB = true, nil
	t.Cleanup(func() { common.RedisEnabled, common.RDB = oldEnabled, oldClient })
	config := `{"max_concurrency":10,"rpm_limit":10}`
	channels := []*model.Channel{{Id: 1, Setting: &config, Weight: common.GetPointer(uint(0))}, {Id: 2, Setting: &config, Weight: common.GetPointer(uint(5))}}
	ranked := RankChannelsByCapacityAndWeight(channels)
	require.Equal(t, 2, ranked[0].Id)
	admission := TryAcquireChannelCapacity(ranked[0].Id, 10, 10, time.Minute, "backend-failed")
	require.False(t, admission.Acquired)
	require.Equal(t, ChannelAdmissionBackendUnavailable, admission.Reason)
}

func TestCapacityRoutingFallbackAfterAtomicRejection(t *testing.T) {
	forceMemoryMode(t)
	config := `{"max_concurrency":1,"rpm_limit":10}`
	channels := []*model.Channel{{Id: 992611, Setting: &config, Weight: common.GetPointer(uint(5))}, {Id: 992612, Setting: &config, Weight: common.GetPointer(uint(0))}}
	// Both channels were free at snapshot time; another request wins the first slot.
	draws := []float64{0.1, 0.9}
	drawIndex := 0
	ranked := rankChannelsByCapacityAndWeight(channels, nil, nil, func() float64 {
		value := draws[drawIndex]
		drawIndex++
		return value
	}, "")
	busy := TryAcquireChannelCapacity(channels[0].Id, 1, 10, time.Minute, "racer")
	require.True(t, busy.Acquired)
	t.Cleanup(busy.Release)
	chosen := 0
	for _, ch := range ranked {
		admission := TryAcquireChannelCapacity(ch.Id, 1, 10, time.Minute, "request")
		if admission.Acquired {
			chosen = ch.Id
			t.Cleanup(admission.Release)
			break
		}
		require.Equal(t, ChannelAdmissionConcurrencyLimited, admission.Reason)
	}
	require.Equal(t, channels[1].Id, chosen)
}

func TestCapacityRoutingDeduplicatesCandidates(t *testing.T) {
	config := `{"max_concurrency":10,"rpm_limit":10}`
	zeroWeight := &model.Channel{Id: 992621, Setting: &config, Weight: common.GetPointer(uint(0))}
	positiveWeight := &model.Channel{Id: 992622, Setting: &config, Weight: common.GetPointer(uint(5))}
	draws := []float64{0.2, 0.1}
	next := 0
	ranked := rankChannelsByCapacityAndWeight([]*model.Channel{zeroWeight, positiveWeight, positiveWeight}, nil, nil, func() float64 {
		value := draws[next]
		next++
		return value
	}, "")
	require.Len(t, ranked, 2)
	require.Equal(t, positiveWeight.Id, ranked[0].Id)
	require.Equal(t, zeroWeight.Id, ranked[1].Id)
	forceMemoryMode(t)
	require.Empty(t, RankChannelsByCapacityAndWeight([]*model.Channel{nil}))
	require.Equal(t, ranked, RankChannelsByCapacityAndWeight([]*model.Channel{nil, zeroWeight, positiveWeight, positiveWeight}))
}

// Compare identical random draws and arrival patterns. A round represents a
// burst admitted before the first completion. No upstream capacity is assumed.
func TestLongMessageBurstDistribution(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const rounds, size = 1000, 16
		const name = "claude-burst"
		var peers []*model.Channel
		for id := 1; id <= 4; id++ {
			peers = append(peers, &model.Channel{Id: id, Weight: common.GetPointer(uint(1))})
		}
		simulate := func(loadModel string) int {
			rng := rand.New(rand.NewSource(123))
			peaks := 0
			for range rounds {
				var counts [5]int
				var release [size]func()
				for i := range size {
					ranked := rankChannelsByCapacityAndWeight(peers, nil, nil, rng.ExpFloat64, loadModel)
					first := ranked[0].Id
					counts[first]++
					release[i] = routeinsight.BeginLongMessage(first, name)
				}
				peaks += max(counts[1], counts[2], counts[3], counts[4])
				for _, end := range release {
					end()
				}
			}
			return peaks
		}
		base, adjusted := simulate(""), simulate(name)
		t.Logf("mean maximum requests per channel across %d bursts of %d: static %.3f, load-aware %.3f", rounds, size, float64(base)/rounds, float64(adjusted)/rounds)
		require.Less(t, adjusted, base)
	})
}

func TestLongMessagePressureRespectsCapacityAndWeights(t *testing.T) {
	const name = "claude-capacity"
	cfg := `{"max_concurrency":100,"rpm_limit":100}`
	peers := []*model.Channel{
		{Id: 1231, Setting: &cfg, Weight: common.GetPointer(uint(5))},
		{Id: 1232, Setting: &cfg, Weight: common.GetPointer(uint(1))},
		{Id: 1233, Setting: &cfg, Weight: common.GetPointer(uint(0))},
	}
	draw := func() float64 { return 1 }
	rank := func(modelName string, usage map[int]ChannelCapacityUsage) []*model.Channel {
		return rankChannelsByCapacityAndWeight(peers, nil, usage, draw, modelName)
	}
	require.Equal(t, peers, rank(name, nil))
	var release []func()
	for range 12 {
		end := routeinsight.BeginLongMessage(1231, name)
		defer end()
		release = append(release, end)
	}
	require.Equal(t, 1232, rank(name, nil)[0].Id)
	require.Equal(t, 1233, rank(name, nil)[2].Id)
	require.Equal(t, peers, rank("", nil))
	require.Equal(t, peers, rank("claude-other", nil))
	require.Equal(t, 1231, rank(name, map[int]ChannelCapacityUsage{1232: {RpmUsed: 100}})[0].Id)
	require.Equal(t, 1233, rank(name, map[int]ChannelCapacityUsage{1232: {RpmUsed: 100}, 1231: {Inflight: 100}})[0].Id)
	require.Equal(t, uint(5), *peers[0].Weight)
	for _, end := range release {
		end()
	}
	require.Equal(t, peers, rank(name, nil))
}
