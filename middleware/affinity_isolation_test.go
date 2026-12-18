package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	routeinsight "github.com/QuantumNous/new-api/pkg/route_insight"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupAffinityIsolationPool(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	oldDB, oldLogDB, oldRedis, oldMemory := model.DB, model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled
	affinity := operation_setting.GetChannelAffinitySetting()
	oldAffinity := *affinity
	savedCfg := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		savedCfg[key] = value
		return nil
	}))
	model.DB, model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled = db, db, false, true
	t.Cleanup(func() {
		service.ClearChannelAffinityCacheAll()
		*affinity = oldAffinity
		require.NoError(t, config.GlobalConfig.LoadFromDB(savedCfg))
		model.DB, model.LOG_DB, common.RedisEnabled, common.MemoryCacheEnabled = oldDB, oldLogDB, oldRedis, oldMemory
		model.InitChannelCache()
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}))

	p2 := int64(2)
	channels := []model.Channel{
		{Id: 90101, Name: "opus-only", Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "k1", Group: "enterprise", Models: "claude-opus-5-5", Priority: &p2},
		{Id: 90102, Name: "full-claude", Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "k2", Group: "enterprise", Models: "claude-opus-5-5,claude-haiku-5-5,claude-sonnet-5-5", Priority: &p2},
		{Id: 90103, Name: "slow-sonnet", Type: constant.ChannelTypeAnthropic, Status: common.ChannelStatusEnabled, Key: "k3", Group: "enterprise", Models: "claude-sonnet-5-5", Priority: &p2},
	}
	require.NoError(t, db.Create(&channels).Error)
	abilities := []model.Ability{
		{Group: "enterprise", Model: "claude-opus-5-5", ChannelId: 90101, Enabled: true, Priority: &p2, Weight: 1},
		{Group: "enterprise", Model: "claude-opus-5-5", ChannelId: 90102, Enabled: true, Priority: &p2, Weight: 1},
		{Group: "enterprise", Model: "claude-haiku-5-5", ChannelId: 90102, Enabled: true, Priority: &p2, Weight: 1},
		{Group: "enterprise", Model: "claude-sonnet-5-5", ChannelId: 90102, Enabled: true, Priority: &p2, Weight: 1},
		{Group: "enterprise", Model: "claude-sonnet-5-5", ChannelId: 90103, Enabled: true, Priority: &p2, Weight: 1},
	}
	require.NoError(t, db.Create(&abilities).Error)
	model.InitChannelCache()

	*affinity = operation_setting.ChannelAffinitySetting{
		Enabled:           true,
		SwitchOnSuccess:   true,
		DefaultTTLSeconds: 3600,
		Rules: []operation_setting.ChannelAffinityRule{
			{
				Name:              "claude-isolation-test",
				ModelRegex:        []string{"^claude-.*$"},
				PathRegex:         []string{"/v1/messages"},
				KeySources:        []operation_setting.ChannelAffinityKeySource{{Type: "context_string", Key: "session_key"}},
				IncludeRuleName:   true,
				IncludeUsingGroup: true,
			},
		},
	}
	service.ClearChannelAffinityCacheAll()
	return db
}

