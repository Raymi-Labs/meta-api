# Agent Note: 非流式对话重试共用等待时限

Status: implemented

## Problem

非流式 Messages 的多次选渠各自重新计时。前两次上游等待可能已经消耗 25 分钟，第三次读正文时下游在总耗时约 30 分钟处断开。最后一站的正文读取取消被记为 500。前序代理返回的结构化超时也可能被包装成 500，导致后续又命中同一代理。日志不能直接证明哪一层设置了 30 分钟。

## Decision

- 非流式 `/v1/chat/completions` 和 `/v1/messages` 从 `RelayInfo.StartTime` 计算固定截止点。首轮使用原规则。只有外层重试循环再次选渠才启用截止点，换组、换 Key 和特殊重试的计数重置均不延长时限。默认 1500 秒，较实际观测的断连窗口留出约 5 分钟。`NONSTREAM_RETRY_BUDGET_SECONDS=0` 关闭，非法值回退为默认。
- 单独的出站上下文继承调用方取消信号。共用 HTTP 客户端、重试排队、Bedrock 调用与 Coze 轮询使用同一时限，保留较早的单次超时。入站上下文继续负责下游取消诊断和收尾。已完成的响应保留成功结果，HTTP 失败保留原状态。时限终止重试记为 504，标记 `retry_budget_exceeded`，由原预扣流程退款。该请求的最终失败日志不归到某个渠道，管理员从尝试记录和 `retry_budget_seconds` 核对来源。被公共时限打断的末次等待跳过渠道惩罚。
- 原生 Claude 错误对象和真实 HTTP 500 的结构化 `timeout_error` 进入现有组内异源优先。文案不单独作为依据。Chat 和 Messages 在原有重试资格之上还要通过未交付、无会话状态和实际尝试次数检查。指定渠道和分组权限不变。
- 正文解析与读取共用 `bad_response_body`。将该错误改记 499 需要本地读取错误链与下游上下文都确认 `context.Canceled`，同时没有已知上游错误状态。错误正文、上游超时或单凭观察到的等待时长均不足以认定断连。

## Existing notes audit

[非流式 Claude Opus 长输出](2026-12-24-opus-long-output-timeout.md)改为从首轮共用专用总时限，其余请求保留本文规则。

[同组代理避让](../../implemented/feature/2026-12-09-resilient-retry-stream-stall-routing.md)、[响应头重放](../../implemented/bug-fix/2026-11-15-header-timeout-failover.md)、[取消诊断](../../implemented/feature/2026-11-09-cancellation-diagnostics.md)分别维护分组回退、交付判断和诊断证据。本篇补充请求跨渠道的耗时限制。[非流式响应头设置](../../implemented/feature/2026-10-05-channel-nonstream-header-timeout.md)保留每个渠道的等待设置。流停滞、任务提交与本次无关。无过期提案或完全替代的记录。

## Alternatives considered

- 下调所有 HTTP 调用的总时限容易部署，但会截断首轮长推理及正常的流式输出，而且换渠后会重新计时。
- 仅在选渠前检查耗时不需要取消出站传输，但最后一次可能在截止前启动，等到下游断开仍在读正文。
- 彻底排除相同代理能避免再次等待，却可能耗尽当前授权组并触发更高费用的分组。

## Verification

`TestRelayResponseHeaderTimeoutFailover` 用本地 HTTP 服务、真实 Relay 和 SQLite 钱包验证首轮跨过截止点、响应头和部分正文等待被打断、关闭时限及重试成功。核对回源次数、入站上下文、最终日志、管理员尝试、消费与退款。`TestRelayClaudeCanceledResponseDoesNotFailover` 复现原先的 500，校验 499、接收正文阶段及无重放。`TestGatewayRetryOriginStaysInAuthorizedGroup` 覆盖 SQLite 和内存两种路径下四类分组的候选查询、抽样与同组回退。另有配置解析、上游错误保留、会话状态、AWS、Coze 和流式回归。

## Consequences

对合法的超长重试，默认时限可能导致更早失败。首次尝试、独立传输和本地收尾仍可能超过此时限。同一组只有同源可用时仍可回退。历史记录不变，无数据库迁移。未调生产参数，未接入收费供应商，真实等待分布需部署后再观察。
