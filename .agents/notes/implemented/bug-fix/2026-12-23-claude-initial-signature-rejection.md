# Agent Note: Claude 在回答前通过中转或事件流拒绝历史思考签名

Status: implemented

[签名自愈开关](../feature/2026-12-31-gateway-cache-affinity-signature-switch-and-claude-errors.md)统一控制 HTTP 400、包装 500 与 SSE 首帧拒绝的重试，关闭时仍保留原有的错误分类和状态处理。

## Problem

生产中同一句签名拒绝可能来自 HTTP 400、上游包装的 500，或 HTTP 200 开流后的 error 事件。已有补救只读 HTTP 400。部分 400 在管理员日志中显示 unknown_error，脱敏路径和请求号已经能匹配，但日志不保存原始错误类型和请求历史，不能从一条记录断定上游使用了哪种占位类型。

## Existing capabilities and impact

- [Messages 入口](../../../../relay/claude_handler.go)完成鉴权和选渠后的协议转换。[历史完整性](../../implemented/bug-fix/2026-11-24-claude-thinking-history-integrity.md)与[签名重试](../../implemented/bug-fix/2026-12-18-claude-thinking-signature-affinity-and-heal.md)规定首发保留签名，仅在核实出站历史后做一次有损重发。沿用这两个约束。
- [状态归类](../../implemented/bug-fix/2026-12-08-thinking-signature-status.md)已识别部分 500 与流内拒绝，只影响最终错误。[错误类型](../../implemented/bug-fix/2026-12-09-claude-error-status-and-keepalive-grace.md)记录旧版中转的占位符。两者不能单独作为重放依据。
- [拒答换渠](../../implemented/feature/2026-11-22-claude-refusal-channel-retry.md)可能暂存 message_start，客户端尚未看见内容也不能证明上游尚未开始回答。采样参数补救、健康分档和选渠亲和独立，不改变其预算与权限。

## Decision

[签名处理器](../../../../relay/claude_thinking_signature_heal.go)保留首发历史。HTTP 400 在现有精确匹配上接受旧版中转的 `<nil>`、`invalid_request` 类型，以及可选的 `status_code=400, ` 前缀。占位符不能充当错误码。缺少对应的已签名助手块、清理后助手内容为空时保留原错并在服务日志写明原因，不记录消息或签名。

原生 Messages、非透传 Anthropic 渠道在没有参数覆盖或生效的状态映射时，还可处理 HTTP 500 与流内拒绝。两者都要求原生 `type=error`、`error.type=invalid_request_error`、无冲突错误码和无额外输出或用量，继续核对签名错误原文和出站块位置。状态归类可以识别的通用 `api_error` 500 没有这项权限。

[Claude 流处理](../../../../relay/channel/claude/relay-claude.go)只在首个非心跳数据事件为此类拒绝时，临时保留至多 4 KiB 的原始事件供核对，排除序列化。首个业务事件即关闭入口，包括暂存的回答开头、思考增量和工具调用。上游纯 ping 经已验证的写入和刷新路径交付，写入失败或没有交付证据时不重放。扫描器关闭旧流并等待读取结束后，[Messages 入口](../../../../relay/claude_handler.go)复用同一处理器，不能覆盖此前的参数补救。

三种入口共享一次同渠道重发。保留当轮思考设置、工具和文本。管理员尝试记录同时保留传输状态与参数拒绝状态，新流重新计时，首次失败的流终态不进入成功日志。重发失败沿用错误出口及退款，成功沿用一次结算。

## Alternatives considered

- 首发一律去掉思考历史可以减少等待，但会损失正常会话的历史和缓存，破坏工具续轮。
- 仅按客户端是否收到正文判断可以覆盖更多流式报错，但会错误重放上游已开始生成或已进入工具阶段的请求。

## Verification

模拟上游在原实现复现旧中转、包装的参数拒绝和流内首事件未重发。[完整 Relay 测试](../../../../controller/thinking_signature_heal_test.go)覆盖首次和重发请求、网关与上游心跳、工具事件、连续拒绝、透传、响应头、单一终态、消费及退款、普通用户与管理员日志差异。[流测试](../../../../relay/channel/claude/stream_terminal_test.go)验证暂存消息不能重放，[处理器测试](../../../../relay/claude_thinking_signature_heal_test.go)验证映射、鉴权、取消、索引及工具历史数字原值。

本地 SQLite 与模拟上游通过全仓 Go 测试、关联包竞态测试、静态检查和版本构建。生产只读核对原始状态和最终结果，未重发真实客户请求。

## Consequences

符合条件的会话可继续，代价是补救时失去历史思考上下文，可能降低缓存命中并增加一次等待。客户端持续发送同一无效历史时，每次仍要先提交完整历史。日志只能证明传输状态和最终分类，无法反推每笔历史块或确认所有流内拒绝都发生在回答前。补救后的流停滞仍按原超时处理。
