# Agent Note: 渠道亲和按会话绑定并校验实际准入结果

Status: implemented

[Responses 出站缓存键补全](../bug-fix/2026-12-31-responses-prompt-cache-key.md)复用会话识别工具，按独立的精确范围开关生效。此处的亲和规则仅决定网关内部选路。

[系统前缀缓存亲和、Claude 思考签名自愈开关与 Messages 错误契约](2026-12-31-gateway-cache-affinity-signature-switch-and-claude-errors.md)在此基础上扩展 `prompt_prefix` 指纹：在显式会话标识与 Gemini `cachedContent` 之后，优先对 ≥ 2048 字节的共享系统前缀（`syspfx:`，按 `cache_control` 排除尾块）及显式前置用户缓存块（`upfx:`）生成亲和键，其余仍回落至首条用户消息。

## Problem

用户反馈续聊仍会换渠道。分发按令牌的原始分组查找绑定，计费却可能在并发准入前将分组解析为备用组。两次查找用的键不同。首轮长请求结束前没有正式绑定，即使临时记录渠道号，同渠道的其他请求成功后也可能被先发请求的迟到失败误删。

仅记录渠道还漏了两种情况。多 Key 渠道可能在续聊时换上游账号。不同令牌也可能提交相同的会话头或缓存键。需要在已有分发、准入和日志入口解决这些问题，同时保留线上已保存的规则。

## Decision

- [分发](../../../../middleware/distributor.go)和[并发准入](../../../../controller/channel_concurrency_relay.go)按原始路由组查绑定，检查令牌、客户端、模型、能力、健康和排除名单。明确指定渠道时跳过亲和选路。自动组和首选组回退按实际组结算，保留普通重试的起始位置。RPM 恢复时间超过等待预算时直接降级。
- [健康选路](../../../../service/route_health.go)只在授权范围内有可用替代时避开故障绑定。所有渠道都失败时保留会话。仅首字慢的渠道仍可承接从故障渠道转出的会话，保留恢复探测。能力检查使用独立上下文，避免给实际请求留下探测错误。
- [会话识别](../../../../service/channel_affinity_prefix.go)和[亲和缓存](../../../../service/channel_affinity.go)优先使用已知的 Responses 响应归属，其次按配置提取显式标识。对话接口默认再查常见会话头、请求字段和首条用户消息指纹。会话头及内置会话字段按令牌隔离，无令牌时按用户隔离。显式值被正则拒绝后不通过自动回退重新采纳。指纹忽略动态环境块，不阻止失败重试。
- 首轮在容量扣减前通过[混合缓存](../../../../pkg/cachex/hybrid_cache.go)竞争临时绑定，期限取规则有效期与 120 秒的较小值。竞争失败后重新验证胜出的渠道。[实际尝试](../../../../controller/relay.go)成功才确认绑定。每次写入有独立版本，失败只删除本次可释放的版本。关闭成功切换时，只补空或续期原绑定。
- [多 Key 选择](../../../../model/channel.go)按会话续期并检查停用、待停用、冷却和本次失败的 Key。成功的 Responses 请求记录实际渠道与 Key 序号，后续回退生成的新响应单独绑定。旧响应不随回退改写。
- 管理员在[模型设置](../../../../web/src/components/settings/ModelSetting.jsx)下的[渠道亲和](../../../../web/src/pages/Setting/Operation/SettingsChannelAffinity.jsx)管理自动回退、规则和缓存。[路由决策](../../../../web/src/components/table/usage-logs/routeDecision.jsx)从管理员日志区分实际命中与未命中原因。常见鉴权头和 Cookie 禁止作为来源，诊断不返回会话头原值。

## Existing notes audit

延续[亲和失败后的优先级回退](../bug-fix/2026-10-31-affinity-priority-fallback.md)和[有序健康选路](2026-11-07-ordered-health-routing.md)的重试预算与分组顺序。保留[签名自愈](../bug-fix/2026-12-18-claude-thinking-signature-affinity-and-heal.md)的跨模型隔离、临时能力不符时禁止覆盖，以及[流式停滞避让](../bug-fix/2026-12-23-live-stream-route-pressure.md)中 Claude 缺少会话标识时跳过账号回退的约束。

## Alternatives considered

- 只更新模板无法覆盖已持久化的规则。保留管理员配置，并为缺少显式会话键的对话增加可关闭的自动识别。
- 恢复按账号统一绑定会让同一账号下的并发对话集中在一条线路。采用会话标识，最后才使用有长度限制的首轮指纹。
- 只按渠道号比较后删除无法区分同渠道的新旧写入。给绑定增加版本，复用 Redis 原子操作和进程内写锁，无需为长流式请求持锁。

## Consequences

无需数据库迁移。新缓存使用 v2 命名空间，旧键自然过期，首次请求会重新建立绑定。关闭自动回退也会关闭 Responses 链识别，显式配置的 header 和 prompt_prefix 仍有效。无 Redis 时只有进程内共享。同一令牌下开场内容相同的对话仍可能共用指纹，客户端应优先提供独立会话标识。Key 序号依赖渠道内的排列顺序。

## Verification

- [服务回归](../../../../service/channel_affinity_review_test.go)覆盖跨令牌隔离、显式值校验、非对话请求、迟到失败和旧响应归属。[缓存测试](../../../../service/channel_affinity_enhanced_test.go)与[多 Key 测试](../../../../model/channel_key_affinity_test.go)分别验证内存及 Redis 模拟服务上的条件写入和续期。
- [分发测试](../../../../middleware/affinity_isolation_test.go)覆盖全组故障、仅首字慢的替代线路、停用和额度失败。[中转测试](../../../../controller/channel_concurrency_affinity_test.go)以本地上游检验分组、指定渠道、RPM、响应链日志和首轮并发。混合健康状态用例修复前 30 次中失败 19 次，修复后连续 50 次通过。
- [前端测试](../../../../web/scripts/channel-affinity-ui.test.mjs)核对模板来源和日志展示。验证未连接生产数据库或真实上游。
