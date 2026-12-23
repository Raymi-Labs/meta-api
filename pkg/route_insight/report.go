package routeinsight

import (
	"context"
	"sort"
	"time"

	"github.com/QuantumNous/new-api/model"
)

type ChannelReport struct {
	ChannelID        int          `json:"channel_id"`
	Group            string       `json:"group"`
	Model            string       `json:"model"`
	ProbeWindow      Window       `json:"probe_window"`
	Window           Window       `json:"window"`
	SuccessRate      *float64     `json:"success_rate"`
	WilsonLower      *float64     `json:"success_lower_bound"`
	TTFTP50Ms        *int64       `json:"ttft_p50_ms"`
	TTFTP95Ms        *int64       `json:"ttft_p95_ms"`
	DurationP50Ms    *int64       `json:"duration_p50_ms"`
	DurationP95Ms    *int64       `json:"duration_p95_ms"`
	TTFTSamples      int64        `json:"ttft_samples"`
	CurrentStatus    HealthStatus `json:"current_status"`
	CurrentReason    string       `json:"current_reason"`
	CurrentRateBasis *RateBasis   `json:"current_rate_basis,omitempty"`
	// Current 15-minute first-token P75 of this route and of the same model's
	// other channels, when both have enough samples.
	CurrentTTFTP75Ms *int64 `json:"current_ttft_p75_ms,omitempty"`
	PeerTTFTP75Ms    *int64 `json:"peer_ttft_p75_ms,omitempty"`
}

// ChannelReports summarizes [now-minutes, now] per channel/group/model. The
// window is persisted data only; the latest few seconds may not be flushed.
func ChannelReports(ctx context.Context, now time.Time, minutes int, modelName string) ([]ChannelReport, error) {
	rows, err := model.QueryRouteAttemptMetrics(ctx, now.Add(-time.Duration(minutes)*time.Minute).Unix(), now.Unix(), modelName)
	if err != nil {
		return nil, err
	}
	type key struct {
		channelID    int
		group, model string
	}
	windows := map[key]*Window{}
	probeWindows := map[key]Window{}
	for _, row := range rows {
		k := key{row.ChannelID, row.GroupName, row.ModelName}
		w := windows[k]
		if w == nil {
			nw := newWindow()
			w = &nw
			windows[k] = w
		}
		if row.Probe {
			probe := probeWindows[k]
			probe.addRow(row.AttemptCount, row.SuccessCount, row.ServiceFailureCount, row.RateLimitedCount, row.CapacityRejectedCount, row.UnknownFailureCount, row.UserErrorCount, row.ClientCanceledCount, row.LocalDeliveryCount, newHistogram(), newHistogram())
			probeWindows[k] = probe
			continue
		}
		w.addRow(row.AttemptCount, row.SuccessCount, row.ServiceFailureCount, row.RateLimitedCount, row.CapacityRejectedCount,
			row.UnknownFailureCount, row.UserErrorCount, row.ClientCanceledCount, row.LocalDeliveryCount,
			decodeHistogram(row.TTFTHistogram), decodeHistogram(row.DurationHistogram))
	}
	if snapshotFresh(snapshotAt.Load()) {
		for route, groups := range liveStreamRoutes() {
			if modelName != "" && modelName != route.model {
				continue
			}
			for _, group := range groups {
				k := key{route.channelID, group, route.model}
				if windows[k] == nil {
					w := newWindow()
					windows[k] = &w
				}
			}
		}
	}
	reports := make([]ChannelReport, 0, len(windows))
	for k, w := range windows {
		current := Health(k.channelID, k.model)
		report := ChannelReport{ChannelID: k.channelID, Group: k.group, Model: k.model, Window: *w, ProbeWindow: probeWindows[k],
			SuccessRate: w.SuccessRate(), TTFTP50Ms: w.TTFT.Quantile(0.5), TTFTP95Ms: w.TTFT.Quantile(0.95),
			DurationP50Ms: w.Duration.Quantile(0.5), DurationP95Ms: w.Duration.Quantile(0.95), TTFTSamples: w.TTFT.Count(),
			CurrentStatus: current.Status, CurrentReason: current.Reason, CurrentRateBasis: current.RateBasis,
			CurrentTTFTP75Ms: current.TTFTP75Ms, PeerTTFTP75Ms: current.PeerTTFTP75Ms}
		if w.Evidence() > 0 {
			lower := w.WilsonLower()
			report.WilsonLower = &lower
		}
		reports = append(reports, report)
	}
	sort.Slice(reports, func(i, j int) bool {
		if reports[i].Model != reports[j].Model {
			return reports[i].Model < reports[j].Model
		}
		if reports[i].Window.Attempts != reports[j].Window.Attempts {
			return reports[i].Window.Attempts > reports[j].Window.Attempts
		}
		return reports[i].ChannelID < reports[j].ChannelID
	})
	return reports, nil
}