func newAffinityRequestContext(session string, modelName string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"`+modelName+`"}`))
	common.SetContextKey(c, constant.ContextKeyUserGroup, "enterprise")
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "enterprise")
	c.Set("session_key", session)
	c.Set("original_model", modelName)
	return c
}

func TestAffinityCrossModelDoesNotOverwritePrimaryAndSticksModelScope(t *testing.T) {
	db := setupAffinityIsolationPool(t)

	// 1. Bind primary session to channel #90101 (claude-opus-5-5).
	cOpus := newAffinityRequestContext("sess-cross-model", "claude-opus-5-5")
	_, found := service.GetPreferredChannelByAffinity(cOpus, "claude-opus-5-5", "enterprise")
	require.False(t, found)
	cOpus.Set("channel_id", 90101)
	service.RecordChannelAffinity(cOpus, 90101)

	// Confirm opus sticks to #90101.
	cOpusCheck := newAffinityRequestContext("sess-cross-model", "claude-opus-5-5")
	ch, group, selectErr := selectChannelForRequest(cOpusCheck, "claude-opus-5-5", "enterprise", "", nil)
	require.Nil(t, selectErr)
	require.Equal(t, 90101, ch.Id)
	require.Equal(t, "enterprise", group)

	// 2. Auxiliary haiku request on the same session: #90101 does not support haiku.
	// It must route to #90102, bind haiku under model scope, and leave #90101 untouched.
	cHaiku := newAffinityRequestContext("sess-cross-model", "claude-haiku-5-5")
	ch, group, selectErr = selectChannelForRequest(cHaiku, "claude-haiku-5-5", "enterprise", "", nil)
	require.Nil(t, selectErr)
	require.Equal(t, 90102, ch.Id)
	require.Equal(t, "enterprise", group)
	service.RecordChannelAffinity(cHaiku, ch.Id)

	// Next opus request MUST still stick to #90101 (not hijacked to #90102).
	cOpusAfter := newAffinityRequestContext("sess-cross-model", "claude-opus-5-5")
	ch, _, selectErr = selectChannelForRequest(cOpusAfter, "claude-opus-5-5", "enterprise", "", nil)
	require.Nil(t, selectErr)
	require.Equal(t, 90101, ch.Id)

	// Next haiku request hits the model-scoped affinity key on #90102.
	cHaiku2 := newAffinityRequestContext("sess-cross-model", "claude-haiku-5-5")
	ch, _, ok := tryAffinityChannel(cHaiku2, "claude-haiku-5-5", "enterprise", "", nil)
	require.True(t, ok)
	require.Equal(t, 90102, ch.Id)

	// Cache stats count both primary and model-scoped keys under the rule name.
	stats := service.GetChannelAffinityCacheStats()
	require.Equal(t, 2, stats.ByRuleName["claude-isolation-test"])

	// Releasing a failure on haiku (#90102) only clears the haiku model key, never primary #90101.
	service.ReleaseChannelAffinityOnFailure(cHaiku2, 90102)
	cOpusStillBound := newAffinityRequestContext("sess-cross-model", "claude-opus-5-5")
	ch, _, ok = tryAffinityChannel(cOpusStillBound, "claude-opus-5-5", "enterprise", "", nil)
	require.True(t, ok)
	require.Equal(t, 90101, ch.Id)

	// Re-bind haiku, then verify ClearChannelAffinityCacheByRuleName clears both keys.
	service.RecordChannelAffinity(cHaiku, 90102)
	deleted, err := service.ClearChannelAffinityCacheByRuleName("claude-isolation-test")
	require.NoError(t, err)
	require.Equal(t, 2, deleted)

	// 3. When primary channel is actually disabled, failover DOES overwrite primary affinity.
	cDisabled := newAffinityRequestContext("sess-disabled", "claude-opus-5-5")
	_, _ = service.GetPreferredChannelByAffinity(cDisabled, "claude-opus-5-5", "enterprise")
	cDisabled.Set("channel_id", 90101)
	service.RecordChannelAffinity(cDisabled, 90101)

	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 90101).Update("status", common.ChannelStatusManuallyDisabled).Error)
	require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", 90101).Update("enabled", false).Error)
	model.InitChannelCache()

	cFailover := newAffinityRequestContext("sess-disabled", "claude-opus-5-5")
	ch, _, selectErr = selectChannelForRequest(cFailover, "claude-opus-5-5", "enterprise", "", nil)
	require.Nil(t, selectErr)
	require.Equal(t, 90102, ch.Id)
	service.RecordChannelAffinity(cFailover, 90102)

	prefID, found := service.GetPreferredChannelByAffinity(newAffinityRequestContext("sess-disabled", "claude-opus-5-5"), "claude-opus-5-5", "enterprise")
	require.True(t, found)
	require.Equal(t, 90102, prefID)
}

func TestAffinitySlowTTFTKeepsStickySessionWhileNewSessionAvoidsSlowChannel(t *testing.T) {
	_ = setupAffinityIsolationPool(t)
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"route_routing_setting.health_routing_enabled": "true",
		"route_routing_setting.probe_percent":          "0",
	}))
	restore := routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 90103, Model: "claude-sonnet-5-5", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: routeinsight.ReasonSlowTTFT}},
		routeinsight.HealthEntry{ChannelID: 90102, Model: "claude-sonnet-5-5", Health: routeinsight.RouteHealth{Status: routeinsight.StatusHealthy, Score: 0.98}},
	)
	t.Cleanup(restore)

	// Existing session already bound to #90103 stays on #90103 despite slow_ttft.
	cSeed := newAffinityRequestContext("sess-sticky-slow", "claude-sonnet-5-5")
	_, _ = service.GetPreferredChannelByAffinity(cSeed, "claude-sonnet-5-5", "enterprise")
	cSeed.Set("channel_id", 90103)
	service.RecordChannelAffinity(cSeed, 90103)

	cSticky := newAffinityRequestContext("sess-sticky-slow", "claude-sonnet-5-5")
	ch, _, selectErr := selectChannelForRequest(cSticky, "claude-sonnet-5-5", "enterprise", "", nil)
	require.Nil(t, selectErr)
	require.Equal(t, 90103, ch.Id)

	// A brand-new session still avoids slow #90103 and picks #90102.
	for i := 0; i < 5; i++ {
		cNew := newAffinityRequestContext("sess-new-fast", "claude-sonnet-5-5")
		ch, _, selectErr = selectChannelForRequest(cNew, "claude-sonnet-5-5", "enterprise", "", nil)
		require.Nil(t, selectErr)
		require.Equal(t, 90102, ch.Id)
	}
}

func TestAffinityRequestMismatchSuppressesOverwriteAndRelease(t *testing.T) {
	_ = setupAffinityIsolationPool(t)

	cSeed := newAffinityRequestContext("sess-tier", "claude-opus-5-5")
	_, _ = service.GetPreferredChannelByAffinity(cSeed, "claude-opus-5-5", "enterprise")
	cSeed.Set("channel_id", 90101)
	service.RecordChannelAffinity(cSeed, 90101)

	// Drive validateAffinityChannel -> affinityCandidateRequestMismatch through a real
	// service-tier mismatch (channel #90101 does not support paid "fast" tier).
	cTurn := newAffinityRequestContext("sess-tier", "claude-opus-5-5")
	cTurn.Set(service.ManagedServiceTierKey, true)
	cTurn.Set(service.RequestedServiceTierKey, "fast")
	ch, _, ok := tryAffinityChannel(cTurn, "claude-opus-5-5", "enterprise", "", nil)
	require.False(t, ok)
	require.Nil(t, ch)
	// Repeated relay-layer lookup on the same context keeps suppression active.
	ch, _, ok = ResolveAffinityChannelForRelay(cTurn, "claude-opus-5-5", "enterprise", nil)
	require.False(t, ok)
	require.Nil(t, ch)

	cTurn.Set("channel_id", 90102)
	service.RecordChannelAffinity(cTurn, 90102)
	service.ReleaseChannelAffinityOnFailure(cTurn, 90101)

	prefID, found := service.GetPreferredChannelByAffinity(newAffinityRequestContext("sess-tier", "claude-opus-5-5"), "claude-opus-5-5", "enterprise")
	require.True(t, found)
	require.Equal(t, 90101, prefID)
}

func TestAffinityStaleAuxModelHealthDoesNotOverwritePrimary(t *testing.T) {
	_ = setupAffinityIsolationPool(t)
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"route_routing_setting.health_routing_enabled": "true",
		"route_routing_setting.probe_percent":          "0",
	}))
	// Channel #90101 no longer serves claude-haiku-5-5, even if it still has a stale
	// unhealthy health entry for claude-haiku-5-5.
	restore := routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 90101, Model: "claude-haiku-5-5", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: "low_success_rate"}},
		routeinsight.HealthEntry{ChannelID: 90102, Model: "claude-haiku-5-5", Health: routeinsight.RouteHealth{Status: routeinsight.StatusHealthy, Score: 0.99}},
	)
	t.Cleanup(restore)

	cSeed := newAffinityRequestContext("sess-stale-aux", "claude-opus-5-5")
	_, _ = service.GetPreferredChannelByAffinity(cSeed, "claude-opus-5-5", "enterprise")
	cSeed.Set("channel_id", 90101)
	service.RecordChannelAffinity(cSeed, 90101)

	cAux := newAffinityRequestContext("sess-stale-aux", "claude-haiku-5-5")
	ch, _, selectErr := selectChannelForRequest(cAux, "claude-haiku-5-5", "enterprise", "", nil)
	require.Nil(t, selectErr)
	require.Equal(t, 90102, ch.Id)
	// Repeated lookup from relay layer preserves model-scoped key cleanly.
	_, _, ok := ResolveAffinityChannelForRelay(cAux, "claude-haiku-5-5", "enterprise", nil)
	require.False(t, ok)
	cAux.Set("channel_id", 90102)
	service.RecordChannelAffinity(cAux, 90102)

	// Primary opus binding on #90101 must remain untouched.
	prefID, found := service.GetPreferredChannelByAffinity(newAffinityRequestContext("sess-stale-aux", "claude-opus-5-5"), "claude-opus-5-5", "enterprise")
	require.True(t, found)
	require.Equal(t, 90101, prefID)
}
