package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/samber/hot"
	"github.com/stretchr/testify/require"
)

func newAffinityTestCtx(t *testing.T, path string, body string, headers map[string]string, tokenID, userID int) *gin.Context {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	for k, v := range headers {
		c.Request.Header.Set(k, v)
	}
	if tokenID > 0 {
		common.SetContextKey(c, constant.ContextKeyTokenId, tokenID)
	}
	if userID > 0 {
		common.SetContextKey(c, constant.ContextKeyUserId, userID)
	}
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	return c
}

func withIsolatedAffinitySetting(t *testing.T, next operation_setting.ChannelAffinitySetting) {
	t.Helper()
	s := operation_setting.GetChannelAffinitySetting()
	old := *s
	*s = next
	ClearChannelAffinityCacheAll()
	t.Cleanup(func() {
		ClearChannelAffinityCacheAll()
		*s = old
	})
}

func TestHeaderAffinityExtractionAndSensitiveHeaderBlock(t *testing.T) {
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{
		Enabled:           true,
		SwitchOnSuccess:   true,
		DefaultTTLSeconds: 600,
		Rules: []operation_setting.ChannelAffinityRule{
			{
				Name:       "header-rule",
				ModelRegex: []string{"^claude-.*$"},
				PathRegex:  []string{"/v1/messages"},
				KeySources: []operation_setting.ChannelAffinityKeySource{
					{Type: "header", Key: "Authorization"},
					{Type: "header", Key: "X-Api-Key"},
					{Type: "header", Key: "X-Claude-Code-Session-Id"},
				},
				IncludeRuleName:   true,
				IncludeUsingGroup: true,
			},
		},
	})

	c1 := newAffinityTestCtx(t, "/v1/messages", `{}`, map[string]string{
		"Authorization":            "Bearer secret-token",
		"X-Api-Key":                "sk-secret",
		"X-Claude-Code-Session-Id": "cc-sess-001",
	}, 10, 1)
	_, found := GetPreferredChannelByAffinity(c1, "claude-sonnet-4-5", "default")
	require.False(t, found)
	meta, ok := getChannelAffinityMeta(c1)
	require.True(t, ok)
	require.Equal(t, "header", meta.KeySourceType)
	require.Equal(t, "X-Claude-Code-Session-Id", meta.KeySourceKey)
	RecordChannelAffinity(c1, 55)

	// Blocked auth headers alone must never produce an affinity key.
	cBlocked := newAffinityTestCtx(t, "/v1/messages", `{}`, map[string]string{
		"Authorization": "Bearer secret-token",
		"X-Api-Key":     "sk-secret",
		"Cookie":        "session=abc",
	}, 10, 1)
	_, found = GetPreferredChannelByAffinity(cBlocked, "claude-sonnet-4-5", "default")
	require.False(t, found)
	_, ok = getChannelAffinityMeta(cBlocked)
	require.False(t, ok)

	// Case-insensitive header lookup hits the recorded channel.
	c2 := newAffinityTestCtx(t, "/v1/messages", `{}`, map[string]string{
		"x-claude-code-session-id": "cc-sess-001",
	}, 10, 1)
	chID, found := GetPreferredChannelByAffinity(c2, "claude-sonnet-4-5", "default")
	require.True(t, found)
	require.Equal(t, 55, chID)
}

