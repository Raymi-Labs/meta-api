package operation_setting

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/config"
)

const (
	defaultUnhealthyBelowPercent     = 90
	minUnhealthyBelowPercent         = 50
	maxUnhealthyBelowPercent         = 99
	defaultSlowTTFTRatio             = 2.0
	minSlowTTFTRatio                 = 1.2
	maxSlowTTFTRatio                 = 10.0
	defaultSlowTTFTMinSeconds        = 10
	maxSlowTTFTMinSeconds            = 120
	defaultStreamStallTimeoutSeconds = 180
	minStreamStallTimeoutSeconds     = 30
	maxStreamStallTimeoutSeconds     = 600
)

// RouteRoutingSetting controls live use of route health. The switch is off by
// default: shadow measurement runs regardless, and nothing changes routing
// until an administrator opts in after reviewing the shadow evidence.
type RouteRoutingSetting struct {
	// HealthRoutingEnabled is the smart routing master switch. Every token
	// keeps its group order, priorities and weights; unhealthy channels move
	// behind healthy ones inside a group, and a group with no healthy channel
	// for the model is skipped when the token's later groups have one. The
	// actual group is billed, as with ordinary group fallback. (A former
	// plan_routing_enabled key in the options table is ignored.)
	HealthRoutingEnabled bool `json:"health_routing_enabled"`
	// ProbePercent (0-20) of selections may still try an unhealthy/unknown
	// route so it can recover (half-open). 0 disables probing.
	ProbePercent int `json:"probe_percent"`
	// UnhealthyBelowPercent marks a route unhealthy when its recent success
	// rate (upstream evidence only, enough samples) is below this value.
	UnhealthyBelowPercent int `json:"unhealthy_below_percent"`
	// SlowTTFTRatio marks a route unhealthy when its 15-minute first-token
	// P75 is at least this many times the same model's other channels (and at
	// least SlowTTFTMinSeconds). 0 disables the rule.
	SlowTTFTRatio      float64 `json:"slow_ttft_ratio"`
	SlowTTFTMinSeconds int     `json:"slow_ttft_min_seconds"`
	// Maximum gap after the first effective output. Zero disables both
	// first-output and subsequent progress deadlines, but not line-idle detection.
	StreamStallTimeoutSeconds int `json:"stream_stall_timeout_seconds"`
}

var routeRoutingSetting = RouteRoutingSetting{ProbePercent: 2, UnhealthyBelowPercent: defaultUnhealthyBelowPercent,
	SlowTTFTRatio: defaultSlowTTFTRatio, SlowTTFTMinSeconds: defaultSlowTTFTMinSeconds,
	StreamStallTimeoutSeconds: defaultStreamStallTimeoutSeconds}

func init() {
	config.GlobalConfig.Register("route_routing_setting", &routeRoutingSetting)
}

func GetRouteRoutingSetting() RouteRoutingSetting {
	// Option updates publish the registered struct under this lock. Take one
	// snapshot per stream so an in-flight timer keeps its original deadline.
	common.OptionMapRWMutex.RLock()
	setting := routeRoutingSetting
	common.OptionMapRWMutex.RUnlock()
	if setting.ProbePercent < 0 {
		setting.ProbePercent = 0
	}
	if setting.ProbePercent > 20 {
		setting.ProbePercent = 20
	}
	if setting.UnhealthyBelowPercent == 0 {
		setting.UnhealthyBelowPercent = defaultUnhealthyBelowPercent
	}
	if setting.UnhealthyBelowPercent < minUnhealthyBelowPercent {
		setting.UnhealthyBelowPercent = minUnhealthyBelowPercent
	}
	if setting.UnhealthyBelowPercent > maxUnhealthyBelowPercent {
		setting.UnhealthyBelowPercent = maxUnhealthyBelowPercent
	}
	switch {
	case setting.SlowTTFTRatio <= 0:
		setting.SlowTTFTRatio = 0 // disabled
	case setting.SlowTTFTRatio < minSlowTTFTRatio:
		setting.SlowTTFTRatio = minSlowTTFTRatio
	case setting.SlowTTFTRatio > maxSlowTTFTRatio:
		setting.SlowTTFTRatio = maxSlowTTFTRatio
	}
	if setting.SlowTTFTMinSeconds <= 0 {
		setting.SlowTTFTMinSeconds = defaultSlowTTFTMinSeconds
	}
	if setting.SlowTTFTMinSeconds > maxSlowTTFTMinSeconds {
		setting.SlowTTFTMinSeconds = maxSlowTTFTMinSeconds
	}
	setting.StreamStallTimeoutSeconds = NormalizeStreamStallTimeoutSeconds(setting.StreamStallTimeoutSeconds)
	return setting
}

func NormalizeStreamStallTimeoutSeconds(seconds int) int {
	if seconds <= 0 {
		return 0
	}
	return min(max(seconds, minStreamStallTimeoutSeconds), maxStreamStallTimeoutSeconds)
}
