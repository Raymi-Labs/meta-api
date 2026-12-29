package service

import (
	"errors"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/pkg/cachex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/samber/hot"
	"github.com/stretchr/testify/require"
)

func TestAffinityReleaseRoundTrip(t *testing.T) {
	setting := operation_setting.GetChannelAffinitySetting()
	old := *setting
	setting.Enabled = true
	setting.SwitchOnSuccess = true
	setting.Rules = []operation_setting.ChannelAffinityRule{{Name: "affinity-test", ModelRegex: []string{"^model$"}, KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "context_string", Key: "session"}}, IncludeRuleName: true, TTLSeconds: 10}}
	t.Cleanup(func() { *setting = old })
	// Establish the normal singleton once, then use isolated backends for this test.
	original := getChannelAffinityCache()
	t.Cleanup(func() { channelAffinityCache = original })
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	ctx := func(session string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
		c.Set("session", session)
		return c
	}
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			channelAffinityCache = cachex.NewHybridCache(cachex.HybridCacheConfig[affinityBinding]{Namespace: cachex.Namespace(channelAffinityCacheNamespace), Redis: client, RedisEnabled: func() bool { return backend == "redis" }, RedisCodec: affinityBindingCodec{}, Memory: func() *hot.HotCache[string, affinityBinding] {
				return hot.NewHotCache[string, affinityBinding](hot.LRU, 100).WithTTL(time.Hour).Build()
			}})
			get := func(c *gin.Context) int { id, _ := GetPreferredChannelByAffinity(c, "model", "default"); return id }
			one, two := ctx("one"), ctx("two")
			require.Zero(t, get(one))
			require.Zero(t, get(two))
			RecordChannelAffinity(one, 7)
			RecordChannelAffinity(two, 7)
			require.Equal(t, 7, get(ctx("one")))
			require.Equal(t, 7, get(ctx("two")))
			if backend == "redis" {
				require.ElementsMatch(t, []string{channelAffinityCacheNamespace + ":affinity-test:one", channelAffinityCacheNamespace + ":affinity-test:two"}, server.Keys())
			}
			// Previously a suffix already starting with the namespace read a different
			// physical key than the one recorded by SetWithTTL.
			setting.Rules[0].IncludeRuleName = false
			namespaced := ctx(channelAffinityCacheNamespace + ":opaque")
			require.Zero(t, get(namespaced))
			RecordChannelAffinity(namespaced, 12)
			require.Equal(t, 12, get(namespaced))
			ReleaseChannelAffinityOnFailure(namespaced, 12)
			require.Zero(t, get(namespaced))
			setting.Rules[0].IncludeRuleName = true
			ReleaseChannelAffinityOnFailure(one, 8)
			require.Equal(t, 7, get(ctx("one")))
			ReleaseChannelAffinityOnFailure(one, 7)
			require.Zero(t, get(ctx("one")))
			require.Equal(t, 7, get(ctx("two")))
			one.Writer.WriteHeaderNow()
			one.Set(RequestOutcomeKey, false)
			RecordChannelAffinity(one, 7)
			require.Zero(t, get(ctx("one")), "HTTP 200 in-stream error")
			one.Set(RequestOutcomeKey, true)
			one.Set("channel_id", 9)
			RecordChannelAffinity(one, 7)
			require.Equal(t, 9, get(ctx("one")), "retry bound actual channel")
			for range 10 {
				one.Set("channel_id", 7)
				RecordChannelAffinity(one, 7)
				other := ctx("one")
				require.Equal(t, 7, get(other))
				other.Set("channel_id", 9)
				var group sync.WaitGroup
				group.Go(func() { ReleaseChannelAffinityOnFailure(one, 7) })
				group.Go(func() { RecordChannelAffinity(other, 9) })
				group.Wait()
				require.Equal(t, 9, get(ctx("one")))
			}
		})
	}
}

func TestAffinityReleaseFailureSources(t *testing.T) {
	badGateway := types.NewOpenAIError(errors.New("provider"), types.ErrorCodeBadResponseStatusCode, 502)
	internal := types.NewErrorWithStatusCode(errors.New("local"), types.ErrorCodeGetChannelFailed, 503)
	for _, c := range []struct {
		name      string
		reason    relaycommon.StreamEndReason
		err       *types.NewAPIError
		completed bool
		release   bool
	}{
		{name: "gateway", err: badGateway, release: true},
		{name: "local", err: internal},
		{name: "cancel", reason: relaycommon.StreamEndReasonClientGone, err: badGateway},
		{name: "write", reason: relaycommon.StreamEndReasonPingFail, err: badGateway},
		{name: "read interrupted", reason: relaycommon.StreamEndReasonScannerErr, release: true},
		{name: "scanner stopped after completion", reason: relaycommon.StreamEndReasonScannerErr, completed: true},
		{name: "ordinary EOF", reason: relaycommon.StreamEndReasonEOF},
		{name: "aggregate interrupted", reason: relaycommon.StreamEndReasonEOF, err: types.NewOpenAIError(errors.New("missing completion"), types.ErrorCodeBadResponse, 500), release: true},
		{name: "timeout", reason: relaycommon.StreamEndReasonTimeout, release: true},
		{name: "timeout after completion", reason: relaycommon.StreamEndReasonTimeout, completed: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{}
			if c.reason != "" {
				info.StreamStatus = relaycommon.NewStreamStatus()
				info.StreamStatus.SetEndReason(c.reason, nil)
				if c.completed {
					info.StreamStatus.MarkOutcome(relaycommon.ResponseOutcomeCompleted)
				}
			}
			require.Equal(t, c.release, ShouldReleaseChannelAffinityOnFailure(info, c.err))
		})
	}
}
