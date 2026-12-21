package routeinsight

import (
	"context"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
)

func TestLowVolumeRecoveryEvidence(t *testing.T) {
	badHistory := model.RouteAttemptHistory{HourSuccess: 1, HourFailures: 25, DaySuccess: 1, DayFailures: 25}
	for _, tc := range []struct {
		name               string
		short, long, probe Window
		history            model.RouteAttemptHistory
		status             HealthStatus
	}{
		{name: "three_failures_without_ten", short: Window{ServiceFailure: 3}, long: Window{ServiceFailure: 3}, status: StatusUnhealthy},
		{name: "independent_burst", short: Window{Success: 2, ServiceFailure: 3}, long: Window{Success: 2, ServiceFailure: 3}, status: StatusUnhealthy},
		{name: "quiet_three_failures_not_recovered", history: model.RouteAttemptHistory{DayFailures: 3}, status: StatusUnhealthy},
		{name: "quiet_fault_not_recovered", history: badHistory, status: StatusUnhealthy},
		{name: "one_probe_does_not_erase_fault", history: badHistory, probe: Window{Success: 1}, status: StatusUnhealthy},
		{name: "repeated_exact_probe_recovers", history: badHistory, probe: Window{Success: 2}, status: StatusHealthy},
		{name: "recent_failure_blocks_probe_recovery", short: Window{ServiceFailure: 1}, long: Window{ServiceFailure: 1}, history: badHistory, probe: Window{Success: 20}, status: StatusUnhealthy},
		{name: "failed_probe_overrides_old_success", long: Window{Success: 20}, probe: Window{ServiceFailure: 1}, status: StatusUnhealthy},
		{name: "new_route_unknown", status: StatusUnknown},
		{name: "actual_success_recovers_low_volume", short: Window{Success: 3}, long: Window{Success: 3}, history: badHistory, status: StatusHealthy},
		{name: "customer_failure_not_erased_by_probes", short: Window{Success: 3}, long: Window{Success: 3, ServiceFailure: 10}, probe: Window{Success: 20}, history: badHistory, status: StatusUnhealthy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.status, EvaluateEvidence(tc.short, tc.long, tc.history, tc.probe, .9).Status)
		})
	}
}

func TestSnapshotSeparatesExactModelProbesAndHistory(t *testing.T) {
	useTestDB(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Minute).Add(30 * time.Second)
	c := newAttemptCollector(model.SaveRouteAttemptSnapshots)
	for i := 0; i < 12; i++ {
		c.record(Attempt{ChannelID: 1, Group: "g", Model: "argon", Outcome: OutcomeServiceFailure, At: now.Add(-time.Hour)})
	}
	// Another model's successful tests cannot recover argon.
	for i := 0; i < 2; i++ {
		c.record(Attempt{ChannelID: 1, Group: "g", Model: "carbon", Probe: true, Outcome: OutcomeSuccess, At: now})
	}
	require.NoError(t, c.flush(ctx, now))
	require.NoError(t, refreshSnapshot(ctx, now))
	snapshotAt.Store(time.Now().Unix())
	require.Equal(t, StatusUnhealthy, Health(1, "argon").Status)
	require.Equal(t, StatusHealthy, Health(1, "carbon").Status)
	for i := 0; i < 2; i++ {
		c.record(Attempt{ChannelID: 1, Group: "g", Model: "argon", Probe: true, Outcome: OutcomeSuccess, At: now})
	}
	require.NoError(t, c.flush(ctx, now))
	require.NoError(t, refreshSnapshot(ctx, now))
	require.Equal(t, StatusHealthy, Health(1, "argon").Status)
	rows, err := model.QueryRouteAttemptHistory(ctx, now)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Zero(t, rows[0].HourFailures, "the minute bucket just outside one hour must not affect the hourly rate")
	require.Zero(t, rows[0].DaySuccess)
	require.EqualValues(t, 12, rows[0].DayFailures)
	reports, err := ChannelReports(ctx, now, 1440, "argon")
	require.NoError(t, err)
	require.Len(t, reports, 1)
	require.EqualValues(t, 12, reports[0].Window.Attempts)
	require.EqualValues(t, 2, reports[0].ProbeWindow.Success)
	// Expired tests cannot keep a historically bad route healthy indefinitely.
	require.NoError(t, refreshSnapshot(ctx, now.Add(6*time.Minute)))
	snapshotAt.Store(time.Now().Unix())
	require.Equal(t, StatusUnhealthy, Health(1, "argon").Status)
}