func TestPromptPrefixFingerprintStabilityAndIsolation(t *testing.T) {
	// Turn 1: string content + cache_control on system.
	turn1 := newAffinityTestCtx(t, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"system": [{"type":"text","text":"Current time: 10:00:00","cache_control":{"type":"ephemeral"}}],
		"messages": [
			{"role": "user", "content": [{"type":"text","text":"Please refactor the channel affinity routing layer to fix auto group mismatches.","cache_control":{"type":"ephemeral"}}]}
		]
	}`, nil, 101, 1)

	// Turn 2: dynamic system changed, cache_control moved off messages[0], plus assistant+user follow-up.
	turn2 := newAffinityTestCtx(t, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"system": [{"type":"text","text":"Current time: 10:05:32 git dirty","cache_control":{"type":"ephemeral"}}],
		"messages": [
			{"role": "user", "content": "Please refactor the channel affinity routing layer to fix auto group mismatches."},
			{"role": "assistant", "content": "Sure, let us inspect middleware/distributor.go first."},
			{"role": "user", "content": [{"type":"text","text":"Go ahead and apply the patch.","cache_control":{"type":"ephemeral"}}]}
		]
	}`, nil, 101, 1)

	// Turn 2 with Cline <environment_details> injected on first turn.
	turnWithEnv := newAffinityTestCtx(t, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"messages": [
			{"role": "user", "content": "Please refactor the channel affinity routing layer to fix auto group mismatches.\n<environment_details>open_tabs=a.go,b.go</environment_details>"},
			{"role": "assistant", "content": "Working on it."}
		]
	}`, nil, 101, 1)

	fp1 := extractPromptPrefixFingerprint(turn1)
	fp2 := extractPromptPrefixFingerprint(turn2)
	fpEnv := extractPromptPrefixFingerprint(turnWithEnv)
	require.NotEmpty(t, fp1)
	require.Equal(t, fp1, fp2, "moving cache_control, changing system prompt, or string/array conversion must keep the same fingerprint")
	require.Equal(t, fp1, fpEnv, "stripping dynamic environment_details must keep the same fingerprint")

	// Different conversation on same token produces a different fingerprint.
	otherConv := newAffinityTestCtx(t, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"system": "You are helpful.",
		"messages": [{"role": "user", "content": "Write unit tests for Redis hybrid cache SetNXWithTTL behavior."}]
	}`, nil, 101, 1)
	fpOther := extractPromptPrefixFingerprint(otherConv)
	require.NotEmpty(t, fpOther)
	require.NotEqual(t, fp1, fpOther)

	// Same conversation text under a different token must be isolated.
	otherToken := newAffinityTestCtx(t, "/v1/messages", `{
		"model": "claude-sonnet-4-5",
		"messages": [
			{"role": "user", "content": "Please refactor the channel affinity routing layer to fix auto group mismatches."}
		]
	}`, nil, 202, 2)
	fpOtherToken := extractPromptPrefixFingerprint(otherToken)
	require.NotEmpty(t, fpOtherToken)
	require.NotEqual(t, fp1, fpOtherToken)

	// Tiny single-turn probe without system/tools/media must not bind.
	tinyProbe := newAffinityTestCtx(t, "/v1/chat/completions", `{"model":"gpt-5","messages":[{"role":"user","content":"OK"}]}`, nil, 101, 1)
	require.Empty(t, extractPromptPrefixFingerprint(tinyProbe))

	// Short multi-turn conversation DOES bind once turn 2 arrives.
	shortMultiTurn := newAffinityTestCtx(t, "/v1/chat/completions", `{"model":"gpt-5","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"hello!"},{"role":"user","content":"help me"}]}`, nil, 101, 1)
	require.NotEmpty(t, extractPromptPrefixFingerprint(shortMultiTurn))

	// OpenAI Responses & Gemini explicit cachedContent.
	resp1 := newAffinityTestCtx(t, "/v1/responses", `{"model":"gpt-5","instructions":"Be concise.","input":[{"role":"user","content":[{"type":"input_text","text":"Explain Go memory model."}]}]}`, nil, 101, 1)
	resp2 := newAffinityTestCtx(t, "/v1/responses", `{"model":"gpt-5","instructions":"Be concise v2.","input":[{"role":"user","content":"Explain Go memory model."},{"role":"assistant","content":"..."}]}`, nil, 101, 1)
	require.NotEmpty(t, extractPromptPrefixFingerprint(resp1))
	require.Equal(t, extractPromptPrefixFingerprint(resp1), extractPromptPrefixFingerprint(resp2))

	gemCache := newAffinityTestCtx(t, "/v1beta/models/gemini-2.5-pro:generateContent", `{"cachedContent":"cachedContents/abc123","contents":[{"role":"user","parts":[{"text":"hi"}]}]}`, nil, 101, 1)
	require.True(t, strings.HasPrefix(extractPromptPrefixFingerprint(gemCache), "gcache:t:101:"))
}

