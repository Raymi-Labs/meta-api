# Agent Note: 流式请求并发停滞时提前避让

Status: implemented

[按会话绑定与准入校验](../feature/2026-12-29-channel-affinity-reliability-and-coverage.md)继续禁止 Claude 缺失 `metadata.user_id` 后回退到账号 `id`，并补充按令牌隔离的会话请求头与首轮前缀指纹回退。

## Problem

同一渠道和模型上有多条流在等待增量时，已结束的样本可能全是成功。一次 Claude 事件的 22 次超时中，首次失败前已有 19 次请求进入。两条线路的 34 次超时中，32 次命中同一账号级亲和。180 秒超时和结束后统计无法及时保护并发请求。

## Decision

[共用扫描器](../../../../relay/helper/stream_scanner.go)沿用已有有效输出判定。无进展超时大于 30 秒时，实际业务流等待 30 秒才登记，排除事件处理和向下游写入的耗时。有效增量、取消、结束与 Chat 完成标记均清理等待。同一实例、渠道与原始模型累计至少 3 条同时等待的流时，[实时状态](../../../../pkg/route_insight/stream_pressure.go)叠加到有效健康快照。计数下降立即撤销预警。30 秒内两次已确认的未完成流超时会触发 60 秒避让，排除探测、客户端取消和本地写入失败。续写换渠时按实际开流渠道归因。

[有序选路](../../../../service/route_health.go)和[并发准入](../../../../controller/channel_concurrency_relay.go)沿用权限、容量、探测和无替代时的兜底。首次上游调用前改道时清除旧亲和命中的重试标记，保留成功后重新绑定的能力。预警不重放进行中的请求，不增加失败数或账单。管理员从既有渠道接口看到实时原因，历史窗口可以仍为零样本。关闭健康选路或快照过期时不干预正式选择。

[亲和匹配](../../../../service/channel_affinity.go)仅在智能路由生效且模型以 `claude-` 开头时，跳过缺失、空白或无效 `metadata.user_id` 之后的同规则账号 `id` 回退。保留真实会话、其他来源和账号优先规则。

## Existing decisions

[流停滞与亲和释放](../../implemented/feature/2026-12-09-resilient-retry-stream-stall-routing.md)、[健康选路](../../implemented/feature/2026-11-07-ordered-health-routing.md)、[思考签名与亲和](../../implemented/bug-fix/2026-12-18-claude-thinking-signature-affinity-and-heal.md)及[生效状态](../../implemented/bug-fix/2026-12-22-smart-routing-status-and-retry.md)部分重叠。保留既有慢首字、历史样本、400 排除、容量、影子和令牌授权决策。文档、外部可用率、拒答、历史托管路由及提案中的公开错误边界不涉及在途流。没有完全取代的笔记。

## Alternatives considered

- 缩短所有请求的失败时限可迅速得到样本，但会误杀长思考和工具调用。
- 全局停用渠道能阻断流量，却会影响该渠道其他模型并丢掉唯一可用线路。
- 加大重试无法安全重放已开流的业务数据，可能造成重复执行。

## Consequences

在首个失败样本之前即可分流，正在进行的长推理仍保留原时限。长时间静默的正常推理也可能让其他请求改道，缺少会话键时缓存命中率可能下降。实时状态只在实例内生效，最多追踪 16384 个渠道与模型组合，达到上限后新增组合继续走原有统计。各实例仍共享历史健康快照的数据。无需迁移数据库。

## Verification

[虚拟时钟下的 Claude 流](../../../../controller/relay_stream_pressure_test.go)覆盖心跳、29 至 30 秒边界、思考增量、取消和两次超时。[扫描器测试](../../../../relay/helper/stream_stall_test.go)覆盖慢写与完成标记。[选路测试](../../../../controller/relay_group_fallback_test.go)验证普通和并发准入、预选后才停滞、令牌白名单、跨组费用和单次结算。[状态测试](../../../../pkg/route_insight/stream_pressure_test.go)验证无样本展示、跨模型隔离、冷却过期、过期快照及并发清理。[亲和测试](../../../../middleware/affinity_isolation_test.go)验证真实会话及显式规则。管理页的原因标签与生效提示有独立测试。
