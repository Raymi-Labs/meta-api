package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setRouteRouting(t *testing.T, values map[string]string) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(saved)) })
	require.NoError(t, config.GlobalConfig.LoadFromDB(values))
}

func seedRoutePool(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	originDB, originLogDB := model.DB, model.LOG_DB
	originMemoryCacheEnabled := common.MemoryCacheEnabled
	model.DB, model.LOG_DB = db, db
	common.MemoryCacheEnabled = true
	t.Cleanup(func() {
		model.DB, model.LOG_DB = originDB, originLogDB
		common.MemoryCacheEnabled = originMemoryCacheEnabled
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}))
	high, low := int64(10), int64(1)
	channels := []model.Channel{
		{Id: 1, Name: "a-cheap-broken", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Priority: &high},
		{Id: 2, Name: "a-healthy", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Priority: &low},
		{Id: 3, Name: "b-healthy-cheap", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Priority: &high},
	}
	require.NoError(t, db.Create(&channels).Error)
	abilities := []model.Ability{
		{Group: "pool-a", Model: "m", ChannelId: 1, Enabled: true, Priority: &high, Weight: 100},
		{Group: "pool-a", Model: "m", ChannelId: 2, Enabled: true, Priority: &low, Weight: 100},
		{Group: "pool-b", Model: "m", ChannelId: 3, Enabled: true, Priority: &high, Weight: 100},
	}
	require.NoError(t, db.Create(&abilities).Error)
	model.InitChannelCache()
}

func healthy(score float64) routeinsight.RouteHealth {
	return routeinsight.RouteHealth{Status: routeinsight.StatusHealthy, Score: score}
}

func routeParam() *RetryParam {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	return &RetryParam{Ctx: ctx, TokenGroup: "pool-a", ModelName: "m", Retry: common.GetPointer(0)}
}

func TestHealthRoutingSkipsUnhealthyOnlyWhenReplaceable(t *testing.T) {
	seedRoutePool(t)
	restore := routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 1, Model: "m", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy}},
		routeinsight.HealthEntry{ChannelID: 2, Model: "m", Health: healthy(0.9)},
	)
	t.Cleanup(restore)

	channel, _, err := CacheGetRandomSatisfiedChannel(routeParam())
	require.NoError(t, err)
	require.Equal(t, 1, channel.Id, "off by default: production priority stands")

	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "true", "route_routing_setting.probe_percent": "0"})
	for i := 0; i < 5; i++ {
		channel, group, err := CacheGetRandomSatisfiedChannel(routeParam())
		require.NoError(t, err)
		require.Equal(t, 2, channel.Id, "unhealthy higher-priority line is skipped inside the same group")
		require.Equal(t, "pool-a", group, "health routing never changes the group")
	}
	param := routeParam()
	param.ExcludeChannels = []int{2}
	channel, _, err = CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.Equal(t, 1, channel.Id, "the only remaining line is still served")

	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "true", "route_routing_setting.probe_percent": "20"})
	param = routeParam()
	param.Ctx.Set(routeProbeKey, routeProbe{model: "m", draw: 0.01})
	channel, _, err = CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.Equal(t, 1, channel.Id, "a won probe lets the unhealthy line recover")
	require.True(t, RouteHealthAvoids(routeParam().Ctx, "m", 1), "session affinity releases an unhealthy line")
	require.False(t, RouteHealthAvoids(routeParam().Ctx, "m", 2))
}