func TestAutoSessionFallbackCoversLegacyRulesAndUnmatchedEndpoints(t *testing.T) {
	// Simulate an existing production DB rule that only configured gjson:prompt_cache_key.
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{
		Enabled:                    true,
		SwitchOnSuccess:            true,
		AutoSessionFallbackEnabled: true,
		DefaultTTLSeconds:          600,
		Rules: []operation_setting.ChannelAffinityRule{
			{
				Name:               "codex trace",
				ModelRegex:         []string{"^gpt-.*$"},
				PathRegex:          []string{"/v1/responses"},
				KeySources:         []operation_setting.ChannelAffinityKeySource{{Type: "gjson", Path: "prompt_cache_key"}},
				SkipRetryOnFailure: true,
				IncludeUsingGroup:  true,
				IncludeRuleName:    true,
			},
		},
	})

	// Turn 1 on /v1/responses binds via prompt_cache_key = "codex-uuid-1".
	c1 := newAffinityTestCtx(t, "/v1/responses", `{"model":"gpt-5","prompt_cache_key":"codex-uuid-1"}`, map[string]string{"Session_id": "codex-uuid-1"}, 301, 3)
	_, found := GetPreferredChannelByAffinity(c1, "gpt-5", "default")
	require.False(t, found)
	RecordChannelAffinity(c1, 77)

	// Turn 2 on /v1/responses/compact lacks prompt_cache_key, only carries Session_id header:
	// auto session fallback inherits "codex trace" rule and hits the exact same cache key!
	cCompact := newAffinityTestCtx(t, "/v1/responses/compact", `{"model":"gpt-5","input":[]}`, map[string]string{"Session_id": "codex-uuid-1"}, 301, 3)
	chID, found := GetPreferredChannelByAffinity(cCompact, "gpt-5", "default")
	require.True(t, found)
	require.Equal(t, 77, chID)

	// Unmatched /v1/chat/completions falls back to built-in "auto_session" rule via prompt_prefix.
	chatTurn1 := newAffinityTestCtx(t, "/v1/chat/completions", `{"model":"deepseek-chat","messages":[{"role":"user","content":"Design a low-latency distributed cache invalidation protocol for our API gateway."}]}`, nil, 301, 3)
	_, found = GetPreferredChannelByAffinity(chatTurn1, "deepseek-chat", "default")
	require.False(t, found)
	RecordChannelAffinity(chatTurn1, 88)

	chatTurn2 := newAffinityTestCtx(t, "/v1/chat/completions", `{"model":"deepseek-chat","messages":[{"role":"user","content":"Design a low-latency distributed cache invalidation protocol for our API gateway."},{"role":"assistant","content":"Let us break this into 3 layers."},{"role":"user","content":"Detail layer 2."}]}`, nil, 301, 3)
	chID, found = GetPreferredChannelByAffinity(chatTurn2, "deepseek-chat", "default")
	require.True(t, found)
	require.Equal(t, 88, chID)

	stats := GetChannelAffinityCacheStats()
	require.Equal(t, 1, stats.ByRuleName[BuiltInAffinityRuleAutoSession])
	deleted, err := ClearChannelAffinityCacheByRuleName(BuiltInAffinityRuleAutoSession)
	require.NoError(t, err)
	require.Equal(t, 1, deleted)

	// Turning AutoSessionFallbackEnabled off disables implicit fallback and records miss diag.
	operation_setting.GetChannelAffinitySetting().AutoSessionFallbackEnabled = false
	chatOff := newAffinityTestCtx(t, "/v1/chat/completions", `{"model":"deepseek-chat","messages":[{"role":"user","content":"Design a low-latency distributed cache invalidation protocol for our API gateway."}]}`, nil, 301, 3)
	_, found = GetPreferredChannelByAffinity(chatOff, "deepseek-chat", "default")
	require.False(t, found)
	adminInfo := map[string]interface{}{}
	AppendChannelAffinityAdminInfo(chatOff, adminInfo)
	require.NotContains(t, adminInfo, "channel_affinity")
	miss, ok := adminInfo["channel_affinity_miss"].(map[string]interface{})
	require.True(t, ok)
	require.Equal(t, AffinityDiagNoRuleMatched, miss["reason"])
}

