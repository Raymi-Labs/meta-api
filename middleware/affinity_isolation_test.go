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

func TestAffinityClaudeSessionMissingSkipsOnlyAccountFallback(t *testing.T) {
	setupAffinityIsolationPool(t)
	const opus = "claude-opus-5-5"
	affinity := operation_setting.GetChannelAffinitySetting()
	session := operation_setting.ChannelAffinityKeySource{Type: "gjson", Path: "metadata.user_id"}
	account := operation_setting.ChannelAffinityKeySource{Type: "context_int", Key: "id"}
	custom := operation_setting.ChannelAffinityKeySource{Type: "context_string", Key: "session_key"}
	rule := affinity.Rules[0]
	rule.ModelRegex = []string{"^claude-.*$", "^other$"}
	rule.KeySources = []operation_setting.ChannelAffinityKeySource{session, account}
	affinity.Rules = []operation_setting.ChannelAffinityRule{rule}
	request := func(modelName, metadata string) *gin.Context {
		c := newAffinityRequestContext("explicit-session", modelName)
		common.SetContextKey(c, constant.ContextKeyUserId, 42)
		if metadata != "" {
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(metadata))
		}
		t.Cleanup(func() { common.CleanupBodyStorage(c) })
		return c
	}
	setRouting := func(enabled string) {
		require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
			"route_routing_setting.health_routing_enabled": enabled,
			"route_routing_setting.probe_percent":          "0",
		}))
	}
	checkBinding := func(c *gin.Context, name string, want int) {
		t.Helper()
		id, found := service.GetPreferredChannelByAffinity(c, name, "enterprise")
		require.True(t, found)
		require.Equal(t, want, id)
	}

	// Simulate an account binding left behind before smart routing was enabled.
	setRouting("false")
	seed := request(opus, "")
	_, found := service.GetPreferredChannelByAffinity(seed, opus, "enterprise")
	require.False(t, found)
	service.RecordChannelAffinity(seed, 90101)
	setRouting("true")
	checkBinding(request(opus, ""), opus, 90101) // No fresh snapshot yet.

	// Slow TTFT steers new traffic to #90102, but preserves genuine affinity.
	t.Cleanup(routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 90101, Model: opus, Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: routeinsight.ReasonSlowTTFT}},
		routeinsight.HealthEntry{ChannelID: 90102, Model: opus, Health: routeinsight.RouteHealth{Status: routeinsight.StatusHealthy}},
	))
	for _, body := range []string{"", `{"metadata":{"user_id":"   "}}`, `{"metadata":{"user_id":null}}`, `{"metadata":{"user_id":{}}}`} {
		c := request(opus, body)
		ch, group, err := selectChannelForRequest(c, opus, "enterprise", "", nil)
		require.Nil(t, err)
		require.Equal(t, "enterprise", group)
		require.Equal(t, 90102, ch.Id)
		_, _, sticky := ResolveAffinityChannelForRelay(c, opus, group, nil)
		require.False(t, sticky)
		_, hasKey := service.GetChannelAffinityStatsContext(c)
		require.False(t, hasKey)
		service.RecordChannelAffinity(c, ch.Id)
		service.ReleaseChannelAffinityOnFailure(c, 90101)
	}
	setRouting("false")
	checkBinding(request(opus, ""), opus, 90101) // Old binding neither overwritten nor deleted.
	setRouting("true")
	checkBinding(request("other", ""), "other", 90101)

	const sessionBody = `{"metadata":{"user_id":"conversation-1"}}`
	realSession := request(opus, sessionBody)
	_, found = service.GetPreferredChannelByAffinity(realSession, opus, "enterprise")
	require.False(t, found)
	service.RecordChannelAffinity(realSession, 90101)
	ch, _, sticky := ResolveAffinityChannelForRelay(request(opus, sessionBody), opus, "enterprise", nil)
	require.True(t, sticky)
	require.Equal(t, 90101, ch.Id)

	// Other explicit sources in the same rule and subsequent rules still work.
	affinity.Rules[0].KeySources = []operation_setting.ChannelAffinityKeySource{session, account, custom}
	extra := request(opus, "")
	_, found = service.GetPreferredChannelByAffinity(extra, opus, "enterprise")
	require.False(t, found)
	service.RecordChannelAffinity(extra, 90102)
	checkBinding(request(opus, ""), opus, 90102)
	primary := rule
	primary.KeySources = []operation_setting.ChannelAffinityKeySource{account, session}
	affinity.Rules = []operation_setting.ChannelAffinityRule{primary}
	checkBinding(request(opus, ""), opus, 90101)
	primary.Name = "explicit-account-rule"
	affinity.Rules = []operation_setting.ChannelAffinityRule{rule, primary}
	next := request(opus, "")
	_, found = service.GetPreferredChannelByAffinity(next, opus, "enterprise")
	require.False(t, found)
	stats, ok := service.GetChannelAffinityStatsContext(next)
	require.True(t, ok)
	require.Equal(t, primary.Name, stats.RuleName)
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

