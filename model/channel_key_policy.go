package model

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/samber/hot"
)

const (
	multiKeyCooldownKeyPrefix     = "mk:cooldown"
	multiKeyCooldownFailPrefix    = "mk:cooldown:fails"
	multiKeyPoolNotifiedPrefix    = "mk:pool_exhausted_notified"
	multiKeyStickyKeyPrefix       = "mk:sticky"
	multiKeySessionStickyCapacity = 100_000
	multiKeySessionStickyDefault  = 3600

	// multiKeyCooldownMaxSeconds 指数退避冷却的封顶时长（2 小时）。
	// 连续额度失败：60s → 120s → … → 7200s，避免余额耗尽的死 Key 每分钟
	// 拿真实用户请求当探针。
	multiKeyCooldownMaxSeconds = 7200
	// 失败计数器的滑动窗口取封顶的 2 倍：只要 Key 仍在被探测且持续失败，
	// 计数就不会过期；恢复正常（或长时间无流量）后计数自然消失，下次
	// 失败重新从基础时长起步。
	multiKeyCooldownFailCounterTTL = 2 * multiKeyCooldownMaxSeconds * time.Second

	// 整池耗尽通知的去重窗口：同一渠道 6 小时内最多通知一次；
	// 渠道恢复成功调用后立即清除标记，下次耗尽会再次通知。
	multiKeyPoolNotifiedTTL = 6 * time.Hour
)

func buildMultiKeyCooldownKey(channelId int, keyIndex int) string {
	return fmt.Sprintf("%s:%d:%d", multiKeyCooldownKeyPrefix, channelId, keyIndex)
}

func buildMultiKeyCooldownFailKey(channelId int, keyIndex int) string {
	return fmt.Sprintf("%s:%d:%d", multiKeyCooldownFailPrefix, channelId, keyIndex)
}

func buildMultiKeyStickyKey(tokenId int, channelId int, modelName string) string {
	model := strings.TrimSpace(modelName)
	if model == "" {
		model = "default"
	}
	// 模型名做哈希，避免 Redis key 过长。
	modelHash := common.GenerateHMAC(model)
	return fmt.Sprintf("%s:%d:%d:%s", multiKeyStickyKeyPrefix, tokenId, channelId, modelHash)
}

func IsMultiKeyInCooldown(channelId int, keyIndex int) bool {
	if !common.RedisEnabled || channelId <= 0 || keyIndex < 0 {
		return false
	}
	_, err := common.RedisGet(buildMultiKeyCooldownKey(channelId, keyIndex))
	return err == nil
}

// SetMultiKeyCooldownAtLeast 设置多 Key 冷却，并保证不会缩短已有冷却时间。
// 返回最终剩余冷却秒数。
func SetMultiKeyCooldownAtLeast(channelId int, keyIndex int, reason string, seconds int) (int, error) {
	if !common.RedisEnabled || common.RDB == nil || channelId <= 0 || keyIndex < 0 || seconds <= 0 {
		return 0, nil
	}
	if reason == "" {
		reason = "upstream_rate_limit"
	}
	ttlMs := int64(seconds) * int64(time.Second/time.Millisecond)
	result, err := common.RDB.Eval(context.Background(), `
local current_ttl = redis.call('PTTL', KEYS[1])
local requested_ttl = tonumber(ARGV[2])
if current_ttl < requested_ttl then
    redis.call('PSETEX', KEYS[1], requested_ttl, ARGV[1])
    return requested_ttl
end
return current_ttl
`, []string{buildMultiKeyCooldownKey(channelId, keyIndex)}, reason, ttlMs).Int64()
	if err != nil {
		return 0, err
	}
	return int((result + 999) / 1000), nil
}

func SetMultiKeyCooldown(channelId int, keyIndex int, reason string, seconds int) error {
	if !common.RedisEnabled || channelId <= 0 || keyIndex < 0 {
		return nil
	}
	if seconds <= 0 {
		seconds = common.MultiKeyCooldownSeconds
	}
	if seconds <= 0 {
		return nil
	}
	if reason == "" {
		reason = "quota_related_error"
	}
	return common.RedisSet(
		buildMultiKeyCooldownKey(channelId, keyIndex),
		reason,
		time.Duration(seconds)*time.Second,
	)
}

