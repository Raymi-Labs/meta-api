# Agent Note: DeepSeek 原生 Responses 的路径兼容

Status: implemented

## Problem

DeepSeek 专用渠道的 Chat 使用 /v1/chat/completions，原生 Responses 默认使用 /responses。相同模型与账号请求后者返回 HTTP 405，直接向 /v1/responses 发送最小流式请求则能收到文本、完成事件及用量。把整个基址追加 /v1 会使现有 Chat 多出一层版本目录。

## Decision

保留[原生协议及无状态约束](2026-10-18-deepseek-native-responses.md)。正式转发和管理员测试均通过 GetAdaptor 进入同一适配器。仅对自定义根地址、未重定向且确实拒绝 POST 的 405，使用同一渠道和最终载荷尝试另一路径一次。复用额外请求 RPM 准入，未获取额度、客户端取消或已写回时停止。只有该版本化路径直接返回 200 且类型为 JSON 或 SSE 才记住路径。进程内 LRU 按渠道和基址隔离，上限 256 条，10 分钟到期。路径提示不参与交付成功判断，404 或 405 清除提示，只有 405 可以当次改回根路径。官方端点和显式路径保持原行为。

## Existing capabilities and notes audit

[原生 Responses](2026-10-18-deepseek-native-responses.md)继续持有请求体、工具续接与用量决策，本篇负责受限的地址选择。[Messages 的思考历史](2026-10-23-deepseek-messages-thinking-history.md)只处理官方 Messages 的特定 400。[网页工具](../feature/2026-12-11-deepseek-web-tools.md)另有独立路由。能力切换、Schema 保真、工具声明日志和限流通知仍沿用其原有边界。

## Alternatives considered

- 显式修改全渠道基址可以免去首次 405，但要求连同 Chat、Messages、FIM 一起切换，老版本回退时存在路径错误。
- 转 Chat 可以适配仅支持 Chat 的上游，但会改变工具、推理与流事件语义。已验证原生路径可用。
- 全局改为 /v1/responses 会影响默认官方地址和已正常使用根路径的渠道。

## Verification

本地 HTTP 服务通过真实 controller.Relay 回归流式和非流式请求、最终字节与鉴权一致、单次完成事件、用量、路径缓存隔离与失效、双 405 和明确的版本前缀。额外请求受 RPM 限制，单并发下无需重复申请并发名额。管理员渠道测试验证同一适配器。单测覆盖官方地址、非根路径、重定向、调用取消和已写回。针对性竞态检查及三轮路径回归通过。上游最小流式请求已另行验证，程序部署与生产交付单独验收。

## Consequences

首次发现路径或提示过期后可能多一次 HTTP 请求。首个 405 在准入前关闭，重发继续使用同一模型、密钥和已校验的载荷。网络错误、其他状态码、流内失败或已写回时不换路径。多进程各自学习路径。渠道配置、模型映射和价格不随路径改变。