func TestAffinityAllChannelsUnhealthyPreservesStickySession(t *testing.T) {
	_ = setupAffinityIsolationPool(t)
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"route_routing_setting.health_routing_enabled": "true",
		"route_routing_setting.probe_percent":          "0",
	}))
	// Both opus channels (#90101 and #90102) are failing during a provider-wide wobble.
	restore := routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 90101, Model: "claude-opus-5-5", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: "low_success_rate"}},
		routeinsight.HealthEntry{ChannelID: 90102, Model: "claude-opus-5-5", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: "low_success_rate"}},
	)
	t.Cleanup(restore)

	cSeed := newAffinityRequestContext("sess-all-unhealthy", "claude-opus-5-5")
	_, _ = service.GetPreferredChannelByAffinity(cSeed, "claude-opus-5-5", "enterprise")
	cSeed.Set("channel_id", 90101)
	service.RecordChannelAffinity(cSeed, 90101)

	// With no healthier alternative, sticky session must stay on #90101 rather than bouncing randomly.
	for i := 0; i < 6; i++ {
		c := newAffinityRequestContext("sess-all-unhealthy", "claude-opus-5-5")
		ch, _, selectErr := selectChannelForRequest(c, "claude-opus-5-5", "enterprise", "", nil)
		require.Nil(t, selectErr)
		require.Equal(t, 90101, ch.Id)
	}

	// Once #90102 becomes healthy (or slow_ttft only), affinity evicts #90101 cleanly.
	restore()
	restore = routeinsight.SetHealthForTesting(
		routeinsight.HealthEntry{ChannelID: 90101, Model: "claude-opus-5-5", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: "low_success_rate"}},
		routeinsight.HealthEntry{ChannelID: 90102, Model: "claude-opus-5-5", Health: routeinsight.RouteHealth{Status: routeinsight.StatusUnhealthy, Reason: routeinsight.ReasonSlowTTFT}},
	)
	t.Cleanup(restore)
	cEvict := newAffinityRequestContext("sess-all-unhealthy", "claude-opus-5-5")
	ch, _, selectErr := selectChannelForRequest(cEvict, "claude-opus-5-5", "enterprise", "", nil)
	require.Nil(t, selectErr)
	require.Equal(t, 90102, ch.Id)
	admin := map[string]interface{}{}
	service.AppendChannelAffinityAdminInfo(cEvict, admin)
	require.NotContains(t, admin, "channel_affinity")
	miss, ok := admin["channel_affinity_miss"].(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, service.AffinityDiagRouteHealthUnhealthy, miss["reason"])
	require.Equal(t, 90101, miss["bound_channel_id"])
}