// SetMultiKeyCooldownWithBackoff 按连续失败次数做指数退避冷却：
// 第 n 次失败的冷却时长 = MultiKeyCooldownSeconds * 2^(n-1)，封顶 multiKeyCooldownMaxSeconds。
// 返回实际应用的冷却秒数（Redis 不可用等跳过场景返回 0）。
func SetMultiKeyCooldownWithBackoff(channelId int, keyIndex int, reason string) (int, error) {
	if !common.RedisEnabled || channelId <= 0 || keyIndex < 0 {
		return 0, nil
	}
	base := common.MultiKeyCooldownSeconds
	if base <= 0 {
		return 0, nil
	}

	// 失败计数 +1，并刷新滑动窗口（事务保证两步原子）。
	ctx := context.Background()
	txn := common.RDB.TxPipeline()
	incrCmd := txn.Incr(ctx, buildMultiKeyCooldownFailKey(channelId, keyIndex))
	txn.Expire(ctx, buildMultiKeyCooldownFailKey(channelId, keyIndex), multiKeyCooldownFailCounterTTL)
	if _, err := txn.Exec(ctx); err != nil {
		// 计数失败时退回基础时长，保证冷却本身不丢。
		return base, SetMultiKeyCooldown(channelId, keyIndex, reason, base)
	}

	fails := incrCmd.Val()
	seconds := base
	for i := int64(1); i < fails && seconds < multiKeyCooldownMaxSeconds; i++ {
		seconds *= 2
	}
	if seconds > multiKeyCooldownMaxSeconds {
		seconds = multiKeyCooldownMaxSeconds
	}
	return seconds, SetMultiKeyCooldown(channelId, keyIndex, reason, seconds)
}

// ResetMultiKeyCooldownBackoff 清除连续失败计数：Key 成功完成一次调用后，
// 下次失败的冷却时长回归基础值，避免历史失败抬高健康 Key 的冷却起点。
func ResetMultiKeyCooldownBackoff(channelId int, keyIndex int) error {
	if !common.RedisEnabled || channelId <= 0 || keyIndex < 0 {
		return nil
	}
	return common.RedisDel(buildMultiKeyCooldownFailKey(channelId, keyIndex))
}

// TryMarkChannelPoolExhaustedNotified 抢占整池耗尽的通知权（SETNX）。
// 返回 true 表示本次抢到、应当发送通知；6 小时窗口内的后续调用返回 false。
func TryMarkChannelPoolExhaustedNotified(channelId int) bool {
	if !common.RedisEnabled || channelId <= 0 {
		return false
	}
	ok, err := common.RDB.SetNX(
		context.Background(),
		fmt.Sprintf("%s:%d", multiKeyPoolNotifiedPrefix, channelId),
		"1",
		multiKeyPoolNotifiedTTL,
	).Result()
	return err == nil && ok
}

// ClearChannelPoolExhaustedNotified 渠道恢复成功调用后清除通知标记，
// 使下一次整池耗尽能再次触发通知。
func ClearChannelPoolExhaustedNotified(channelId int) error {
	if !common.RedisEnabled || channelId <= 0 {
		return nil
	}
	return common.RedisDel(fmt.Sprintf("%s:%d", multiKeyPoolNotifiedPrefix, channelId))
}

func ClearMultiKeyCooldown(channelId int, keyIndex int) error {
	if !common.RedisEnabled || channelId <= 0 || keyIndex < 0 {
		return nil
	}
	// 手动解除冷却同时清掉失败计数，让下次失败从基础时长重新起步。
	_ = ResetMultiKeyCooldownBackoff(channelId, keyIndex)
	return common.RedisDel(buildMultiKeyCooldownKey(channelId, keyIndex))
}