func TestSnapshotScheduledProbeFreshness(t *testing.T) {
	useTestDB(t)
	monitor := operation_setting.GetMonitorSetting()
	original := *monitor
	t.Cleanup(func() { *monitor = original })
	monitor.AutoTestChannelEnabled = true
	monitor.AutoTestChannelMinutes = 30
	require.Equal(t, 61*time.Minute, probeEvidenceWindow())
	ctx := context.Background()
	now := time.Now().Truncate(time.Minute).Add(30 * time.Second)
	c := newAttemptCollector(model.SaveRouteAttemptSnapshots)
	for i := 0; i < 3; i++ {
		c.record(Attempt{ChannelID: 1, Group: "g", Model: "m", Outcome: OutcomeServiceFailure, At: now.Add(-2 * time.Hour)})
	}
	for _, ago := range []time.Duration{45 * time.Minute, 15 * time.Minute} {
		c.record(Attempt{ChannelID: 1, Group: "g", Model: "m", Probe: true, Outcome: OutcomeSuccess, At: now.Add(-ago)})
	}
	require.NoError(t, c.flush(ctx, now))
	require.NoError(t, refreshSnapshot(ctx, now))
	snapshotAt.Store(time.Now().Unix())
	require.Equal(t, StatusHealthy, Health(1, "m").Status)
	require.Zero(t, Health(1, "m").Long.Success, "test evidence never becomes live traffic")
	require.NoError(t, refreshSnapshot(ctx, now.Add(17*time.Minute)))
	require.Equal(t, StatusUnhealthy, Health(1, "m").Status, "one remaining test cannot hold recovery")
	monitor.AutoTestChannelMinutes = 1e30
	require.Equal(t, 24*time.Hour, probeEvidenceWindow())
	monitor.AutoTestChannelMinutes = -1
	require.Equal(t, ShortWindow, probeEvidenceWindow())
}

func TestLowVolumeHourlyFallback(t *testing.T) {
	for _, tc := range []struct {
		name                                               string
		hourSuccess, hourFailures, daySuccess, dayFailures int64
		want                                               *RateBasis
	}{
		{"recent successes clear a marginal day", 3, 0, 35, 2, nil},
		{"old mixed failures expire", 0, 0, 1, 25, nil},
		{"one success rules out the daily guard", 1, 2, 1, 3, nil},
		{"no successes but only two failures", 0, 0, 0, 2, nil},
		{"third failure in a silent day", 0, 0, 0, 3, &RateBasis{Minutes: 1440, Total: 3}},
		{"daily guard spans the hour cutoff", 0, 2, 0, 4, &RateBasis{Minutes: 1440, Total: 4}},
		{"nine observations and two failures", 7, 2, 20, 5, nil},
		{"ten observations use the hour", 9, 1, 999, 1, &RateBasis{Minutes: 60, Success: 9, Total: 10}},
		{"three failures qualify before ten", 1, 3, 999, 3, &RateBasis{Minutes: 60, Success: 1, Total: 4}},
		{"hour takes precedence over a failed day", 0, 3, 0, 8, &RateBasis{Minutes: 60, Total: 3}},
		{"exactly the configured threshold is allowed", 19, 1, 19, 20, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			history := model.RouteAttemptHistory{HourSuccess: tc.hourSuccess, HourFailures: tc.hourFailures, DaySuccess: tc.daySuccess, DayFailures: tc.dayFailures}
			h := EvaluateEvidence(Window{}, Window{}, history, Window{}, .95)
			require.Equal(t, tc.want, h.RateBasis)
			if tc.want == nil {
				require.Equal(t, StatusUnknown, h.Status)
				require.Equal(t, "insufficient_samples", h.Reason)
			} else {
				require.Equal(t, StatusUnhealthy, h.Status)
				require.Equal(t, "low_success_rate", h.Reason)
			}
		})
	}
}

