# Agent Note: 多协议上游的 Chat 与 Messages 直发

Status: implemented

## Problem

同一上游同时接受 Chat Completions 和 Messages 时，选择 Anthropic 渠道会将 Chat 的 reasoning_effort 转换成固定的 thinking 预算，部分模型会拒绝该预算。

## Decision

沿用 QuantumNous/new-api 的 New API 渠道编号 60，通过显式选型接入兼容网关。按入站协议选择路径、凭据头、流式处理和用量解析。本次支持已验证的 Chat 与 Messages。

## Alternatives considered

渠道参数覆盖可以逐模型修复现网 400，但仍会经历跨协议转换。已有的请求体透传开关不能单独选择对应的端点和响应解析器。既有厂商思考适配规则适用于单协议渠道，其职责见 [思考参数适配](2026-10-25-channel-reasoning-profiles.md)。

## Consequences

New API 渠道另支持 [Messages 输入计数](./2026-12-31-claude-count-tokens-and-relay-headers.md)，沿用凭据与基础路径规则。上游需要单独支持计数端点。

渠道类型在管理端和服务端均显式选择。支持自定义基础路径与可选的 /v1 后缀。Chat 转发 reasoning_effort，Messages 保留 adaptive thinking、输出配置与 beta 标记，使用各自的响应解析器。网关继续应用已有的模型映射和显式渠道规则。

单个模型可用不能证明渠道内所有模型兼容。先验证目标模型普通、流式及工具往返，再选择类型。现有单协议渠道仍可使用条件参数覆盖单独处置模型兼容问题。

## Verification

[网关回归](../../../../controller/relay_newapi_native_test.go) 通过本地 HTTP 上游检查双协议的目标地址、鉴权、模型映射、推理字段、工具和响应内容，并逐笔核对流式与非流式消费日志的缓存和输出用量。
