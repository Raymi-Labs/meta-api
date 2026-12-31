# Agent Note: Claude 输入计数和中继响应头边界

Status: implemented

## Problem

调用方无法在生成前通过 Messages 查询输入规模。直接复用生成链路会要求输出预算、预扣额度并生成回复。非流式中继整表复制上游响应头，渠道可以改写本站版本、CORS 和代理链信息。请求 ID 已有独立保护。

## Decision

[路由](../../../../router/relay-router.go)在 Messages 的同一分组注册 `POST /v1/messages/count_tokens`。沿用个人和企业令牌鉴权、模型权限、渠道白名单、限流、并发及安全检查。[请求校验](../../../../relay/helper/valid_request.go)仅允许该路径省略输出预算，拒绝流式计数和有歧义的路由字段。原生生成继续要求显式的小写正整数 `max_tokens`。OpenAI Chat 转 Claude 的预算默认值不变。

[能力筛选](../../../../service/input_capability.go)只允许 Anthropic 和 New API 渠道。[计数分支](../../../../controller/claude_count_tokens.go)在估价与扣费之前分流。仅遇上游 404、405 或 501 时按网关重试次数选择其他已授权渠道，跳过已试渠道和固定渠道的切换。计数不产生对话日志、生成性能样本或会话绑定，不因缺少计数接口而熔断生成。

[计数请求](../../../../relay/claude_count_tokens.go)从原请求重建每个候选的模型映射、系统提示与参数覆盖，移除生成默认值。启用整包透传时转发原文。使用现有认证头和 beta 选项，固定计数路径并禁止跟随重定向。仅读取最多 64 KiB 的响应并检查是否超限。成功仅返回非负整数 `input_tokens`，错误保留状态和重试时间，按 Messages 格式返回公开提示。旧式参数覆盖使用 RawMessage 保留未修改字段中的工具顺序和大整数。

[公共响应头复制](../../../../service/http.go)和两处独立音频出口仅复制内容格式、范围、缓存、限流及重试头，剔除 Connection 指定字段。保留内部诊断所需的原始上游头。本站请求 ID 由原中间件负责，版本头默认保持开启，设置 `HIDE_VERSION_HEADER=true` 后重启可关闭。

### 已有能力与笔记审计

[Messages 契约](2026-12-31-gateway-cache-affinity-signature-switch-and-claude-errors.md)、[多协议渠道](2026-12-01-new-api-native-chat-messages.md)和[对话日志](2026-12-29-request-content-logging.md)分别补充计数和生成的边界。沿用[请求 ID](../bug-fix/2026-10-20-response-request-id-integrity.md)与[工具定义保真](../bug-fix/2026-10-24-schema-order-preservation.md)的规则。[公开错误提案](../../proposed/architecture/2026-12-12-public-error-boundary.md)与[已实施的错误过滤](../bug-fix/2026-12-21-public-relay-failures.md)部分重叠，本篇扩展响应头和计数错误，保留已有生成正文范围。生成的长输出、拒答、签名、重试和流式时限保留原语义。

## Alternatives considered

本地估算可覆盖所有渠道，但不能核实所选模型的工具、文档和图片计数。生成一个 token 能读到用量，但会产生费用并影响缓存。逐项屏蔽已知代理头改动小，新代理自定义字段仍可穿透。

## Verification

生成与计数用量对照、错误格式和响应头观测见[Claude 渠道准入复测](../testing/2026-12-31-claude-channel-acceptance.md)。

[路由测试](../../../../router/claude_count_tokens_test.go)使用 SQLite 和本地模拟上游，覆盖缺失预算零调用、个人和企业令牌、模型及渠道权限、容量不足与释放、可选回退、整包透传、工具与图片、零消费和零企业预留。错误覆盖 400、429、异常 200、响应超限与重定向。[响应头测试](../../../../middleware/relay_response_headers_test.go)覆盖混合大小写、多值、请求 ID 和版本开关。全量 Go 测试、定向竞态检查、go vet、程序构建、前端和文档站构建与文档测试通过，OpenAPI 引用和必填字段已校验。

## Consequences

中转需单独支持该模型的计数，结果可能与实际生成用量有差异。计数成功不证明渠道来源或思考块完整性。未在生产调用真实供应商。依赖私有响应头的调用方需要改用公开字段或本站请求 ID 排查。外层代理自行添加的响应头、鉴权错误需要在该层处理。
