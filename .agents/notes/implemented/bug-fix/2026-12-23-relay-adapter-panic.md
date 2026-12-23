# Agent Note: Messages 渠道兼容性与中继异常收尾

Status: implemented

## Problem

11 类旧渠道的 ConvertClaudeRequest 直接 panic，后面还有不可达的返回语句。Dify 响应分支另有一处不可达返回。Messages 选中这些渠道后可能在预扣后中断。本地复现中，首轮异常遗留了预扣，第二轮异常还会把上一次的 502 和异常原文拼接成两份响应。最外层恢复时，中继的结果统计已经执行，调用失败日志也可能漏记。

## Decision

[输入能力检查](../../../../service/input_capability.go)在分发、亲和、普通重选和[并发候选](../../../../controller/channel_concurrency_relay.go)中排除无法转换 Messages 的 Cohere、旧百度、MokaAI、PaLM、腾讯、旧智谱、讯飞、Cloudflare、Jina、Mistral 和 Dify。先遵守令牌和分组权限，再选兼容渠道。明确指定不兼容渠道或授权范围内仅有不兼容候选时返回 `400 unsupported_endpoint`。保留全局和渠道透传，Cloudflare 按现有策略和原始请求模型判断 Responses 桥接。若绕过预检，转换函数本身也返回同一不可重试错误。

[中继](../../../../controller/relay.go)在结果采样及响应前恢复同步异常，覆盖重试时遗留的旧错误，跳过重试和违规费。先注册本轮并发名额释放，再进行路由观测。[计费会话](../../../../service/billing_session.go)构造期间在异常时释放已登记的部分预扣，创建成功即交给中继。退款沿用既有幂等、异步及结算状态检查，已结算的资金不再退回。

[失败日志中间件](../../../../middleware/request_failure_log.go)兜住标记为 relay 的分发等早期异常。仅本站恢复时生成的错误原因可触发 [本地异常归因](../../../../service/relay_panic.go)。即使之前发生上游失败，也保留管理员尝试链并把最终异常记为本地失败。服务日志记录函数名和行号，异常值与调用参数不进入响应和失败记录。已开启的 SSE 使用原协议错误事件，已发出的完整响应不追加内容。

## Existing notes audit

沿用[输入能力预检](2026-11-16-input-capability-preflight.md)、[对话预扣](2026-11-03-chat-preconsume-reservation.md)、[本地数据错误](2026-12-23-relay-mysql-pressure.md)与[流式交付](2026-10-24-stream-delivery-lifecycle.md)的处理边界。[Claude stop 解析](2026-10-31-claude-stop-parsing.md)只处理特定输入。各项决策继续有效，无提案需要归档。

## Alternatives considered

只删不可达语句可以让静态检查通过，仍会保留异常入口。禁用整类渠道可以减少误选，也会阻断其它接口和合法的透传。只依赖最外层恢复的改动最少，但届时已无法纠正预扣与采样结果。

## Verification

[适配器回归](../../../../relay/legacy_claude_test.go)逐一检查 11 类转换、透传及桥接，并使用本地 HTTP 服务验证 Cloudflare 请求与响应。分发覆盖内存缓存与数据库、白名单和低优先级兼容渠道。[控制器测试](../../../../controller/relay_adapter_test.go)检查固定渠道、并发候选和普通重选。

[中继异常回归](../../../../controller/relay_panic_test.go)用 SQLite 与模拟上游检查首轮异常、502 后重试异常、保活后异常、普通和流式结算后异常，核对钱包、令牌、退款流水、最终响应和单条失败日志。[计费边界测试](../../../../service/relay_panic_test.go)检查令牌已扣而资金预扣发生异常，以及上游同名错误。另测早期异常、匿名请求和非中继路由。

## Consequences

已提交响应头的请求保留实际 HTTP 状态，失败记录另存 500。同步异常保护只覆盖当前请求协程，异步任务继续按各自的生命周期处理。无需迁移数据，不回填旧日志或调整历史账单。验证使用本地环境，线上运行结果需要独立核对。
