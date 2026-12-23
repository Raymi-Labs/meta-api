package routeinsight

import (
	"math"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/model"
)

// Only comparable non-streaming Messages enter this table. One entry per
// channel and original model, independent of the number of in-flight calls.
const (
	longMessageWindow   = 15 * time.Minute
	longMessageSamples  = 12
	longMessageAgeScale = 5 * time.Minute
	minThroughputTokens = 16384
)

type longResult struct {
	at       time.Time
	timeout  bool
	tokens   int64
	duration time.Duration
}

type longState struct {
	epoch      time.Time
	active     int
	startSumMS int64
	recent     [longMessageSamples]longResult
	next       int
}

var longMessages = struct {
	sync.RWMutex
	routes map[routeKey]*longState
}{routes: make(map[routeKey]*longState)}

func longStateLocked(k routeKey, now time.Time) *longState {
	s := longMessages.routes[k]
	if s == nil && len(longMessages.routes) < maxHotAttemptBuckets {
		s = &longState{epoch: now}
		longMessages.routes[k] = s
	}
	return s
}

// BeginLongMessage tracks one admitted attempt, including retries. Accumulate
// monotonic offsets so reading total occupancy never scans individual requests.
func BeginLongMessage(channelID int, modelName string) func() {
	k := routeKey{channelID: channelID, model: modelName}
	longMessages.Lock()
	defer longMessages.Unlock()
	now := time.Now()
	s := longStateLocked(k, now)
	if s == nil {
		return func() {}
	}
	offset := now.Sub(s.epoch).Milliseconds()
	s.active++
	s.startSumMS += offset
	return sync.OnceFunc(func() {
		longMessages.Lock()
		defer longMessages.Unlock()
		s.active--
		s.startSumMS -= offset
		if s.active == 0 && s.recent[0].at.IsZero() {
			delete(longMessages.routes, k)
		}
	})
}

// RecordLongMessage only accepts successful deliveries or confirmed upstream
// timeouts. Short completions help estimate the timeout rate, not throughput.
func RecordLongMessage(channelID int, modelName string, timeout bool, outputTokens int64, elapsed time.Duration) {
	longMessages.Lock()
	defer longMessages.Unlock()
	now := time.Now()
	s := longStateLocked(routeKey{channelID: channelID, model: modelName}, now)
	if s == nil {
		return
	}
	s.recent[s.next] = longResult{at: now, timeout: timeout, tokens: outputTokens, duration: elapsed}
	s.next = (s.next + 1) % len(s.recent)
}

type MessageLoad struct {
	Inflight        int
	TotalAge        time.Duration
	Outcomes        int
	Timeouts        int
	TokensPerSecond float64
}

func LongMessageLoad(channelID int, modelName string) MessageLoad {
	longMessages.RLock()
	defer longMessages.RUnlock()
	s := longMessages.routes[routeKey{channelID: channelID, model: modelName}]
	if s == nil {
		return MessageLoad{}
	}
	now := time.Now()
	ageMS := int64(s.active)*now.Sub(s.epoch).Milliseconds() - s.startSumMS
	load := MessageLoad{Inflight: s.active, TotalAge: time.Duration(ageMS) * time.Millisecond}
	var tokens, seconds float64
	var samples int
	for _, r := range s.recent {
		if r.at.IsZero() || now.Sub(r.at) >= longMessageWindow {
			continue
		}
		load.Outcomes++
		if r.timeout {
			load.Timeouts++
			continue
		}
		if r.tokens >= minThroughputTokens && r.duration > 0 {
			tokens += float64(r.tokens)
			seconds += r.duration.Seconds()
			samples++
		}
	}
	if samples >= 3 {
		load.TokensPerSecond = tokens / seconds
	}
	return load
}

func pruneLongMessages(now time.Time) {
	longMessages.Lock()
	defer longMessages.Unlock()
	for k, s := range longMessages.routes {
		last := s.recent[(s.next+len(s.recent)-1)%len(s.recent)]
		if s.active == 0 && now.Sub(last.at) >= longMessageWindow {
			delete(longMessages.routes, k)
		}
	}
}

// LongMessagePenalties only compares available peers within the selected
// priority. A penalty changes draw odds, never eligibility or a capacity limit.
func LongMessagePenalties(channels []*model.Channel, modelName string) []float64 {
	loads := make([]MessageLoad, len(channels))
	var fastest float64
	for i, ch := range channels {
		if ch.Weight == nil || *ch.Weight == 0 {
			continue
		}
		loads[i] = LongMessageLoad(ch.Id, modelName)
		fastest = max(fastest, loads[i].TokensPerSecond)
	}
	penalties := make([]float64, len(channels))
	lightest := math.Inf(1)
	for i, l := range loads {
		if channels[i].Weight == nil || *channels[i].Weight == 0 {
			continue
		}
		// Two new calls halve the effective weight. Occupied time adds at
		// most as much pressure again. Smooth very small timeout samples.
		active := float64(l.Inflight)
		age := min(active, float64(l.TotalAge)/float64(longMessageAgeScale))
		pressure := 1 + (active+age)/2
		failures := 1 + 3*float64(l.Timeouts)/float64(l.Outcomes+3)
		speed := 1.0
		if l.TokensPerSecond > 0 {
			speed = min(2.0, fastest/l.TokensPerSecond)
		}
		penalties[i] = pressure * failures * speed
		lightest = min(lightest, penalties[i])
	}
	// Cap relative odds, not absolute load. Busy peers still differ when
	// every channel has dozens of outstanding requests.
	for i, p := range penalties {
		penalties[i] = max(1.0, min(16.0, p/lightest))
	}
	return penalties
}
