# Agent Note: 保留活跃会话的渠道绑定并处理 Claude 中转签名拒绝

Status: implemented

[并发流停滞避让](../bug-fix/2026-12-23-live-stream-route-pressure.md)收窄 Claude 缺少会话键时的账号回退，保留真实会话及显式账号优先规则。

[按会话绑定与准入校验](../feature/2026-12-29-channel-affinity-reliability-and-coverage.md)在保留本篇慢首字不驱逐亲和、跨模型二级键隔离、请求级抑制与签名自愈边界的基础上，补齐全组不健康保底、并发分组键一致、多 Key 会话粘性及可开关会话回退。

[回答前的中转和流内拒绝](2026-12-23-claude-initial-signature-rejection.md)扩展第 3 项的入口条件。原有出站历史核验、非空助手内容检查、同请求一次补救和亲和规则继续生效。

[系统前缀缓存亲和、Claude 思考签名自愈开关与 Messages 错误契约](../feature/2026-12-31-gateway-cache-affinity-signature-switch-and-claude-errors.md)在第 3 项入口增加全局 `claude.thinking_signature_heal_enabled`（默认开启）与单渠道三态 `claude_thinking_signature_heal_mode` 覆盖，并保留透传模式下始终禁用的边界。

## Problem

同一 Claude 分组里的渠道可能无法验证彼此签发的思考块。一次切换就可能导致后续多轮对话重复收到签名无效错误。排查发现三个相关问题。

1. 即使渠道持续成功，长上下文请求的首字延迟也可能让渠道被标记为 `slow_ttft`。原来的亲和校验会让活跃会话换到其他渠道。随着样本进入或退出 15 分钟窗口，切换可能反复发生。
2. 亲和规则可以让多个模型共享会话键。开启 `switch_on_success` 后，主渠道不支持的辅助模型一旦在其他渠道成功，就会改写主会话的绑定。仅本次请求所需的输入能力或服务档位也会触发同样的问题。
3. 相同的签名拒绝经中转包装后，原有处理器无法识别脱敏路径、请求号、绑定提示或中转错误类型。即使网关只发过 Claude 保活心跳，旧逻辑也会因响应头已提交而跳过补救。

## Existing capabilities and impact

已核对当前代码入口与活跃笔记：
- 健康分档与首字过慢：[service/route_health.go](../../../../service/route_health.go)、[pkg/route_insight/slow_ttft.go](../../../../pkg/route_insight/slow_ttft.go)、[middleware/distributor.go](../../../../middleware/distributor.go)。关联笔记：[首字过慢纳入健康](../../implemented/feature/2026-11-07-slow-ttft-health.md)、[有序健康选路](../../implemented/feature/2026-11-07-ordered-health-routing.md)（部分重叠：保留新会话选路、整组跳过、探测与影子决策规则，仅收窄 `RouteHealthAvoids` 不因 `slow_ttft` 驱逐已建立亲和）。
- 渠道亲和绑定与释放：[service/channel_affinity.go](../../../../service/channel_affinity.go)、[middleware/distributor.go](../../../../middleware/distributor.go)、[controller/channel_concurrency_relay.go](../../../../controller/channel_concurrency_relay.go)。关联笔记：[亲和失败后的优先级回退](../../implemented/bug-fix/2026-10-31-affinity-priority-fallback.md)（正交，保持原偏移和清理语义）。
- 思考签名自愈、错误归类与保活证据：[service/claude_thinking_signature_compatibility.go](../../../../service/claude_thinking_signature_compatibility.go)、[relay/claude_thinking_signature_heal.go](../../../../relay/claude_thinking_signature_heal.go)、[relay/claude_signature_status.go](../../../../relay/claude_signature_status.go)、[relay/helper/stream_keepalive.go](../../../../relay/helper/stream_keepalive.go)、[service/request_failure_log.go](../../../../service/request_failure_log.go)。关联笔记：
  - [历史 thinking 签名拒绝的错误归类](../../implemented/bug-fix/2026-12-08-thinking-signature-status.md)（部分重叠：保留原 400 错误归类与状态码映射边界，仅在 `rejectedThinkingBlock` 补充可选 Anthropic `block_binding` 提示句；本篇另立决定扩展 `tryHealClaudeInvalidThinkingSignature` 的匹配、信封与纯保活条件，不改写旧篇原决定）。
  - [保留 Claude 消息历史中的空思考块](../../implemented/bug-fix/2026-11-24-claude-thinking-history-integrity.md)（部分重叠：首次出站仍完整保留历史空思考块与签名，仅在显式无效签名 400 后执行单次剥块自愈）。
  - [DeepSeek 明确拒绝后的纯保活补救](../../implemented/bug-fix/2026-10-25-deepseek-heartbeat-adjustment.md)（复用同一套 `CanAdjustClaudeRequestBeforeOutput` 纯保活正向证据与 `after_keepalive` / `adjustment_header_not_delivered` 管理员诊断约定）。

## Decision

