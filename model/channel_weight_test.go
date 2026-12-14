package model

import (
	"math/rand"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRankWeightedIndicesDistributionAndFallback(t *testing.T) {
	maxUint := ^uint(0)
	for _, tc := range []struct {
		name    string
		weights []uint
		want    float64
	}{
		{"five to one", []uint{5, 1}, 5.0 / 6},
		{"positive before zero", []uint{5, 0}, 1},
		{"all zero", []uint{0, 0}, 0.5},
		{"large weights", []uint{maxUint, maxUint / 2}, 2.0 / 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rng := rand.New(rand.NewSource(12142026))
			pickRNG := rand.New(rand.NewSource(12142026))
			const trials = 12000
			first := 0
			for range trials {
				ordered := RankWeightedIndices(tc.weights, rng.ExpFloat64)
				require.Len(t, ordered, len(tc.weights))
				require.ElementsMatch(t, []int{0, 1}, ordered)
				require.Equal(t, ordered[0], PickWeightedIndex(tc.weights, pickRNG.ExpFloat64))
				if ordered[0] == 0 {
					first++
				}
			}
			require.InDelta(t, tc.want, float64(first)/trials, 0.02)
		})
	}
}

func TestRankWeightedIndicesDeterministicallyKeepsZeroWeightAsFallback(t *testing.T) {
	// The zero-weight entry draws a much smaller random clock, but positive
	// entries are still ranked first whenever any positive weight is present.
	draws := []float64{0.001, 5}
	next := 0
	ordered := RankWeightedIndices([]uint{0, 5}, func() float64 {
		value := draws[next]
		next++
		return value
	})
	require.Equal(t, []int{1, 0}, ordered)

	draws = []float64{0.1, 0.9}
	next = 0
	ordered = RankWeightedIndices([]uint{0, 0}, func() float64 {
		value := draws[next]
		next++
		return value
	})
	require.Equal(t, []int{0, 1}, ordered)
}

func TestGetRandomSatisfiedChannelMemoryUsesPositiveWeightFallback(t *testing.T) {
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	originalGroups := group2model2channels
	originalChannels := channelsIDM
	common.MemoryCacheEnabled = true
	priority := int64(0)
	zeroWeight := uint(0)
	positiveWeight := uint(5)
	group2model2channels = map[string]map[string][]int{
		"default": {"gpt-5.6-sol": {1, 2}},
	}
	channelsIDM = map[int]*Channel{
		1: {Id: 1, Weight: &zeroWeight, Priority: &priority},
		2: {Id: 2, Weight: &positiveWeight, Priority: &priority},
	}
	t.Cleanup(func() {
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		group2model2channels = originalGroups
		channelsIDM = originalChannels
	})

	draws := []float64{0.001, 5}
	next := 0
	channel, err := getRandomSatisfiedChannelWithDraw("default", "gpt-5.6-sol", 0, nil, nil, func() float64 {
		value := draws[next]
		next++
		return value
	})
	require.NoError(t, err)
	require.Equal(t, 2, channel.Id)
}

func TestGetChannelDatabaseUsesPositiveWeightFallback(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	originalDB, originalLogDB := DB, LOG_DB
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	DB, LOG_DB = db, db
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		DB, LOG_DB = originalDB, originalLogDB
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
	})
	require.NoError(t, db.AutoMigrate(&Channel{}, &Ability{}))

	zeroWeight := uint(0)
	positiveWeight := uint(5)
	channels := []Channel{
		{Id: 1, Key: "", Weight: &zeroWeight},
		{Id: 2, Key: "", Weight: &positiveWeight},
	}
	require.NoError(t, db.Create(&channels).Error)
	abilities := []Ability{
		{Group: "default", Model: "gpt-5.6-sol", ChannelId: 1, Enabled: true, Weight: zeroWeight, Priority: common.GetPointer[int64](0)},
		{Group: "default", Model: "gpt-5.6-sol", ChannelId: 2, Enabled: true, Weight: positiveWeight, Priority: common.GetPointer[int64](0)},
	}
	require.NoError(t, db.Create(&abilities).Error)

	draws := []float64{0.001, 5}
	next := 0
	channel, err := getChannelWithDraw("default", "gpt-5.6-sol", 0, nil, nil, func() float64 {
		value := draws[next]
		next++
		return value
	})
	require.NoError(t, err)
	require.Equal(t, 2, channel.Id)
}
