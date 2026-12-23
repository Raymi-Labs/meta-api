package controller

import (
	"time"

	"github.com/QuantumNous/new-api/model"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
)

// routeAttemptTracker owns route telemetry for one relay request. It only
// observes; it never alters the channel the production scheduler picked.
type routeAttemptTracker struct {
	model    string
	attempts int
	start    time.Time
	shadow   *routeinsight.Decision
	actual   *routeinsight.Candidate
}

func newRouteAttemptTracker(modelName string) *routeAttemptTracker {
	if !routeinsight.Enabled() {
		return nil
	}
	return &routeAttemptTracker{model: modelName}
}

// begin must run after selection and before the attempt mutates retry
// exclusions, so the shadow sees the same candidate set production saw.
func (t *routeAttemptTracker) begin(retryParam *service.RetryParam, channel *model.Channel, info *relaycommon.RelayInfo) {
	if t == nil || channel == nil {
		return
	}
	info.StreamRouteModel, info.StreamRouteGroup = t.model, info.UsingGroup
	t.start = time.Now()
	t.shadow, t.actual = nil, nil
	actual := service.RouteShadowCandidate(channel, info.UsingGroup, -1)
	t.actual = &actual
	candidates, ok := service.RouteShadowCandidates(retryParam)
	if !ok {
		return
	}
	// The production choice was eligible even if a filter changed since; keep
	// it in the comparison set so agreement is measurable.
	present := false
	for _, candidate := range candidates {
		if candidate.ChannelID == channel.Id {
			present = true
			break
		}
	}
	if !present {
		candidates = append(candidates, actual)
	}
	decision := routeinsight.Decide(candidates, func(id int) routeinsight.RouteHealth {
		return routeinsight.Health(id, t.model)
	})
	t.shadow = &decision
}

func (t *routeAttemptTracker) finishAttempt(info *relaycommon.RelayInfo, err *types.NewAPIError, delivered, downstreamWrite, capacity bool) {
	if t == nil || t.actual == nil || info == nil {
		return
	}
	outcome := routeinsight.ClassifyAttempt(routeinsight.AttemptInput{Info: info, Err: err, Delivered: delivered,
		DownstreamWrite: downstreamWrite, CapacityRejection: capacity})
	// Exclude the attempt from both the comparison and its request denominator.
	// A real failure or a delivered retry in the same request still counts.
	if outcome == routeinsight.OutcomeBadRequest {
		return
	}
	t.attempts++
	now := time.Now()
	attempt := routeinsight.Attempt{ChannelID: t.actual.ChannelID, Group: info.UsingGroup, Model: t.model, Outcome: outcome, At: now}
	if outcome == routeinsight.OutcomeServiceFailure && !info.IsChannelTest && info.StreamStatus != nil && info.StreamStatus.EndReason == relaycommon.StreamEndReasonTimeout {
		attempt.StreamTimeout = true
		// A Responses continuation may have opened its stream on a different channel.
		if info.ChannelMeta != nil && info.ChannelId > 0 {
			attempt.ChannelID = info.ChannelId
		}
		if info.StreamRouteGroup != "" {
			attempt.Group = info.StreamRouteGroup
		}
	}
	if outcome == routeinsight.OutcomeSuccess {
		duration := now.Sub(t.start).Milliseconds()
		attempt.DurationMs = &duration
		first := info.GroupHealthFirstOutputTime
		if info.IsStream && !first.IsZero() && !first.Before(t.start) && !first.After(now) {
			ttft := first.Sub(t.start).Milliseconds()
			attempt.TTFTMs = &ttft
		}
	}
	routeinsight.RecordAttempt(attempt)
	if t.shadow == nil {
		return
	}
	observation := routeinsight.ShadowObservation{Model: t.model, Decision: *t.shadow, ActualChannel: t.actual.ChannelID,
		ActualGroup: info.UsingGroup, ActualStatus: routeinsight.Health(t.actual.ChannelID, t.model).Status,
		ActualOutcome: outcome, At: now}
	routeinsight.RecordShadow(observation)
}

func (t *routeAttemptTracker) finishRequest(delivered bool) {
	if t == nil {
		return
	}
	routeinsight.FinishRequest(t.model, delivered, t.attempts)
}
