package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAffinitySessionSourceIsolation(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		header     map[string]string
	}{
		{"header", "{}", map[string]string{"X-Session-Id": "shared"}},
		{"codex", `{"prompt_cache_key":"shared"}`, nil},
		{"cachedContent", `{"cachedContent":"cachedContents/shared"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{Enabled: true, AutoSessionFallbackEnabled: true, SwitchOnSuccess: true})
			makeCtx := func(token int) *gin.Context {
				return newAffinityTestCtx(t, "/v1/responses", tc.body, tc.header, token, 3)
			}
			a, b := makeCtx(100), makeCtx(101)
			_, _ = GetPreferredChannelByAffinity(a, "gpt-5", "default")
			RecordChannelAffinity(a, 55)
			_, found := GetPreferredChannelByAffinity(b, "gpt-5", "default")
			require.False(t, found, "different tokens must never share client session bindings")
			one, _, ok := GetChannelAffinityKeyStickyScope(a)
			require.True(t, ok)
			two, _, ok := GetChannelAffinityKeyStickyScope(b)
			require.True(t, ok)
			require.NotEqual(t, one, two)
			require.NotContains(t, one, "shared")
		})
	}
}

func TestAffinityHeaderBeforeWeakPrefix(t *testing.T) {
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{Enabled: true, AutoSessionFallbackEnabled: true, SwitchOnSuccess: true, Rules: []operation_setting.ChannelAffinityRule{{
		ModelRegex: []string{".*"}, Name: "test", SkipRetryOnFailure: true,
		KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "gjson", Path: "metadata.user_id"}, {Type: "prompt_prefix"}},
	}}})
	ctx := func(header string) *gin.Context {
		return newAffinityTestCtx(t, "/v1/messages", `{"system":"agent","messages":[{"role":"user","content":"hello"}]}`, map[string]string{"X-Session-Id": header}, 5, 1)
	}
	a := ctx("first")
	_, _ = GetPreferredChannelByAffinity(a, "claude-test", "default")
	RecordChannelAffinity(a, 23)
	_, found := GetPreferredChannelByAffinity(ctx("second"), "claude-test", "default")
	require.False(t, found, "independent sessions sharing their initial prompt must remain separate")
	fallback := ctx("")
	_, _ = GetPreferredChannelByAffinity(fallback, "claude-test", "default")
	meta, ok := getChannelAffinityMeta(fallback)
	require.True(t, ok)
	require.False(t, meta.SkipRetry, "a guessed prefix does not prove that replay is unsafe")
}

func TestAffinityFallbackGenerationPathsOnly(t *testing.T) {
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{Enabled: true, AutoSessionFallbackEnabled: true})
	for _, path := range []string{"/v1/embeddings", "/v1/audio/transcriptions", "/v1/models/gemini:embedContent", "/v1/images/generations"} {
		c := newAffinityTestCtx(t, path, `{"metadata":{"session_id":"test"}}`, map[string]string{"X-Session-Id": "shared"}, 5, 1)
		_, _ = GetPreferredChannelByAffinity(c, "test", "default")
		_, ok := getChannelAffinityMeta(c)
		require.False(t, ok, path)
	}
}

func TestAffinityProvisionalLateFailureAndDisabledSwitch(t *testing.T) {
	for _, allowSwitch := range []bool{true, false} {
		withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{Enabled: true, AutoSessionFallbackEnabled: true, SwitchOnSuccess: allowSwitch})
		request := func() *gin.Context {
			c := newAffinityTestCtx(t, "/v1/responses", `{}`, map[string]string{"X-Session-Id": "same"}, 7, 1)
			_, _ = GetPreferredChannelByAffinity(c, "test", "default")
			return c
		}
		first, lateMiss := request(), request()
		BindChannelAffinityProvisional(first, 31)
		sibling := request()
		RecordChannelAffinity(sibling, 31)
		ReleaseProvisionalChannelAffinity(first, 31)
		ReleaseChannelAffinityOnFailure(first, 31)
		id, found := GetPreferredChannelByAffinity(request(), "test", "default")
		require.True(t, found, "late failure must preserve a sibling's successful confirmation")
		require.Equal(t, 31, id)
		if !allowSwitch {
			BindChannelAffinityProvisional(lateMiss, 32)
			RecordChannelAffinity(lateMiss, 32)
			id, _ = GetPreferredChannelByAffinity(request(), "test", "default")
			require.Equal(t, 31, id, "a stale miss cannot override an existing binding when switching is off")
		}
	}
}

func TestAffinityResponseIDCannotChangeOwner(t *testing.T) {
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{Enabled: true, AutoSessionFallbackEnabled: true, SwitchOnSuccess: true})
	ctx := func(body string) *gin.Context {
		c := newAffinityTestCtx(t, "/v1/responses", body, nil, 72, 2)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		return c
	}
	first := ctx("{}")
	SetChannelAffinityResponsesResponseID(first, "resp_1")
	RecordChannelAffinity(first, 51)
	second := ctx(`{"previous_response_id":"resp_1"}`)
	id, _ := GetPreferredChannelByAffinity(second, "test", "default")
	require.Equal(t, 51, id)
	SetChannelAffinityResponsesResponseID(second, "resp_2")
	RecordChannelAffinity(second, 52)
	id, _ = GetPreferredChannelByAffinity(ctx(`{"previous_response_id":"resp_1"}`), "test", "default")
	require.Equal(t, 51, id, "fallback must not redirect an existing response")
	id, _ = GetPreferredChannelByAffinity(ctx(`{"previous_response_id":"resp_2"}`), "test", "default")
	require.Equal(t, 52, id)
}

func TestAffinityRejectedSessionCannotBypassRule(t *testing.T) {
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{Enabled: true, AutoSessionFallbackEnabled: true,
		Rules: []operation_setting.ChannelAffinityRule{{Name: "filtered", ModelRegex: []string{".*"}, ValueRegex: "^project-", KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "header", Key: "X-Session-Id"}}}},
	})
	c := newAffinityTestCtx(t, "/v1/chat/completions", `{"messages":[{"role":"user","content":"hello"}]}`, map[string]string{"X-Session-Id": "invalid"}, 17, 1)
	_, _ = GetPreferredChannelByAffinity(c, "model", "default")
	_, ok := getChannelAffinityMeta(c)
	require.False(t, ok)
}

func TestAffinityLateFailureCannotEvictRefreshedChannel(t *testing.T) {
	withIsolatedAffinitySetting(t, operation_setting.ChannelAffinitySetting{Enabled: true, AutoSessionFallbackEnabled: true, SwitchOnSuccess: true})
	request := func() *gin.Context {
		c := newAffinityTestCtx(t, "/v1/responses", "{}", map[string]string{"X-Session-Id": "refresh"}, 11, 1)
		_, _ = GetPreferredChannelByAffinity(c, "test", "default")
		return c
	}
	RecordChannelAffinity(request(), 23)
	stale := request()
	RecordChannelAffinity(request(), 23)
	ReleaseChannelAffinityOnFailure(stale, 23)
	id, ok := GetPreferredChannelByAffinity(request(), "test", "default")
	require.True(t, ok)
	require.Equal(t, 23, id)
}
