package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/samber/hot"
	"github.com/stretchr/testify/require"
)

func TestMultiKeyConcurrentSelectionHonorsWinnerAndSessionTTL(t *testing.T) {
	original := getMultiKeySessionStickyCache()
	t.Cleanup(func() { multiKeySessionStickyCache = original })
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			multiKeySessionStickyCache = cachex.NewHybridCache(cachex.HybridCacheConfig[int]{
				Namespace: cachex.Namespace(multiKeyStickyKeyPrefix), Redis: client,
				RedisEnabled: func() bool { return backend == "redis" }, RedisCodec: cachex.IntCodec{},
				Memory: func() *hot.HotCache[string, int] {
					return hot.NewHotCache[string, int](hot.LRU, 100).WithTTL(time.Hour).Build()
				},
			})
			selection := func() multiKeySelection {
				return newMultiKeySelection(1709, 1, "chat", ChannelKeyAffinity{Scope: "session", TTLSeconds: 7})
			}
			first, second := selection(), selection()
			require.False(t, first.found)
			require.False(t, second.found)
			require.Equal(t, 0, first.commit(0))
			require.Equal(t, 0, second.commit(1), "the first writer wins")
			stale := selection()
			require.True(t, stale.found)
			require.Equal(t, 1, selection().commit(1), "replace unusable key")
			require.Equal(t, 1, stale.commit(0), "late renewal cannot restore a failed key")
			if backend == "redis" {
				key := multiKeySessionStickyCache.FullKey(first.key)
				require.Equal(t, 7*time.Second, server.TTL(key))
				server.FastForward(5 * time.Second)
				require.Equal(t, 1, selection().commit(1))
				require.Equal(t, 7*time.Second, server.TTL(key), "use the configured rule TTL even below the token TTL")
				server.FastForward(8 * time.Second)
				require.False(t, selection().found)
			}
		})
	}
}
