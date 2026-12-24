# Agent Note: 代理源软避让与流停滞的会话级恢复

Status: implemented

[并发流停滞避让](../bug-fix/2026-12-23-live-stream-route-pressure.md)复用有效输出规则提前保护新请求，保留原流的超时与重放边界。

## Problem

多个渠道可以指向同一代理地址。上游网关故障后沿用普通抽样容易立即再遇同一故障，直接跨分组又可能提高客户费用。上游持续回送心跳时，行级超时与 HTTP 200 均无法区分等待和完成，故障渠道还可能重新绑定到同一会话。

## Decision

上游结构化超时也参与组内异源优先，非流式对话换渠共用请求时限。详见[非流式对话重试](../bug-fix/2026-12-23-nonstream-retry-budget.md)。

- `RetryParam` 分开保存已失败的渠道 ID 和本次请求遇到网关故障的代理地址。当前授权组先按其他代理地址查询，再按原规则选优先级和权重。仅当查询成功且没有候选时，立即在原组复查所有合格渠道。随机选择和并发准入共用这条顺序。空地址使用提供商默认设置，独立于显式配置的共享代理。413 继续使用原有硬排除。
- 真实响应头超时和开流前的上游 HTTP 504 共用对话重放门槛。已写业务数据、取消、固定渠道、透传、参数覆写、提供商会话状态及服务端工具均阻止重放。Chat 转 Responses 时，当前上游尝试携带的 `previous_response_id` 也属于会话状态。预算按 `use_channel` 的真实渠道尝试累计至 `RetryTimes+1`。上游 HTTP 504 仅走此受控安全换渠通道；`status_code_mapping` 改写后的状态或 overload 文案不进入无约束通用重试。
- Claude、Chat 和 Responses 的共用扫描器在开始读流时采样阈值，按[首次输出与后续间隔](../bug-fix/2026-12-24-stream-first-output.md)分别计时。首次有效输出等待上限为 600 秒，后续默认 180 秒。后续间隔有效值为 0 或 30–600 秒，0 关闭两段有效输出检测。空行、注释、角色、心跳、累计状态快照与仅含工具索引的帧均不续期。使用原上下文取消、关闭上游正文并等待 reader 退出。已有 EOF 收尾与行级空闲策略继续各自工作。
- 未完成的流超时记录 `StreamEndReasonTimeout` 和不可重试的 504。OpenAI Chat Completions 已收到 `finish_reason` 的流视为协议完成；即使之后等待 `[DONE]` 时触发无进展或 `STREAMING_TIMEOUT` 行级空闲计时，仍走成功结算路径。错误发生在已提交的 HTTP 200 中时写出协议错误。Responses 聚合和两种桥接均在生成正常收尾之前检查超时。未完成停滞终止自动续写，已知用量进入管理员 `unbilled_usage`，控制器退回预扣。智能路由将这类超时计入既有渠道与模型的 `service_failure` 样本。
- auto 组按序执行单组查询时，查询报错直接返回，不当作空候选跨到下一组；并发候选路径保持相同错误边界。
- 会话查找、记录、释放都使用同一个完整命名空间键。内存写入与比较删除互斥，Redis 以单个 Lua 操作比较并删除。迟到的失败只能删除仍指向该渠道的绑定。分发中间件和写缓存入口均检查最终请求结果。换渠成功后记录实际使用渠道，客户端断开、本地写失败和执行前容量拒绝保留原绑定。
- 已产生的 `type=2` 消费行若以 `client_gone` 结束，并安装了传输观测器，则在 `other.admin_info.cancellation` 保存冻结的阶段与下游交付计数。普通用户日志查询继续剥离整个 `admin_info`。

## Existing notes audit

[响应头重放](../bug-fix/2026-11-15-header-timeout-failover.md)与[健康证据和预算](../bug-fix/2026-11-20-routing-health-recovery.md)部分重叠，保留交付证明和尝试上限。[有序选路](2026-11-07-ordered-health-routing.md)继续持有分组、健康、权限和权重契约。[流式保活](../bug-fix/2026-11-18-stream-wait-continuity.md)、[Claude 终态](../bug-fix/2026-10-31-claude-stream-terminal.md)与[取消诊断](2026-11-09-cancellation-diagnostics.md)分别持有保活、业务终态和观测数据定义。既有首个心跳宽限、亲和优先级偏移及流式响应头配置属于相邻决定。本次没有完全取代的笔记或失效提案。

## Alternatives considered

- 按代理源硬排除能最快绕开故障代理，但同一首选组可能只有经该代理提供的不同账号，直接跳到备用组会改变计费。采用组内两阶段查找。
- 将 504 加入通用重试范围可以覆盖更多接口，有状态请求与已交付部分正文的请求却可能被执行两次。保留独立的交付检查与实际尝试预算。
- 缩短行级超时仍允许无限心跳。按全渠道清除亲和则会赶走其他会话。分别采用内容增量计时与单会话条件删除。

## Verification

`TestGatewayRetryOriginStaysInAuthorizedGroup` 在 SQLite 查询与内存缓存下分别验证固定组、auto、首选组和模型分组的候选与抽样。它包含低优先级异源、白名单限制、同组回退及数据库错误。`TestAffinityReleaseRoundTrip` 在内存和 miniredis 上覆盖同会话读写删、并发替换及不同会话隔离。

`TestStreamStallProgressAndCleanup` 与各协议的 `TestStreamStall*` 通过管道和测试时钟验证有效增量续期、未完成流停滞失败，以及 Chat 已有完成标记时无进展和行级空闲超时仍成功结算。实际 HTTP 中继回归在 `http504_rebind` 验证换渠成功并且只结算一次，在 `stream_stall_refund` 验证 HTTP 200 流内错误、一次上游请求、两端额度实际恢复及分发中间件结束后的亲和未命中；Chat 完成终态回归验证停滞与行级空闲超时后仍生成消费日志并扣除用量。`TestConsumeLogClientGoneFrozenDelivery` 检查消费日志落盘和普通用户读取。`TestStreamStallOptionRoundTrip` 从现有设置写入并读回路由报告，覆盖关闭、小数拒绝与上下限。

## Consequences

只有同源候选时，换源偏好最多增加一次同组查询。停滞阈值也约束长时间没有可见增量的合法推理和工具调用，Root 可以据此调整阈值或关闭该项。变更沿用现有 options、日志和健康统计表。SQLite、内存及 Redis 模拟器覆盖逻辑回归，线上故障率、延迟与费用效果需在受保护部署后按同一窗口观察。
