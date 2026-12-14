# Agent Note: Chat 仅发送心跳后的流内过载切换

Status: implemented

## Problem

原生 Chat Completions 在上游过载前可能已向客户端发送保活注释。现有流内错误出口立即发送错误并跳过重试，即使备用渠道可用，客户端也只收到心跳和错误。

## Decision

原生 `/v1/chat/completions` 收到流内过载 503 时，先核对保活写入器、已写字节数、刷新结果与连接状态。只发过网关心跳且没有业务帧时，暂缓向客户端发送错误。过载判断复用失败诊断中的明确上游信号，单独的 `service_unavailable_error` 不足以触发切换。

控制器再次核对错误映射、会话重放条件和渠道策略，按已有次数上限排除失败渠道并重新选择。模型不匹配、切换密钥等特殊路径不能绕过已写入保护。即使后续选路失败或备用渠道直接返回 HTTP 错误，流最终也只发一次错误，不追加 `[DONE]`。

## Existing notes audit

[失败诊断](../../implemented/bug-fix/2026-10-17-relay-failure-diagnostics.md)记录了原来的阻断行为。[交付生命周期](../../implemented/bug-fix/2026-10-24-stream-delivery-lifecycle.md)与[响应头超时切换](../../implemented/bug-fix/2026-11-15-header-timeout-failover.md)提供写入证据和可重放请求的边界。保留 [504 与流停滞](../../implemented/feature/2026-12-09-resilient-retry-stream-stall-routing.md)及 [DeepSeek 调整](../../implemented/bug-fix/2026-10-25-deepseek-heartbeat-adjustment.md)的独立条件。Kimi、Claude 终态、渠道容量和健康恢复各自的约束继续生效。没有完全替代的笔记或失效提案。

## Alternatives considered

- 延迟心跳会让慢请求更容易在代理处断开，也无法覆盖更晚的过载。
- 只判断正文长度会遗漏角色、工具、状态帧和写失败，重放可能拼接两次响应。

## Testing

[双渠道 HTTP 测试](../../../../controller/relay_chat_overload_test.go)等客户端读到 `: PING` 才让主渠道报告过载。修改前，等待响应头和读取上游流两种场景均未调用备用渠道。修改后，两种场景均只返回备用结果和一次 `[DONE]`，消费日志保留首次失败，用户和令牌只扣一次。两次过载、备用 HTTP 失败、无备用、重试关闭、指定渠道、`store: true` 与已发角色或正文时，最终均只有一次错误，无成功终态，余额恢复。

[流处理回归](../../../../relay/channel/openai/stream_delivery_test.go)覆盖工具、空增量、用量帧、未跟踪心跳、写入失败、短写、刷新失败、协议转换和普通不可用错误。

## Consequences

切换会延长等待。网关能确认写给客户端的内容，无法由此证明供应商未执行请求。