func TestLiveEvidencePrecedesHistory(t *testing.T) {
	goodHour := model.RouteAttemptHistory{HourSuccess: 99, HourFailures: 1, DaySuccess: 99, DayFailures: 1}
	live := Window{Success: 9, ServiceFailure: 1}
	h := EvaluateEvidence(Window{}, live, goodHour, Window{}, .95)
	require.Equal(t, &RateBasis{Minutes: 15, Success: 9, Total: 10}, h.RateBasis)
	h = EvaluateEvidence(Window{}, live, goodHour, Window{ServiceFailure: 1}, .95)
	require.Equal(t, "recent_failure_burst", h.Reason)
	require.Nil(t, h.RateBasis, "an overriding test failure must not show a rate decision")
	badHour := model.RouteAttemptHistory{HourSuccess: 10, HourFailures: 5, DaySuccess: 10, DayFailures: 5}
	h = EvaluateEvidence(Window{}, Window{Success: 10}, badHour, Window{}, .95)
	require.Equal(t, StatusHealthy, h.Status)
	require.Nil(t, h.RateBasis)
}

func TestSnapshotHourlyEvidenceIsSharedAcrossGroupsNotModels(t *testing.T) {
	useTestDB(t)
	now := time.Now().Truncate(time.Minute)
	ts := now.Unix()
	ctx := t.Context()
	require.NoError(t, model.SaveRouteAttemptSnapshots(ctx, []model.RouteAttemptMetric{
		{ID: "in-group", BucketTs: ts - 1200, ChannelID: 1, ModelName: "m", GroupName: "a", AttemptCount: 3, SuccessCount: 3},
		{ID: "other-group", BucketTs: ts - 3600, ChannelID: 1, ModelName: "m", GroupName: "b", AttemptCount: 3, ServiceFailureCount: 1, RateLimitedCount: 1, UnknownFailureCount: 1},
		{ID: "old", BucketTs: ts - 7200, ChannelID: 1, ModelName: "m", GroupName: "b", AttemptCount: 500, SuccessCount: 500},
		{ID: "other-model", BucketTs: ts - 8000, ChannelID: 1, ModelName: "other", GroupName: "a", AttemptCount: 4, RateLimitedCount: 4},
	}))
	refresh := func(at time.Time) {
		require.NoError(t, refreshSnapshot(ctx, at))
		snapshotAt.Store(time.Now().Unix())
	}
	refresh(now)
	want := &RateBasis{Minutes: 60, Success: 3, Total: 6}
	reports, err := ChannelReports(ctx, now, 60, "m")
	require.NoError(t, err)
	require.Len(t, reports, 2)
	for _, row := range reports {
		require.Equal(t, want, row.CurrentRateBasis)
		require.Equal(t, StatusUnhealthy, row.CurrentStatus)
		if row.Group == "a" {
			require.Equal(t, 1.0, *row.SuccessRate, "group success rate stays independent")
		}
	}
	unhealthy, fresh := UnhealthyRoutes()
	require.True(t, fresh)
	require.Len(t, unhealthy, 2)
	require.Equal(t, want, unhealthy[0].RateBasis)
	require.Equal(t, &RateBasis{Minutes: 1440, Total: 4}, unhealthy[1].RateBasis)
	refresh(now.Add(time.Minute))
	require.Equal(t, StatusUnknown, Health(1, "m").Status, "mixed older history must not hold the route")
	require.Nil(t, Health(1, "m").RateBasis)
	require.Equal(t, StatusUnhealthy, Health(1, "other").Status)
	refresh(now.Add(24 * time.Hour))
	require.Equal(t, "no_samples", Health(1, "other").Reason)
}
