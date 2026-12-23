# Agent Note: Claude 拒答换渠默认开启

Status: implemented

## Problem

v1.60.8 至 v1.61.0 为减少额外查找和流式首帧等待，默认直接交付首个渠道的拒答。未配置环境变量的实例即使有同模型备用渠道和可用的重试次数，也用不上换渠能力。

## Decision

[启动配置](../../../../common/init.go)和[包内初值](../../../../common/constants.go)共用同一默认值。未设置 `CLAUDE_REFUSAL_RETRY_ENABLED` 时允许同模型换渠，显式设置 `false` 时直接交付拒答。环境变量在应用启动时读取。

[拒答与流式开销](../bug-fix/2026-12-23-claude-refusal-and-stream-cost.md)中的默认关闭决定由本篇取代。保留其流式解析优化和请求级三次上限。[同模型换渠](2026-11-22-claude-refusal-channel-retry.md)仍要求剩余全局预算、可选的备用渠道和可安全重放的请求。已交付业务内容后禁止重试。[首事件签名拒绝](../bug-fix/2026-12-23-claude-initial-signature-rejection.md)与[已退役的令牌跨模型回退](../simplification/2026-11-21-retire-token-claude-fallback.md)各有独立规则，本开关不改变其行为。

## Alternatives considered

保留默认关闭能避免候选探测，但每个实例都要显式配置才会尝试备用渠道。只改部署模板可以覆盖新安装，现有部署升级时仍会沿用旧默认值。

## Verification

- [启动测试](../../../../common/claude_refusal_retry_test.go)在隔离进程中调用 `InitEnv`，分别验证未设置、显式开启和显式关闭。
- [中继测试](../../../../controller/relay_claude_refusal_retry_test.go)覆盖 Messages 和 Chat 的流式与非流式请求。在五个候选、五次全局预算下，连续拒答最多尝试四个不同渠道，显式关闭只调用一次。第三次换渠成功时只交付成功响应，结算一次。

## Consequences

未配置开关的实例在升级后可自动尝试备用渠道。候选探测、流前缀暂存和额外请求可能增加首帧等待与上游负载。需要直接交付拒答时，应用启动前设置 `CLAUDE_REFUSAL_RETRY_ENABLED=false` 即可，无需降低普通故障的重试次数。