type ShadowReport struct {
	Model string                  `json:"model"`
	Total model.RouteShadowMetric `json:"total"`
	// Failure rates of attempts where shadow agreed / disagreed with production.
	// A clearly higher disagree failure rate is evidence the shadow would help;
	// it is correlation over production-chosen traffic, not a counterfactual.
	AgreeFailureRate    *float64 `json:"agree_failure_rate"`
	DisagreeFailureRate *float64 `json:"disagree_failure_rate"`
	DeliveryRate        *float64 `json:"delivery_rate"`
	AvgAttempts         *float64 `json:"avg_attempts"`
}

// The short view uses the same rolling cutoff as channel attempts. Longer
// reports still start at the first hourly bucket on or after their cutoff.
func ShadowReportStart(now time.Time, hours int) int64 {
	start := now.Add(-time.Duration(hours) * time.Hour).Unix()
	if hours == 1 {
		return start
	}
	return (start + ShadowHourSeconds - 1) / ShadowHourSeconds * ShadowHourSeconds
}

func ShadowReportState(hours int, start int64) (bucketSeconds int64, incomplete bool) {
	c := hourlyShadows
	if hours == 1 {
		c = minuteShadows
	}
	return c.bucketSeconds, c.persistFailed.Load() || c.lastDrop.Load() >= start
}

func ShadowReports(ctx context.Context, now time.Time, hours int, modelName string) ([]ShadowReport, error) {
	query := model.QueryRouteShadowMetrics
	if hours == 1 {
		query = model.QueryRouteShadowMinuteMetrics
	}
	rows, err := query(ctx, ShadowReportStart(now, hours), now.Unix(), modelName)
	if err != nil {
		return nil, err
	}
	totals := map[string]*model.RouteShadowMetric{}
	for _, row := range rows {
		t := totals[row.ModelName]
		if t == nil {
			t = &model.RouteShadowMetric{ModelName: row.ModelName}
			totals[row.ModelName] = t
		}
		t.RequestCount += row.RequestCount
		t.DeliveredCount += row.DeliveredCount
		t.RetriedCount += row.RetriedCount
		t.TotalAttemptCount += row.TotalAttemptCount
		t.DecisionCount += row.DecisionCount
		t.AgreeCount += row.AgreeCount
		t.DisagreeCount += row.DisagreeCount
		t.CrossGroupCount += row.CrossGroupCount
		t.NoDataCount += row.NoDataCount
		t.AvoidUnhealthyCount += row.AvoidUnhealthyCount
		t.AgreeSuccessCount += row.AgreeSuccessCount
		t.AgreeFailureCount += row.AgreeFailureCount
		t.DisagreeSuccessCount += row.DisagreeSuccessCount
		t.DisagreeFailureCount += row.DisagreeFailureCount
		if row.UpdatedAt > t.UpdatedAt {
			t.UpdatedAt = row.UpdatedAt
		}
	}
	reports := make([]ShadowReport, 0, len(totals))
	for name, t := range totals {
		report := ShadowReport{Model: name, Total: *t,
			AgreeFailureRate:    ratio(t.AgreeFailureCount, t.AgreeSuccessCount+t.AgreeFailureCount),
			DisagreeFailureRate: ratio(t.DisagreeFailureCount, t.DisagreeSuccessCount+t.DisagreeFailureCount),
			DeliveryRate:        ratio(t.DeliveredCount, t.RequestCount),
			AvgAttempts:         ratio(t.TotalAttemptCount, t.RequestCount)}
		reports = append(reports, report)
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Total.DecisionCount > reports[j].Total.DecisionCount })
	return reports, nil
}

func ratio(numerator, denominator int64) *float64 {
	if denominator == 0 {
		return nil
	}
	value := float64(numerator) / float64(denominator)
	return &value
}
