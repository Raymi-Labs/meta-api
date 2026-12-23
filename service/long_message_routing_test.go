package service

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
)

func TestLongMessageRoutingGates(t *testing.T) {
	t.Setenv("CHANNEL_CONCURRENCY_ENABLED", "")
	cfg := operation_setting.GetChannelConcurrencySetting()
	oldEnabled, oldCache := cfg.Enabled, common.MemoryCacheEnabled
	t.Cleanup(func() { cfg.Enabled, common.MemoryCacheEnabled = oldEnabled, oldCache })
	cfg.Enabled, common.MemoryCacheEnabled = true, true
	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "true", "route_routing_setting.probe_percent": "2"})
	synctest.Test(t, func(t *testing.T) {
		defer routeinsight.SetHealthForTesting()()
		p := routeParam()
		require.Empty(t, p.LongMessageLoadModel())
		p.LongMessage = true
		p.Ctx.Set(routeProbeKey, routeProbe{model: p.ModelName, draw: 0.01})
		require.Empty(t, p.LongMessageLoadModel())
		p.Ctx.Set(routeProbeKey, routeProbe{model: p.ModelName, draw: 0.5})
		require.Equal(t, p.ModelName, p.LongMessageLoadModel())
		cfg.Enabled = false
		require.Empty(t, p.LongMessageLoadModel())
		cfg.Enabled = true
		common.MemoryCacheEnabled = false
		require.Empty(t, p.LongMessageLoadModel())
		common.MemoryCacheEnabled = true
		time.Sleep(3 * time.Minute)
		require.Empty(t, p.LongMessageLoadModel(), "expired snapshot")
	})
	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "false"})
	require.False(t, LongMessageRoutingEnabled())
}