func TestLowVolumeRouteSelectionAndAffinity(t *testing.T) {
	seedRoutePool(t)
	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "true", "route_routing_setting.probe_percent": "0"})
	for _, tc := range []struct {
		name        string
		history     model.RouteAttemptHistory
		wantChannel int
	}{
		{"mixed old day", model.RouteAttemptHistory{HourSuccess: 3, DaySuccess: 35, DayFailures: 2}, 1},
		{"bad recent hour", model.RouteAttemptHistory{HourSuccess: 9, HourFailures: 1, DaySuccess: 99, DayFailures: 1}, 2},
		{"quiet zero-success route", model.RouteAttemptHistory{DayFailures: 4}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := routeinsight.EvaluateEvidence(routeinsight.Window{}, routeinsight.Window{}, tc.history, routeinsight.Window{}, .95)
			t.Cleanup(routeinsight.SetHealthForTesting(
				routeinsight.HealthEntry{ChannelID: 1, Model: "m", Health: h},
				routeinsight.HealthEntry{ChannelID: 2, Model: "m", Health: healthy(1)},
			))
			param := routeParam()
			channel, group, err := CacheGetRandomSatisfiedChannel(param)
			require.NoError(t, err)
			require.Equal(t, "pool-a", group)
			require.Equal(t, tc.wantChannel, channel.Id)
			require.Equal(t, tc.wantChannel != 1, RouteHealthAvoids(param.Ctx, "m", 1))
		})
	}
}

func TestSlowTTFTAvoidsNewSelectionsWithoutEvictingAffinity(t *testing.T) {
	seedRoutePool(t)
	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "true", "route_routing_setting.probe_percent": "0"})

	restore := routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 1, Model: "m", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: routeinsight.ReasonSlowTTFT}},
		routeinsight.HealthEntry{ChannelID: 2, Model: "m", Health: healthy(0.95)},
	)
	t.Cleanup(restore)

	// New sessions still steer away from slow_ttft channels.
	for i := 0; i < 5; i++ {
		channel, group, err := CacheGetRandomSatisfiedChannel(routeParam())
		require.NoError(t, err)
		require.Equal(t, 2, channel.Id)
		require.Equal(t, "pool-a", group)
	}
	candidates, group, err := CacheGetSatisfiedChannelCandidates(routeParam())
	require.NoError(t, err)
	require.Equal(t, "pool-a", group)
	require.Len(t, candidates, 1)
	require.Equal(t, 2, candidates[0].Id)

	// Existing sticky sessions must not be evicted solely for slow_ttft.
	require.False(t, RouteHealthAvoids(routeParam().Ctx, "m", 1))
	require.False(t, RouteHealthAvoids(routeParam().Ctx, "m", 2))

	// Real failure reasons still release session affinity.
	for _, reason := range []string{"low_success_rate", "recent_failure_burst", ""} {
		restore()
		restore = routeinsight.SetHealthForTesting(
			routeinsight.HealthEntry{ChannelID: 1, Model: "m", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: reason}},
			routeinsight.HealthEntry{ChannelID: 2, Model: "m", Health: healthy(0.95)},
		)
		require.True(t, RouteHealthAvoids(routeParam().Ctx, "m", 1), "reason %q must still release affinity", reason)
	}
}