1. **`slow_ttft` 不驱逐已建立亲和，同时保留新会话避让**：
   - [pkg/route_insight/slow_ttft.go](../../../../pkg/route_insight/slow_ttft.go) 导出 `ReasonSlowTTFT = "slow_ttft"`。
   - [service/route_health.go](../../../../service/route_health.go) 的 `RouteHealthAvoids` 仅在 `health.Status == routeinsight.StatusUnhealthy && health.Reason != routeinsight.ReasonSlowTTFT` 时返回 `true`。
   - 新会话选路使用的 `routeHealthAvoidSet` 不变，继续把 `slow_ttft` 渠道排在健康渠道之后。

2. **跨模型与单次能力不匹配不覆写主会话亲和**：
   - [middleware/distributor.go](../../../../middleware/distributor.go) 的 `validateAffinityChannel` 显式区分四类结果：`affinityCandidateUsable`、`affinityCandidateUnusable`、`affinityCandidateModelMismatch`、`affinityCandidateRequestMismatch`。校验顺序为：渠道级可用性（排除列表、`Status == ChannelStatusEnabled`、令牌/客户端白名单、渠道级预禁用）→ 授权分组模型启用检查（未启用则归为 `affinityCandidateModelMismatch`，避免陈旧的辅助模型熔断/健康状态误覆写主会话键）→ 单模型熔断与路由健康检查（失败归为 `affinityCandidateUnusable`）→ 单次请求约束（`codex-auto-review`、输入能力、服务档位，不满足归为 `affinityCandidateRequestMismatch`）。
   - 命中 `affinityCandidateModelMismatch` 时，调用 [service/channel_affinity.go](../../../../service/channel_affinity.go) 的 `SwitchChannelAffinityToModelScope` 将本次请求的亲和上下文切换到同规则前缀下的二级模型键（`<baseKey>:model:<modelName>`），并复用同一 `validateAffinityChannel` 校验二级命中；成功写入与失败释放均作用于该二级键，保留主会话键不被覆写，且规则统计与按规则前缀清理继续覆盖主键和二级键。
   - 命中 `affinityCandidateRequestMismatch` 时，调用 `SuppressChannelAffinityRecord` 禁止本次请求覆写或释放既有健康亲和绑定。
   - 命中 `affinityCandidateUnusable`（渠道停用、熔断、失败类不健康、无权或已排除）时，保持原有故障转移与覆写语义。

3. **补齐中转渠道的 Claude 思考签名自愈与纯保活兼容**：
   - [service/claude_thinking_signature_compatibility.go](../../../../service/claude_thinking_signature_compatibility.go) 新增 `ParseClaudeInvalidThinkingSignature`（最大 512 字节），支持 `messages.<idx>` 与脱敏 `***.***`、可选的 Anthropic `block_binding` 提示句、以及 0–2 个 `(request id: ...)` 尾缀，继续拒绝任意前缀/尾缀与非目标错误；`IsClaudeInvalidThinkingSignature` 委托给同一解析器。[relay/claude_signature_status.go](../../../../relay/claude_signature_status.go) 同步兼容可选的 Anthropic `block_binding` 提示句，保留原有严格错误归类边界。
   - [签名重试](../../../../relay/claude_thinking_signature_heal.go) 只处理非透传 Anthropic 渠道的明确 HTTP 400，校验错误类型和可选错误码。出站请求中对应位置必须存在带非空字符串签名的 assistant 思考块。明确索引只接受原位置或合并连续用户消息后的位置。仅当消息索引脱敏时才跨轮查找，但内容索引仍须匹配。首次请求和客户端原始历史保持不变。
   - `stripThinkingSignatures` 遇到剥离后任一 `assistant` 消息 `content` 将变为空数组时返回 `errStripThinkingLeavesEmptyContent` 并保留原始 400（同时修正 `sjson.DeleteBytes` 错误透传）。
   - 原生 `types.RelayFormatClaude` 路径使用 `helper.CanAdjustClaudeRequestBeforeOutput(c)`，在仅发送过标准 Claude `event: ping` 保活帧时仍允许单次自愈，并在管理员 `request_failure_attempts` 中记录 `after_keepalive` 与 `adjustment_header_not_delivered`，未提交响应头时继续返回 `X-Request-Adjusted: claude_thinking_signature_stripped`。

## Alternatives considered

- **直接关闭 `slow_ttft` 或全局调高阈值** — 实现最省事且能立即止住当前振荡，但会让所有新会话也失去避让高延迟渠道的能力；在 `RouteHealthAvoids` 区分原因即可同时保住新会话避让与活跃会话粘性。
- **把 `modelName` 拼进全部亲和主键** — 能彻底按模型隔离，但会改变既有缓存键结构、破坏全模型渠道上同会话共享同一粘性槽位的预期及既有统计口径；仅在健康亲和渠道未启用目标模型时切换到同前缀二级模型键，对单渠道全模型会话零行为变化，同时在辅助模型或管理员下线某模型后仍能为该模型建立独立粘性。
- **跨模型不匹配时仅跳过写入（不建二级模型键）** — 更简单且不增缓存项，但辅助模型（如高频 `haiku` 摘要）每次都会随机散落到不同渠道且失去粘性；二级模型键在既有 LRU 上限与 TTL 内补齐了该模型的独立粘性。
- **只修选路与亲和，不扩大中转渠道签名自愈** — 能消除大部分网关内切渠触发的报错，但对渠道真故障切换、亲和 TTL 过期或客户端多源切流场景仍直接向用户抛 400；在保留签名块核验与非空 `content` 保护的前提下补齐中转信封与纯保活条件，使中转渠道与直连渠道的兜底行为一致。
- **签名自愈时同时关闭当轮 `thinking`** — 可规避极端旧模型工具轮约束，但会改变当轮回答的思考能力且可能触发要求 adaptive thinking 型号的 400；已有直连请求在保留当轮思考设置时成功重试，保持只剥历史块。

