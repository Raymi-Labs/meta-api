package model

import (
	"math/rand"
	"sort"
)

type weightedIndex struct {
	index  int
	backup bool
	score  float64
}

// Independent exponential draws give the first positive channel probability
// weight/sum(weights) without accumulating potentially overflowing integers.
func channelDraw(index int, weight uint, draw func() float64) weightedIndex {
	score := draw()
	if weight > 0 {
		score /= float64(weight)
	}
	return weightedIndex{index: index, backup: weight == 0, score: score}
}

func (w weightedIndex) before(other weightedIndex) bool {
	if w.backup != other.backup {
		return !w.backup
	}
	return w.score < other.score
}

// RankWeightedIndices samples without replacement. Zero weights are shuffled
// uniformly after positive weights, including when the whole tier is zero.
func RankWeightedIndices(weights []uint, draw func() float64) []int {
	return RankWeightedIndicesWithPenalty(weights, nil, draw)
}

// RankWeightedIndicesWithPenalty scales exponential scores without rounding
// positive weights down to zero. A nil slice preserves the configured odds.
func RankWeightedIndicesWithPenalty(weights []uint, penalties []float64, draw func() float64) []int {
	if draw == nil {
		draw = rand.ExpFloat64
	}
	values := make([]weightedIndex, len(weights))
	for i, weight := range weights {
		values[i] = channelDraw(i, weight, draw)
		if weight > 0 && i < len(penalties) && penalties[i] > 1 {
			values[i].score *= penalties[i]
		}
	}
	sort.SliceStable(values, func(i, j int) bool { return values[i].before(values[j]) })
	ordered := make([]int, len(values))
	for i, value := range values {
		ordered[i] = value.index
	}
	return ordered
}

// PickWeightedIndex finds the same first item in a single pass while the
// channel cache is read-locked. An empty tier has no candidate.
func PickWeightedIndex(weights []uint, draw func() float64) int {
	if draw == nil {
		draw = rand.ExpFloat64
	}
	best := weightedIndex{index: -1}
	for i, weight := range weights {
		candidate := channelDraw(i, weight, draw)
		if best.index < 0 || candidate.before(best) {
			best = candidate
		}
	}
	return best.index
}