func TestResponsesPreviousResponseIDChainAffinity(t *testing.T) {
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{
		Enabled:                    true,
		SwitchOnSuccess:            true,
		AutoSessionFallbackEnabled: true,
		DefaultTTLSeconds:          600,
		Rules:                      nil,
	})

	// Turn 1 succeeds on channel #41 and produces response ID "resp_chain_001".
	c1 := newAffinityTestCtx(t, "/v1/responses", `{"model":"gpt-5","input":"hello"}`, nil, 501, 5)
	common.SetContextKey(c1, constant.ContextKeyUsingGroup, "default")
	_, _ = GetPreferredChannelByAffinity(c1, "gpt-5", "default")
	SetChannelAffinityResponsesResponseID(c1, "resp_chain_001")
	RecordChannelAffinity(c1, 41)

	// Turn 2 with previous_response_id on same token hits channel #41.
	c2 := newAffinityTestCtx(t, "/v1/responses", `{"model":"gpt-5","previous_response_id":"resp_chain_001","input":"follow up"}`, nil, 501, 5)
	chID, found := GetPreferredChannelByAffinity(c2, "gpt-5", "default")
	require.True(t, found)
	require.Equal(t, 41, chID)

	// Different token must not see token 501's response chain binding.
	cOther := newAffinityTestCtx(t, "/v1/responses", `{"model":"gpt-5","previous_response_id":"resp_chain_001","input":"follow up"}`, nil, 502, 6)
	_, found = GetPreferredChannelByAffinity(cOther, "gpt-5", "default")
	require.False(t, found)

	stats := GetChannelAffinityCacheStats()
	require.Equal(t, 1, stats.ByRuleName[BuiltInAffinityRuleResponsesChain])
	deleted, err := ClearChannelAffinityCacheByRuleName(BuiltInAffinityRuleResponsesChain)
	require.NoError(t, err)
	require.Equal(t, 1, deleted)
}

func TestSwitchOnSuccessFalsePreservesExistingBinding(t *testing.T) {
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{
		Enabled:           true,
		SwitchOnSuccess:   false,
		DefaultTTLSeconds: 600,
		Rules: []operation_setting.ChannelAffinityRule{
			{
				Name:              "sticky-rule",
				ModelRegex:        []string{"^model-x$"},
				KeySources:        []operation_setting.ChannelAffinityKeySource{{Type: "context_string", Key: "sess"}},
				IncludeRuleName:   true,
				IncludeUsingGroup: true,
			},
		},
	})

	// Initial miss binds channel #10.
	c1 := newAffinityTestCtx(t, "/v1/chat/completions", `{}`, nil, 1, 1)
	c1.Set("sess", "s-1")
	_, found := GetPreferredChannelByAffinity(c1, "model-x", "default")
	require.False(t, found)
	RecordChannelAffinity(c1, 10)

	// Subsequent turn sees #10, falls back/retries to #20 and succeeds -> must NOT overwrite #10.
	c2 := newAffinityTestCtx(t, "/v1/chat/completions", `{}`, nil, 1, 1)
	c2.Set("sess", "s-1")
	chID, found := GetPreferredChannelByAffinity(c2, "model-x", "default")
	require.True(t, found)
	require.Equal(t, 10, chID)
	c2.Set("channel_id", 20)
	RecordChannelAffinity(c2, 20)

	c3 := newAffinityTestCtx(t, "/v1/chat/completions", `{}`, nil, 1, 1)
	c3.Set("sess", "s-1")
	chID, found = GetPreferredChannelByAffinity(c3, "model-x", "default")
	require.True(t, found)
	require.Equal(t, 10, chID, "SwitchOnSuccess=false must keep existing bound channel")
}

