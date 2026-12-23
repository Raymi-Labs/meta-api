# Agent Note: 在选渠时检查 Grok 图片模型的聊天接口

Status: implemented

## Problem

一次 `grok-imagine-image` 聊天请求经 xAI 渠道直发 Chat Completions，上游返回 503 并明确要求使用图片生成或编辑接口。原样重试无法修正请求，还会影响故障判断。

## Decision

[输入能力预检](../../../../service/input_capability.go)仅排除将 `grok-imagine-image` 直发 Chat Completions 的 xAI 渠道。普通选渠、指定渠道、亲和及容量重选共用此判断。API 和体验区继续使用授权范围内的兼容候选。仅剩不兼容候选时，预扣前返回 `400 unsupported_endpoint`，提示生成和编辑接口。选渠时保留完整的本地拒绝原因，同一错误码可以分别提示图片用法和 Responses 转换限制。

[Chat 转发](../../../../relay/compatible_handler.go)在透传时直接使用原始正文，所以透传只看请求中的型号。非透传先核对[渠道映射](../../../../service/channel_model_circuit.go)和静态参数覆盖，再按原始型号核对 Responses 桥接策略。Chat 保留字面型号后缀，熔断键保留原有归一化行为。映射循环、不能准确解析的配置和条件操作仍由原流程处理。

## Existing notes audit

[输入能力预检](2026-11-16-input-capability-preflight.md)持有统一选渠规则，本次增加一条由上游明确拒绝证实的型号与端点约束。沿用[健康统计排除 400](2026-12-21-routing-exclude-bad-request.md)。Grok 媒体限流处理的是 429，Gemini 视频输入变更处理的是内容转换，均不改变本次判断。未发现同类待实施提案。

## Alternatives considered

- 在入口统一按模型名拦截更直接，但会挡住使用相同别名的兼容渠道。
- 收到 503 再转换错误能保留上游判断，但仍会触发上游调用和预扣费。

## Consequences

已知误用不会进入预扣、上游调用或渠道熔断。调用方应参考[图片接入说明](../../../../docs/NAN_IMAGE_GENERATION.md)，改用 `/v1/images/generations`，需要编辑时先确认渠道支持 `/v1/images/edits`。其他型号、其他渠道类型、图片和 Responses 协议保持原行为。上游后续支持 Chat 时需复核此规则。

## Verification

[服务测试](../../../../service/input_capability_test.go)覆盖模型映射、透传、参数覆盖、桥接和健康排除。[分配测试](../../../../middleware/input_capability_test.go)在 SQLite 和内存缓存下覆盖混合候选、白名单、指定渠道及容量重选。[路由测试](../../../../router/grok_image_public_test.go)验证流式和非流式拒绝均无上游调用、余额变化、消费日志或熔断，正常图片生成仍结算。上述测试以及 Grok 限流和模型熔断定向回归与竞态检测通过。使用本地模拟上游，未触发真实图片生成。
