# Agent Note: Claude 模型拒答与流式处理开销

Status: implemented

## Problem

Claude 的 stop_reason=refusal 是模型回答的一种结束方式。通用故障重试次数也控制拒答换渠，既重复占用渠道额度，又在每次普通请求前预查备用渠道。流式停滞检测和实际转发还会分别解析同一帧。

## Decision

- [拒答预授权](../../../../controller/relay_claude_refusal_retry.go)在兼容开关关闭时直接返回 false。Messages、Chat 经 Claude 或 Bedrock 处理时，保留模型明确拒答的协议结果、最终计费和管理员诊断，省去拒答专用的候选查询和前缀暂存。`CLAUDE_REFUSAL_RETRY_ENABLED` 在启动时读取。为省去正常流的探测开销，v1.60.8 至 v1.61.0 默认关闭此项。v1.61.1 起的[默认开启决定](../feature/2026-12-23-claude-refusal-retry-default.md)保留显式关闭路径。[控制器](../../../../controller/relay.go)在整个请求中最多因拒答换渠三次，重置选路索引也不能清零拒答计数。通用重试次数、可重放和交付检查继续生效。
- [Claude 流处理](../../../../relay/channel/claude/relay-claude.go)在扫描器的停滞检测和消费回调之间只传递当前帧。两者在同一协程顺序运行。停滞检测关闭时由消费方解码。每个事件独占解析结果，暂存的回调也不能观察到其他帧。原生 Messages 使用原始数据拼接单个事件，检查写入长度和刷新结果后才确认交付。
- [内存选路](../../../../model/channel_cache.go)在发布新渠道前创建设置快照，原文一致才复用。每次读取都[复制可变字段](../../../../dto/channel_settings.go)，包括嵌套映射。原文变化、为空、无效或没有快照时保留既有读路径。DB 直查、运行时限额、权限和候选顺序不变。

## Related decisions

[同模型拒答换渠](../../implemented/feature/2026-11-22-claude-refusal-channel-retry.md)保留安全条件和尝试诊断，次数由本篇限定。[停滞判定](../../implemented/feature/2026-12-09-resilient-retry-stream-stall-routing.md)、[实时路由](../../implemented/bug-fix/2026-12-23-live-stream-route-pressure.md)与[首事件错误](../../implemented/bug-fix/2026-12-23-claude-initial-signature-rejection.md)各自管理进度、压力与可重放时机。[服务档位](../../implemented/feature/2026-11-08-paid-service-tiers.md)及[增量缓存](../../implemented/bug-fix/2026-11-15-claude-cache-default.md)只依赖既有设置值。历史令牌备选模型、其他服务商验收及备份策略均不涉及本次选择。

## Alternatives considered

降低全局重试次数也会减少真正的故障恢复机会。仅把拒答上限设为一次仍让普通请求提前查询候选并暂存首帧。关闭停滞计时器虽能减少一次解析，却会丢失上游只有心跳时的保护。

## Verification

- [中继测试](../../../../controller/relay_claude_refusal_retry_test.go)用五个可用渠道和五次全局重试验证显式关闭时请求一次、开启时最多尝试四个不同渠道，检查流式和非流式的最终响应、拒答诊断及唯一消费记录。覆盖指定渠道、全局预算不足、候选耗尽及第三次换渠成功。
- [流测试](../../../../relay/channel/claude/stream_stall_test.go)覆盖计时开关、暂存、签名、异常 JSON、结束帧和用量。[写入测试](../../../../relay/helper/stream_delivery_test.go)验证未知字段和 CR 转义。[渠道测试](../../../../model/channel_cache_test.go)检查并发读取、原文修改和刷新前后隔离。
- 本地对照 v1.60.7，单核、每组 2 秒、三组中位数。原生 Messages [256 个文本增量](../../../../relay/channel/claude/stream_benchmark_test.go)耗时从 1.343 ms 降至 0.861 ms，分配从 13,974 次降至 5,350 次。另用 SQLite 初始化九条同优先级渠道，关闭外部 Redis，测内存预选、候选排序、容量申请及释放，耗时从 77.2 µs 降至 29.8 µs。前者含模拟写入，后者不含真实上游和网络耗时。

## Consequences

关闭兼容开关时原生流开始帧可以更早交付，交付后不能再重放。开启兼容模式可在前两个备用渠道均拒答时继续尝试第三个，可能增加上游调用和等待时间。关闭后调用方可能收到更多明确拒答。设置快照增加每个已缓存渠道的常驻内存，新增可变配置字段时需同步复制逻辑。基准反映局部耗时，生产整机负载与持续吞吐量需要单独测量。