func TestAffinityMultiKeySessionStickinessAndIsolation(t *testing.T) {
	db := setupAffinityIsolationPool(t)
	p3 := int64(3)
	multiCh := model.Channel{
		Id:       90199,
		Name:     "multi-key-claude",
		Type:     constant.ChannelTypeAnthropic,
		Status:   common.ChannelStatusEnabled,
		Key:      "key-a\nkey-b\nkey-c",
		Group:    "enterprise",
		Models:   "claude-multi-test",
		Priority: &p3,
		ChannelInfo: model.ChannelInfo{
			IsMultiKey:   true,
			MultiKeySize: 3,
			MultiKeyMode: constant.MultiKeyModePolling,
		},
	}
	require.NoError(t, db.Create(&multiCh).Error)
	require.NoError(t, db.Create(&model.Ability{
		Group:     "enterprise",
		Model:     "claude-multi-test",
		ChannelId: 90199,
		Enabled:   true,
		Priority:  &p3,
		Weight:    1,
	}).Error)
	model.InitChannelCache()

	runTurn := func(session string) string {
		c := newAffinityRequestContext(session, "claude-multi-test")
		common.SetContextKey(c, constant.ContextKeyTokenId, 777)
		ch, _, selectErr := selectChannelForRequest(c, "claude-multi-test", "enterprise", "", nil)
		require.Nil(t, selectErr)
		require.Equal(t, 90199, ch.Id)
		service.RecordChannelAffinity(c, ch.Id)
		return common.GetContextKeyString(c, constant.ContextKeyChannelKey)
	}

	// Session A sticks to the same upstream key across repeated turns in polling mode (even without Redis).
	keyA1 := runTurn("mk-sess-a")
	keyA2 := runTurn("mk-sess-a")
	keyA3 := runTurn("mk-sess-a")
	require.Equal(t, keyA1, keyA2)
	require.Equal(t, keyA1, keyA3)

	// Session B on the SAME token gets its own key via polling instead of piling onto Session A's key.
	keyB1 := runTurn("mk-sess-b")
	keyB2 := runTurn("mk-sess-b")
	require.NotEqual(t, keyA1, keyB1)
	require.Equal(t, keyB1, keyB2)
}

func TestAffinityResponsesKeepActualKeyAndSkipQuotaFailure(t *testing.T) {
	setupAffinityIsolationPool(t)
	setting := operation_setting.GetChannelAffinitySetting()
	setting.AutoSessionFallbackEnabled = true
	ch := &model.Channel{Id: 90151, Type: constant.ChannelTypeOpenAI, Key: "first\nsecond", Status: common.ChannelStatusEnabled, ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2}}
	ctx := func(input string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(input))
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenId, 701)
		t.Cleanup(func() { common.CleanupBodyStorage(c) })
		return c
	}
	first := ctx(`{"input":"first"}`)
	require.Nil(t, SetupContextForSelectedChannelKey(first, ch, "model", "second", 1))
	service.SetChannelAffinityResponsesResponseID(first, "resp_key_test")
	service.RecordChannelAffinity(first, ch.Id)

	next := ctx(`{"previous_response_id":"resp_key_test","input":"continue"}`)
	id, ok := service.GetPreferredChannelByAffinity(next, "model", "default")
	require.True(t, ok)
	require.Equal(t, ch.Id, id)
	require.Nil(t, SetupContextForSelectedChannel(next, ch, "model"))
	require.Equal(t, "second", common.GetContextKeyString(next, constant.ContextKeyChannelKey))
	ExcludeFailedChannelKey(next, ch.Id)
	require.Nil(t, SetupContextForSelectedChannel(next, ch, "model"))
	require.Equal(t, "first", common.GetContextKeyString(next, constant.ContextKeyChannelKey), "quota retry must skip the failed key without Redis")
	ch.ChannelInfo.MultiKeyStatusList = map[int]int{1: common.ChannelStatusManuallyDisabled}
	last := ctx(`{"previous_response_id":"resp_key_test"}`)
	_, _ = service.GetPreferredChannelByAffinity(last, "model", "default")
	require.Nil(t, SetupContextForSelectedChannel(last, ch, "model"))
	require.Equal(t, "first", common.GetContextKeyString(last, constant.ContextKeyChannelKey))
}
