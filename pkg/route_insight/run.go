package routeinsight

import (
	"context"
	"errors"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const (
	FlushInterval    = 5 * time.Second
	SnapshotInterval = 15 * time.Second
	ShortWindow      = 5 * time.Minute
	LongWindow       = 15 * time.Minute
	// A snapshot older than this is treated as no data, never as healthy.
	staleAfter = 2 * time.Minute
)

var (
	enabled         = common.GetEnvOrDefaultBool("ROUTE_INSIGHT_ENABLED", true)
	attempts        = newAttemptCollector(model.SaveRouteAttemptSnapshots)
	hourlyShadows   = newShadowCollector(ShadowHourSeconds, model.SaveRouteShadowSnapshots)
	minuteShadows   = newShadowCollector(AttemptBucketSeconds, model.SaveRouteShadowMinuteSnapshots)
	startOnce       sync.Once
	snapshotMu      sync.RWMutex
	snapshot        = map[routeKey]RouteHealth{}
	snapshotAt      atomic.Int64
	snapshotFailing atomic.Bool
)

type routeKey struct {
	channelID int
	model     string
}

// Enabled covers attempt telemetry and shadow decisions. Ordered routing also
// consumes its health snapshot. Set ROUTE_INSIGHT_ENABLED=false to stop collection.
func Enabled() bool {
	return enabled
}

func start() {
	if !enabled {
		return
	}
	startOnce.Do(func() { go run() })
}

// Start launches flushing and the health snapshot loop at boot, so a fresh
// instance reports real health before it has served any request itself.
func Start() {
	start()
}

func RecordAttempt(a Attempt) {
	if !enabled {
		return
	}
	start()
	recordStreamTimeout(a)
	attempts.record(a)
}

func RecordShadow(o ShadowObservation) {
	if !enabled {
		return
	}
	start()
	if o.At.IsZero() {
		o.At = time.Now()
	}
	hourlyShadows.observe(o)
	minuteShadows.observe(o)
}

func FinishRequest(modelName string, delivered bool, attemptCount int) {
	if !enabled {
		return
	}
	start()
	now := time.Now()
	hourlyShadows.finishRequest(modelName, delivered, attemptCount, now)
	minuteShadows.finishRequest(modelName, delivered, attemptCount, now)
}

// Health reads the shared background snapshot (all replicas, via the DB).
// The request path never queries the database.
func Health(channelID int, modelName string) RouteHealth {
	start()
	if !snapshotFresh(snapshotAt.Load()) {
		return RouteHealth{Status: StatusUnknown, Reason: "stale_snapshot"}
	}
	k := routeKey{channelID: channelID, model: modelName}
	snapshotMu.RLock()
	h, ok := snapshot[k]
	snapshotMu.RUnlock()
	if !ok {
		h = RouteHealth{Status: StatusUnknown, Reason: "no_samples"}
	}
	if reason := streamReason(k); reason != "" {
		h.Status, h.Reason, h.RateBasis = StatusUnhealthy, reason, nil
	}
	return h
}

type UnhealthyRoute struct {
	ChannelID int        `json:"channel_id"`
	Model     string     `json:"model"`
	Reason    string     `json:"reason"`
	RateBasis *RateBasis `json:"rate_basis,omitempty"`
}

// UnhealthyRoutes lists the snapshot's unhealthy channel/model routes. The
// bool is false when the snapshot is missing or stale (state then unknown).
func UnhealthyRoutes() ([]UnhealthyRoute, bool) {
	start()
	if !snapshotFresh(snapshotAt.Load()) {
		return nil, false
	}
	keys := liveStreamRoutes()
	snapshotMu.RLock()
	for key, health := range snapshot {
		if health.Status == StatusUnhealthy {
			keys[key] = nil
		}
	}
	snapshotMu.RUnlock()
	routes := make([]UnhealthyRoute, 0, len(keys))
	for key := range keys {
		health := Health(key.channelID, key.model)
		if health.Status == StatusUnhealthy {
			routes = append(routes, UnhealthyRoute{ChannelID: key.channelID, Model: key.model, Reason: health.Reason, RateBasis: health.RateBasis})
		}
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].ChannelID != routes[j].ChannelID {
			return routes[i].ChannelID < routes[j].ChannelID
		}
		return routes[i].Model < routes[j].Model
	})
	return routes, true
}

func snapshotFresh(at int64) bool {
	return at > 0 && time.Now().Unix()-at <= int64(staleAfter/time.Second)
}

// A failed refresh does not invalidate the last good snapshot before its TTL.
func SnapshotState() (at int64, failing, fresh bool) {
	at = snapshotAt.Load()
	return at, snapshotFailing.Load(), snapshotFresh(at)
}

func RecentDisagreements(modelName string) []RecentSample {
	return minuteShadows.recentSamples(modelName)
}

func Flush(ctx context.Context) error {
	return flush(ctx, time.Now())
}

func flush(ctx context.Context, now time.Time) error {
	return errors.Join(attempts.flush(ctx, now), hourlyShadows.flush(ctx, now), minuteShadows.flush(ctx, now))
}

// Two scheduled tests must fit in the evidence window. Bound stale tests even
// when the configured schedule is extremely sparse; no new probes are started.
func probeEvidenceWindow() time.Duration {
	monitor := operation_setting.GetMonitorSetting()
	if !monitor.AutoTestChannelEnabled || !(monitor.AutoTestChannelMinutes > 0) {
		return ShortWindow
	}
	if monitor.AutoTestChannelMinutes >= 720 {
		return 24 * time.Hour
	}
	return max(ShortWindow, time.Duration(2*monitor.AutoTestChannelMinutes*float64(time.Minute))+time.Minute)
}

