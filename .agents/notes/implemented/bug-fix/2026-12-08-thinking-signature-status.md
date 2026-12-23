# Agent Note: 历史 thinking 签名拒绝的错误归类

Status: implemented

后续的[签名补救](2026-12-23-claude-initial-signature-rejection.md)在最终归类前单独核对原始拒绝和输出证据。仅有归类结果不能触发重发。

## Problem

同一类历史思考签名拒绝可能被包装成 500；已提交的 SSE 还可能是 HTTP 200。错误状态、调用方能做什么和供应商的 HTTP 状态不能混为一谈。

## Decision

在原生 Messages 收到结构化拒绝且入站 assistant 历史有对应签名块时归为参数错误，保留原始状态和内部诊断，公开侧不转发原文。不改动历史或扩大既有自愈。

## Alternatives considered

全局重映射 500 或按 signature 子串判断会掩盖服务端和鉴权故障。仅在网页换文案不会修正统计和客户端行为。

## Verification

本地模拟上游覆盖 JSON 500 / 已开始的流，错误路径、无历史、伪造错误码、普通 5xx 等反例不改。管理员能区分传输与最终状态，用户只见本站提示。

## Consequences

历史可能由网关或客户端重建，分类只说明同样的请求不能正常继续，不证明客户责任。证据不足时保持原状态。

只处理原生 Messages / Anthropic 适配器，不覆盖显式生效的状态码映射。未经证明的故障不从分组可用率分母排除；可能改写历史的覆盖或补救重发不做新归类。参见[历史完整性](2026-11-24-claude-thinking-history-integrity.md)、[向客户端隐藏内部选渠详情](2026-12-07-route-error-privacy.md)及后续针对中转渠道扩展既有自愈的[Claude 思考签名稳定性](2026-12-18-claude-thinking-signature-affinity-and-heal.md)。
