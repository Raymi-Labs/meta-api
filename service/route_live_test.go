package service

import (
	"testing"

	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/stretchr/testify/require"
)

func TestStreamPressureRecheckPreservesPermissionsAndProbe(t *testing.T) {
	seedRoutePool(t)
	t.Cleanup(routeinsight.SetHealthForTesting())
	for range 3 {
		t.Cleanup(routeinsight.MarkStreamStalled(1, "m", "pool-a"))
	}
	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "false"})
	require.False(t, routeParam().RecheckStreamRoute(1))
	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "true", "route_routing_setting.probe_percent": "10"})
	p := routeParam()
	p.Ctx.Set(routeProbeKey, routeProbe{model: "m", draw: 0.01})
	require.False(t, p.RecheckStreamRoute(1), "the same request retains its probe")
	p.Ctx.Set(routeProbeKey, routeProbe{model: "m", draw: 0.9})
	require.True(t, p.RecheckStreamRoute(1))
	require.False(t, p.RecheckStreamRoute(2))
	require.Empty(t, p.healthSkipped)
	require.Empty(t, p.ExcludeChannels)
	p.ExcludeChannels = []int{2}
	require.False(t, p.RecheckStreamRoute(1), "failed backup is not eligible")
	p.ExcludeChannels = nil
	p.AllowedChannels = []int{1}
	require.False(t, p.RecheckStreamRoute(1), "do not drop the only permitted channel")
	p.AllowedChannels = nil
	p.Ctx.Set("specific_channel_id", 1)
	require.False(t, p.RecheckStreamRoute(1), "never replace a pinned channel")
}