func TestHealthRoutingSkipsWholeUnhealthyGroupInTokenOrder(t *testing.T) {
	seedRoutePool(t)
	oldRatios, oldUsable := ratio_setting.GroupRatio2JSONString(), setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldUsable))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"pool-a":1,"pool-b":2}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"pool-a":"","pool-b":""}`))
	unhealthy := routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy}
	multiGroup := func() *RetryParam {
		param := routeParam()
		common.SetContextKey(param.Ctx, constant.ContextKeyUserGroup, "member")
		common.SetContextKey(param.Ctx, constant.ContextKeyTokenRoutingConfig, `{"groups":["pool-a","pool-b"]}`)
		return param
	}

	restore := routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 1, Model: "m", Health: unhealthy},
		routeinsight.HealthEntry{ChannelID: 2, Model: "m", Health: unhealthy},
		routeinsight.HealthEntry{ChannelID: 3, Model: "m", Health: healthy(0.99)},
	)
	t.Cleanup(restore)

	channel, group, err := CacheGetRandomSatisfiedChannel(multiGroup())
	require.NoError(t, err)
	require.Equal(t, 1, channel.Id, "switch off: the token's first group is used as configured")
	require.Equal(t, "pool-a", group)

	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "true", "route_routing_setting.probe_percent": "0"})
	channel, group, err = CacheGetRandomSatisfiedChannel(multiGroup())
	require.NoError(t, err)
	require.Equal(t, 3, channel.Id, "a group with no healthy channel is skipped for the token's next group")
	require.Equal(t, "pool-b", group)
	candidates, group, err := CacheGetSatisfiedChannelCandidates(multiGroup())
	require.NoError(t, err)
	require.Equal(t, "pool-b", group, "capacity-admission candidates follow the same rule")
	require.Len(t, candidates, 1)

	channel, group, err = CacheGetRandomSatisfiedChannel(routeParam())
	require.NoError(t, err)
	require.Equal(t, 1, channel.Id, "a single-group token has no later group, so its group is still served")
	require.Equal(t, "pool-a", group)

	restore()
	restore = routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 1, Model: "m", Health: unhealthy},
		routeinsight.HealthEntry{ChannelID: 2, Model: "m", Health: unhealthy},
		routeinsight.HealthEntry{ChannelID: 3, Model: "m", Health: unhealthy},
	)
	channel, group, err = CacheGetRandomSatisfiedChannel(multiGroup())
	require.NoError(t, err)
	require.Equal(t, 1, channel.Id, "when every group is unhealthy the normal order is kept")
	require.Equal(t, "pool-a", group)

	restore()
	restore = routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 1, Model: "m", Health: unhealthy},
		routeinsight.HealthEntry{ChannelID: 3, Model: "m", Health: healthy(0.99)},
	)
	channel, group, err = CacheGetRandomSatisfiedChannel(multiGroup())
	require.NoError(t, err)
	require.Equal(t, 2, channel.Id, "an unknown channel in the first group keeps the request in that group")
	require.Equal(t, "pool-a", group)
	restore()
}

func TestHealthRoutingSharesProbeAndDefersOnlySkippedGroups(t *testing.T) {
	seedRoutePool(t)
	oldRatios, oldUsable, oldAuto := ratio_setting.GroupRatio2JSONString(), setting.UserUsableGroups2JSONString(), setting.AutoGroups2JsonString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldUsable))
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(oldAuto))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"pool-a":1,"pool-b":2,"pool-c":3}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"pool-a":"","pool-b":"","pool-c":""}`))
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["pool-a","pool-b","pool-c"]`))
	require.NoError(t, model.DB.Create(&model.Channel{Id: 4, Status: common.ChannelStatusEnabled, Type: constant.ChannelTypeOpenAI}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "pool-c", Model: "m", ChannelId: 4, Enabled: true}).Error)
	model.InitChannelCache()
	bad := routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy}
	t.Cleanup(routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 1, Model: "m", Health: bad},
		routeinsight.HealthEntry{ChannelID: 2, Model: "m", Health: bad},
	))
	setRouteRouting(t, map[string]string{"route_routing_setting.health_routing_enabled": "true", "route_routing_setting.probe_percent": "2"})
	for _, mode := range []string{"auto", "preferred", "configured"} {
		t.Run(mode, func(t *testing.T) {
			newParam := func() *RetryParam {
				p := routeParam()
				common.SetContextKey(p.Ctx, constant.ContextKeyUserGroup, "member")
				switch mode {
				case "auto":
					p.TokenGroup = "auto"
				case "preferred":
					common.SetContextKey(p.Ctx, constant.ContextKeyTokenAutoGroupFallback, true)
				case "configured":
					common.SetContextKey(p.Ctx, constant.ContextKeyTokenRoutingConfig, `{"groups":["pool-a","pool-b","pool-c"]}`)
				}
				return p
			}
			pre := newParam()
			pre.Ctx.Set(routeProbeKey, routeProbe{model: "m", draw: 0.01})
			ch, group, err := CacheGetRandomSatisfiedChannel(pre)
			require.NoError(t, err)
			require.Equal(t, "pool-a", group)
			require.Equal(t, 1, ch.Id)
			relay := &RetryParam{Ctx: pre.Ctx, TokenGroup: pre.TokenGroup, ModelName: pre.ModelName}
			for _, excluded := range [][]int{nil, {1}, nil} {
				relay.ExcludeChannels = excluded
				candidates, selected, err := CacheGetSatisfiedChannelCandidates(relay)
				require.NoError(t, err)
				require.Equal(t, "pool-a", selected)
				require.NotEmpty(t, candidates)
				require.Equal(t, 0.01, routeProbeDraw(relay), "admission and polling reuse the distributor draw")
			}
			relay.Ctx.Set("use_channel", []string{"1"})
			routeProbeDraw(relay)
			next, ok := common.GetContextKeyType[routeProbe](relay.Ctx, routeProbeKey)
			require.True(t, ok)
			require.Equal(t, 1, next.attempt, "a real upstream attempt starts a new draw")

			p := newParam()
			p.Ctx.Set(routeProbeKey, routeProbe{model: "m", draw: 0.8})
			_, selected, err := CacheGetSatisfiedChannelCandidates(p)
			require.NoError(t, err)
			require.Equal(t, "pool-b", selected)
			_, exists := p.Ctx.Get(routeDeferredKey)
			require.False(t, exists, "looking up candidates must not commit a skip")
			CommitChannelCandidateSelection(p, selected)
			p.ExcludeChannels = []int{3}
			p.IncreaseRetry()
			_, selected, err = CacheGetSatisfiedChannelCandidates(p)
			require.NoError(t, err)
			require.Equal(t, "pool-c", selected, "later groups go first")
			CommitChannelCandidateSelection(p, selected)
			p.ExcludeChannels = []int{3, 4}
			p.IncreaseRetry()
			p.AllowedChannels = []int{3, 4}
			candidates, _, err := CacheGetSatisfiedChannelCandidates(p)
			require.NoError(t, err)
			require.Empty(t, candidates, "even a deferred group must pass the current channel allowlist")
			p.AllowedChannels = nil
			p.ExcludeChannels = []int{1, 3, 4}
			candidates, selected, err = CacheGetSatisfiedChannelCandidates(p)
			require.NoError(t, err)
			require.Equal(t, "pool-a", selected)
			require.Len(t, candidates, 1)
			require.Equal(t, 2, candidates[0].Id)
			CommitChannelCandidateSelection(p, selected)
			require.Equal(t, 2, common.GetContextKeyInt(p.Ctx, constant.ContextKeyAutoGroupIndex))
			require.Equal(t, "pool-a", common.GetContextKeyString(p.Ctx, constant.ContextKeyAutoGroup))
			ch, group, err = CacheGetRandomSatisfiedChannel(p)
			require.NoError(t, err)
			require.Equal(t, "pool-a", group)
			require.Equal(t, 2, ch.Id)
			require.Equal(t, 2, p.GetRetry())
			require.Equal(t, 2, common.GetContextKeyInt(p.Ctx, constant.ContextKeyAutoGroupIndex))
			p.ExcludeChannels = []int{1, 2, 3, 4}
			ch, _, err = CacheGetRandomSatisfiedChannel(p)
			require.NoError(t, err)
			require.Nil(t, ch, "an exhausted fallback must stop")
			require.Equal(t, 2, p.GetRetry())
			if mode == "configured" {
				p.ExcludeChannels = []int{3, 4}
				common.SetContextKey(p.Ctx, constant.ContextKeyTokenRoutingConfig, `{"groups":["pool-a","pool-b","pool-c"],"model_groups":{"m":["pool-b","pool-c"]}}`)
				candidates, _, err := CacheGetSatisfiedChannelCandidates(p)
				require.NoError(t, err)
				require.Empty(t, candidates, "model scope is rechecked after a health skip")
			}

			ordinary := newParam()
			ordinary.ExcludeChannels = []int{1, 2}
			_, group, err = CacheGetRandomSatisfiedChannel(ordinary)
			require.NoError(t, err)
			require.Equal(t, "pool-b", group)
			ordinary.ExcludeChannels = []int{3, 4}
			candidates, _, err = CacheGetSatisfiedChannelCandidates(ordinary)
			require.NoError(t, err)
			require.Empty(t, candidates, "ordinary skips may not be reopened")
		})
	}
	common.MemoryCacheEnabled = false
	require.False(t, RouteHealthAvoids(routeParam().Ctx, "m", 1), "without the channel cache affinity stays unchanged")
}