## Consequences

- **收益**：
  - 活跃长上下文 Claude 会话不再因 `slow_ttft` 样本窗口滑入/滑出被周期性踢到其他渠道，同时新会话仍继续避让慢渠道。
  - 同会话内的辅助模型（如 `haiku`）及单次特殊能力/档位请求不再覆写健康主会话亲和，并可为不匹配模型维持独立粘性。
  - 对有明确证据的签名拒绝，网关在同一渠道最多重试一次。成功后单次结算，失败仍向调用方返回错误。
- **代价与已知上限**：
  - 慢渠道若持续变慢但未失败，既有粘性会话会留在该渠道直至结束或 TTL 到期；一旦转为失败类不健康（`low_success_rate` / `recent_failure_burst` / 熔断），`RouteHealthAvoids` 仍立即释放亲和。若线上出现长会话被严重慢渠道拖死（如频繁流停滞超时），需重访是否给 `slow_ttft` 增加极端绝对上限。
  - 跨模型缺口会话会额外占用少量二级模型缓存项（受同一 `MaxEntries` LRU、TTL 与按规则前缀清理约束）。
  - 签名自愈是有损剥离历史 thinking 块，且在心跳提交响应头后无法补发 `X-Request-Adjusted`（仅写入管理员诊断）；若客户端持续回传同一无效历史，后续轮次仍需逐轮自愈。

## Verification

使用 SQLite 和本地模拟上游验证，未进行生产部署或真实上游流量验证。

- 定向与关联包 `-race` 回归：
  - `GOMAXPROCS=2 go test -race -p 2 -timeout 180s ./pkg/route_insight ./middleware ./relay -count=1`（全包通过）
  - `GOMAXPROCS=2 go test -race -p 2 -timeout 180s ./service -run 'TestSlowTTFT|TestHealthRouting|TestAffinity|TestIsClaudeInvalidThinkingSignature|TestChannelAffinity' -count=1`（通过）
  - `GOMAXPROCS=2 go test -race -p 2 -timeout 180s ./controller -run 'TestRelayClaudeThinkingSignatureHeal|TestMessagesThinkingSignatureStatus|TestRelayDeepSeekThinkingHistoryCompatibility|TestRelayRequestKeepAlive|TestOptionSlowTTFT|TestRelayGroupFallback|TestChannelConcurrency' -count=1`（通过）
- 单独运行 `go test -race ./service` 时，图片退款的异步任务与日志导出测试会并发访问 `common.RedisEnabled`。在改动前的主分支也能复现。将 `TestImageTokenOnlyFailureRefundIsIdempotent` 和其余测试分进程执行后两组均通过。
- 非 race 全包与静态检查：
  - `GOMAXPROCS=2 go test -p 2 -timeout 180s ./pkg/route_insight ./service ./middleware ./relay -count=1`（全包通过）
  - `go vet ./pkg/route_insight ./service ./middleware ./relay ./controller` 与 `go build .`（通过）
- 新增与扩展测试覆盖：
  - [service/route_health_test.go](../../../../service/route_health_test.go)：`slow_ttft` 仍被新会话跳过但不触发 `RouteHealthAvoids`，失败类不健康仍驱逐亲和。
  - [middleware/affinity_isolation_test.go](../../../../middleware/affinity_isolation_test.go)：跨模型不覆写主会话键与二级模型键粘性/释放/按规则清理、停用渠道正常故障转移覆写、`slow_ttft` 保粘性同时新会话避让、真实服务档位不匹配抑制覆写/释放、陈旧辅助模型不健康不覆写主键。
  - [service/claude_thinking_signature_compatibility_test.go](../../../../service/claude_thinking_signature_compatibility_test.go)、[relay/claude_signature_status_test.go](../../../../relay/claude_signature_status_test.go)、[relay/claude_thinking_signature_heal_test.go](../../../../relay/claude_thinking_signature_heal_test.go)、[controller/thinking_signature_heal_test.go](../../../../controller/thinking_signature_heal_test.go)：错误索引与非字符串签名拒绝重试 / 中转 `(request id: ...)` / 脱敏 `***.***` / `block_binding` 提示 / 中转信封 / 纯保活心跳后与重放期间心跳自愈 / 单次扣费与管理员诊断留痕 / 纯 thinking 助手块拒绝生成空 `content` / 鉴权与限流错误与透传及二次重试边界。