func refreshSnapshot(ctx context.Context, now time.Time) error {
	probeWindow := probeEvidenceWindow()
	longStart := now.Add(-LongWindow).Unix()
	probeStart := now.Add(-probeWindow).Unix()
	rows, err := model.QueryRouteAttemptMetrics(ctx, now.Add(-max(LongWindow, probeWindow)).Unix(), now.Unix(), "")
	if err != nil {
		return err
	}
	shortStart := now.Add(-ShortWindow).Unix()
	historyRows, err := model.QueryRouteAttemptHistory(ctx, now)
	if err != nil {
		return err
	}
	history := make(map[routeKey]model.RouteAttemptHistory, len(historyRows))
	for _, row := range historyRows {
		history[routeKey{channelID: row.ChannelID, model: row.ModelName}] = row
	}
	probes := map[routeKey]Window{}
	shortWindows := map[routeKey]*Window{}
	longWindows := map[routeKey]*Window{}
	for _, row := range rows {
		key := routeKey{channelID: row.ChannelID, model: row.ModelName}
		if row.Probe {
			if row.BucketTs >= probeStart {
				w := probes[key]
				w.addRow(row.AttemptCount, row.SuccessCount, row.ServiceFailureCount, row.RateLimitedCount, row.CapacityRejectedCount, row.UnknownFailureCount, row.UserErrorCount, row.ClientCanceledCount, row.LocalDeliveryCount, newHistogram(), newHistogram())
				probes[key] = w
			}
			continue
		}
		if row.BucketTs < longStart {
			continue
		}
		long := longWindows[key]
		if long == nil {
			w := newWindow()
			long = &w
			longWindows[key] = long
			s := newWindow()
			shortWindows[key] = &s
		}
		ttft, duration := decodeHistogram(row.TTFTHistogram), decodeHistogram(row.DurationHistogram)
		long.addRow(row.AttemptCount, row.SuccessCount, row.ServiceFailureCount, row.RateLimitedCount, row.CapacityRejectedCount,
			row.UnknownFailureCount, row.UserErrorCount, row.ClientCanceledCount, row.LocalDeliveryCount, ttft, duration)
		if row.BucketTs >= shortStart {
			shortWindows[key].addRow(row.AttemptCount, row.SuccessCount, row.ServiceFailureCount, row.RateLimitedCount, row.CapacityRejectedCount,
				row.UnknownFailureCount, row.UserErrorCount, row.ClientCanceledCount, row.LocalDeliveryCount, ttft, duration)
		}
	}
	setting := operation_setting.GetRouteRoutingSetting()
	threshold := float64(setting.UnhealthyBelowPercent) / 100
	next := make(map[routeKey]RouteHealth, len(longWindows))
	for key := range history {
		if longWindows[key] == nil {
			w, s := newWindow(), newWindow()
			longWindows[key], shortWindows[key] = &w, &s
		}
	}
	for key := range probes {
		if longWindows[key] == nil {
			w, s := newWindow(), newWindow()
			longWindows[key], shortWindows[key] = &w, &s
		}
	}
	for key, long := range longWindows {
		next[key] = EvaluateEvidence(*shortWindows[key], *long, history[key], probes[key], threshold)
	}
	ApplySlowTTFT(next, longWindows, setting.SlowTTFTRatio, int64(setting.SlowTTFTMinSeconds)*1000)
	snapshotMu.Lock()
	snapshot = next
	snapshotMu.Unlock()
	snapshotAt.Store(now.Unix())
	return nil
}

func run() {
	flushTicker := time.NewTicker(FlushInterval)
	snapshotTicker := time.NewTicker(SnapshotInterval)
	defer flushTicker.Stop()
	defer snapshotTicker.Stop()
	lastCleanup := time.Time{}
	refresh := func(now time.Time) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := refreshSnapshot(ctx, now); err != nil {
			snapshotFailing.Store(true)
			common.SysError("failed to refresh route insight snapshot: " + err.Error())
			return
		}
		snapshotFailing.Store(false)
	}
	refresh(time.Now())
	for {
		select {
		case now := <-flushTicker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			if err := flush(ctx, now); err != nil {
				common.SysError("failed to persist route insight metrics: " + err.Error())
			}
			cancel()
			if now.Sub(lastCleanup) >= time.Hour {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				if err := model.DeleteExpiredRouteInsightMetrics(ctx, now); err != nil {
					common.SysError("failed to clean route insight metrics: " + err.Error())
				} else {
					lastCleanup = now
				}
				cancel()
			}
		case now := <-snapshotTicker.C:
			pruneStreamPressure(now)
			pruneLongMessages(now)
			refresh(now)
		}
	}
}

// HealthEntry seeds the snapshot in tests of other packages.
type HealthEntry struct {
	ChannelID int
	Model     string
	Health    RouteHealth
}

// SetHealthForTesting replaces the shared snapshot and returns a restore
// function. It exists for cross-package tests; production never calls it.
func SetHealthForTesting(entries ...HealthEntry) func() {
	// Tests own the snapshot: never let the background loop start and
	// overwrite it (Health would otherwise launch the loop on first use).
	startOnce.Do(func() {})
	snapshotMu.Lock()
	previous, previousAt := snapshot, snapshotAt.Load()
	next := make(map[routeKey]RouteHealth, len(entries))
	for _, entry := range entries {
		next[routeKey{channelID: entry.ChannelID, model: entry.Model}] = entry.Health
	}
	snapshot = next
	snapshotMu.Unlock()
	snapshotAt.Store(time.Now().Unix())
	return func() {
		snapshotMu.Lock()
		snapshot = previous
		snapshotMu.Unlock()
		snapshotAt.Store(previousAt)
	}
}
