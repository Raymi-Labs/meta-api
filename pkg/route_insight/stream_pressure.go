package routeinsight

import (
	"sync"
	"time"
)

const (
	ReasonStreamStallPressure = "stream_stall_pressure"
	ReasonStreamTimeoutBurst  = "stream_timeout_burst"
	stalledStreamThreshold    = 3
	timeoutPairWindow         = 30 * time.Second
	timeoutAvoidance          = time.Minute
)

// Only scanners that have already crossed the warning interval enter this
// table. Normal tokens never acquire its lock. The persisted window remains
// the cross-replica source of truth for completed attempts.
var streams = struct {
	sync.RWMutex
	routes map[routeKey]*streamPressure
}{routes: make(map[routeKey]*streamPressure)}

type streamPressure struct {
	stalled      int
	byGroup      map[string]int
	lastTimeout  time.Time
	timeoutGroup string
	avoidUntil   time.Time
}

func (s *streamPressure) reason(now time.Time) string {
	switch {
	case now.Before(s.avoidUntil):
		return ReasonStreamTimeoutBurst
	case s.stalled >= stalledStreamThreshold:
		return ReasonStreamStallPressure
	default:
		return ""
	}
}

func (s *streamPressure) expired(now time.Time) bool {
	return s.stalled == 0 && !now.Before(s.avoidUntil) && now.Sub(s.lastTimeout) > timeoutPairWindow
}

// Caller holds the write lock. At capacity, keep tracking existing routes
// and let new ones use ordinary health sampling.
func streamStateLocked(k routeKey) *streamPressure {
	s := streams.routes[k]
	if s == nil && len(streams.routes) < maxHotAttemptBuckets {
		s = &streamPressure{byGroup: make(map[string]int)}
		streams.routes[k] = s
	}
	return s
}

// MarkStreamStalled returns a release function for this particular wait.
// The scanner must release on progress, cancellation and every terminal path.
func MarkStreamStalled(channelID int, model, group string) func() {
	k := routeKey{channelID: channelID, model: model}
	streams.Lock()
	defer streams.Unlock()
	s := streamStateLocked(k)
	if s == nil {
		return func() {}
	}
	s.stalled++
	s.byGroup[group]++
	return sync.OnceFunc(func() {
		streams.Lock()
		defer streams.Unlock()
		s.stalled--
		s.byGroup[group]--
		if s.byGroup[group] == 0 {
			delete(s.byGroup, group)
		}
		if s.expired(time.Now()) {
			delete(streams.routes, k)
		}
	})
}

func recordStreamTimeout(a Attempt) {
	if a.Probe || a.Outcome != OutcomeServiceFailure || !a.StreamTimeout {
		return
	}
	k := routeKey{channelID: a.ChannelID, model: a.Model}
	streams.Lock()
	defer streams.Unlock()
	s := streamStateLocked(k)
	if s == nil {
		return
	}
	now := time.Now()
	if !s.lastTimeout.IsZero() && now.Sub(s.lastTimeout) <= timeoutPairWindow {
		s.avoidUntil = now.Add(timeoutAvoidance)
	}
	s.lastTimeout, s.timeoutGroup = now, a.Group
}

func pruneStreamPressure(now time.Time) {
	streams.Lock()
	defer streams.Unlock()
	for k, s := range streams.routes {
		if s.expired(now) {
			delete(streams.routes, k)
		}
	}
}

func streamReason(k routeKey) string {
	streams.RLock()
	defer streams.RUnlock()
	if s := streams.routes[k]; s != nil {
		return s.reason(time.Now())
	}
	return ""
}

// Include routes with no completed samples yet in both admin reports.
// Do not synthesize an attempt or alter historical success rates.
func liveStreamRoutes() map[routeKey][]string {
	streams.RLock()
	defer streams.RUnlock()
	now := time.Now()
	live := make(map[routeKey][]string)
	for k, s := range streams.routes {
		if s.reason(now) == "" {
			continue
		}
		for g := range s.byGroup {
			live[k] = append(live[k], g)
		}
		if now.Before(s.avoidUntil) && s.byGroup[s.timeoutGroup] == 0 {
			live[k] = append(live[k], s.timeoutGroup)
		}
	}
	return live
}