func TestProvisionalAffinityBindingAndRelease(t *testing.T) {
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{
		Enabled:           true,
		SwitchOnSuccess:   true,
		DefaultTTLSeconds: 600,
		Rules: []operation_setting.ChannelAffinityRule{
			{
				Name:              "prov-rule",
				ModelRegex:        []string{"^model-p$"},
				KeySources:        []operation_setting.ChannelAffinityKeySource{{Type: "context_string", Key: "sess"}},
				IncludeRuleName:   true,
				IncludeUsingGroup: true,
			},
		},
	})
	original := getChannelAffinityCache()
	t.Cleanup(func() { channelAffinityCache = original })
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			channelAffinityCache = cachex.NewHybridCache(cachex.HybridCacheConfig[affinityBinding]{
				Namespace:    cachex.Namespace(channelAffinityCacheNamespace),
				Redis:        client,
				RedisEnabled: func() bool { return backend == "redis" },
				RedisCodec:   affinityBindingCodec{},
				Memory: func() *hot.HotCache[string, affinityBinding] {
					return hot.NewHotCache[string, affinityBinding](hot.LRU, 100).WithTTL(time.Hour).Build()
				},
			})

			// Turn 1 misses cache, then installs provisional binding #31 before upstream completes.
			c1 := newAffinityTestCtx(t, "/v1/messages", `{}`, nil, 1, 1)
			c1.Set("sess", "concurrent-1")
			_, found := GetPreferredChannelByAffinity(c1, "model-p", "default")
			require.False(t, found)
			BindChannelAffinityProvisional(c1, 31)

			// Concurrent sibling request immediately sees channel #31.
			c2 := newAffinityTestCtx(t, "/v1/messages", `{}`, nil, 1, 1)
			c2.Set("sess", "concurrent-1")
			chID, found := GetPreferredChannelByAffinity(c2, "model-p", "default")
			require.True(t, found)
			require.Equal(t, 31, chID)

			// If Turn 1 fails, releasing provisional binding removes #31 cleanly.
			ReleaseProvisionalChannelAffinity(c1, 31)
			c3 := newAffinityTestCtx(t, "/v1/messages", `{}`, nil, 1, 1)
			c3.Set("sess", "concurrent-1")
			_, found = GetPreferredChannelByAffinity(c3, "model-p", "default")
			require.False(t, found)

			// Two requests miss simultaneously. A sibling confirms the same
			// channel before the provisional owner reports an upstream failure.
			operation_setting.GetChannelAffinitySetting().SwitchOnSuccess = false
			cFirst := newAffinityTestCtx(t, "/v1/messages", "{}", nil, 1, 1)
			cFirst.Set("sess", "overlap")
			cLate := newAffinityTestCtx(t, "/v1/messages", "{}", nil, 1, 1)
			cLate.Set("sess", "overlap")
			_, _ = GetPreferredChannelByAffinity(cFirst, "model-p", "default")
			_, _ = GetPreferredChannelByAffinity(cLate, "model-p", "default")
			require.False(t, BindChannelAffinityProvisional(cFirst, 61))
			require.True(t, BindChannelAffinityProvisional(cLate, 62))
			cSuccess := newAffinityTestCtx(t, "/v1/messages", "{}", nil, 1, 1)
			cSuccess.Set("sess", "overlap")
			id, ok := GetPreferredChannelByAffinity(cSuccess, "model-p", "default")
			require.True(t, ok)
			require.Equal(t, 61, id)
			RecordChannelAffinity(cSuccess, 61)
			ReleaseProvisionalChannelAffinity(cFirst, 61)
			ReleaseChannelAffinityOnFailure(cFirst, 61)
			RecordChannelAffinity(cLate, 62)
			id, ok = GetPreferredChannelByAffinity(cFirst, "model-p", "default")
			require.True(t, ok)
			require.Equal(t, 61, id)
			if backend == "redis" {
				meta, _ := getChannelAffinityMeta(cFirst)
				require.Equal(t, 600*time.Second, server.TTL(meta.CacheKey))
			}
			operation_setting.GetChannelAffinitySetting().SwitchOnSuccess = true

			// SetNX must not overwrite an existing confirmed binding.
			cConfirmed := newAffinityTestCtx(t, "/v1/messages", `{}`, nil, 1, 1)
			cConfirmed.Set("sess", "confirmed-1")
			_, _ = GetPreferredChannelByAffinity(cConfirmed, "model-p", "default")
			RecordChannelAffinity(cConfirmed, 44)

			cRace := newAffinityTestCtx(t, "/v1/messages", `{}`, nil, 1, 1)
			cRace.Set("sess", "confirmed-1")
			_, _ = GetPreferredChannelByAffinity(cRace, "model-p", "default")
			meta, _ := getChannelAffinityMeta(cRace)
			meta.Binding = affinityBinding{} // Simulate race where cache lookup happened just before confirmation.
			setChannelAffinityContext(cRace, meta)
			BindChannelAffinityProvisional(cRace, 99)

			cCheck := newAffinityTestCtx(t, "/v1/messages", `{}`, nil, 1, 1)
			cCheck.Set("sess", "confirmed-1")
			chID, found = GetPreferredChannelByAffinity(cCheck, "model-p", "default")
			require.True(t, found)
			require.Equal(t, 44, chID)
		})
	}
}