func ClearAllMultiKeyCooldown(channelId int, keyCount int) error {
	if !common.RedisEnabled || channelId <= 0 || keyCount <= 0 {
		return nil
	}
	for i := 0; i < keyCount; i++ {
		if err := ClearMultiKeyCooldown(channelId, i); err != nil {
			return err
		}
	}
	return nil
}

var (
	multiKeySessionStickyOnce  sync.Once
	multiKeySessionStickyCache *cachex.HybridCache[int]
)

func getMultiKeySessionStickyCache() *cachex.HybridCache[int] {
	multiKeySessionStickyOnce.Do(func() {
		multiKeySessionStickyCache = cachex.NewHybridCache[int](cachex.HybridCacheConfig[int]{
			Namespace: cachex.Namespace(multiKeyStickyKeyPrefix),
			Redis:     common.RDB,
			RedisEnabled: func() bool {
				return common.RedisEnabled && common.RDB != nil
			},
			RedisCodec: cachex.IntCodec{},
			Memory: func() *hot.HotCache[string, int] {
				return hot.NewHotCache[string, int](hot.LRU, multiKeySessionStickyCapacity).
					WithTTL(multiKeySessionStickyDefault * time.Second).
					WithJanitor().
					Build()
			},
		})
	})
	return multiKeySessionStickyCache
}

func buildMultiKeySessionStickyKey(channelId int, scope string) string {
	scope = strings.TrimSpace(scope)
	if channelId <= 0 || scope == "" {
		return ""
	}
	return fmt.Sprintf("session:%d:%s", channelId, common.GenerateHMAC(scope))
}

type multiKeySelection struct {
	key   string
	ttl   time.Duration
	index int
	found bool
}

func newMultiKeySelection(channelID, tokenID int, modelName string, affinity ChannelKeyAffinity) multiKeySelection {
	var s multiKeySelection
	switch {
	case affinity.Scope != "":
		s.key = buildMultiKeySessionStickyKey(channelID, affinity.Scope)
		s.ttl = time.Duration(affinity.TTLSeconds) * time.Second
		if s.ttl <= 0 {
			s.ttl = multiKeySessionStickyDefault * time.Second
		}
	case common.QuotaStabilityEnabled && tokenID > 0 && channelID > 0 && common.MultiKeyStickySeconds > 0:
		s.key = buildMultiKeyStickyKey(tokenID, channelID, modelName)
		s.ttl = time.Duration(common.MultiKeyStickySeconds) * time.Second
	default:
		return s
	}
	s.index, s.found, _ = getMultiKeySessionStickyCache().Get(s.key)
	return s
}

func (s multiKeySelection) commit(selected int) int {
	if s.key == "" {
		return selected
	}
	cache := getMultiKeySessionStickyCache()
	var saved bool
	var err error
	if s.found {
		saved, err = cachex.SetIfAbsentOrEqualWithTTL(cache, s.key, s.index, selected, s.ttl)
	} else {
		saved, err = cache.SetNXWithTTL(s.key, selected, s.ttl)
	}
	if !saved && err == nil {
		if winner, ok, err := cache.Get(s.key); err == nil && ok {
			return winner
		}
	}
	return selected
}

func GetMultiKeyStickyIndex(tokenId int, channelId int, modelName string) (int, bool) {
	if tokenId <= 0 || channelId <= 0 {
		return 0, false
	}
	idx, found, err := getMultiKeySessionStickyCache().Get(buildMultiKeyStickyKey(tokenId, channelId, modelName))
	return idx, err == nil && found && idx >= 0
}

func SetMultiKeyStickyIndex(tokenId int, channelId int, modelName string, keyIndex int, seconds int) error {
	if tokenId <= 0 || channelId <= 0 || keyIndex < 0 {
		return nil
	}
	if seconds <= 0 {
		seconds = common.MultiKeyStickySeconds
	}
	if seconds <= 0 {
		return nil
	}
	return getMultiKeySessionStickyCache().SetWithTTL(buildMultiKeyStickyKey(tokenId, channelId, modelName), keyIndex, time.Duration(seconds)*time.Second)
}
