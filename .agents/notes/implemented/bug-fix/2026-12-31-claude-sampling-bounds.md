# Agent Note: 采样参数越界先于 Claude 兼容重试

Status: implemented

## Problem

同一组 Messages 越界测试中，部分上游先报告不支持非默认温度。[参数兼容](../../implemented/bug-fix/2026-10-19-claude-sampling-compatibility.md)删除该字段后重发并返回成功，掩盖了输入错误。

## Decision

[入口校验](../../../../relay/helper/valid_request.go)对 Messages 生成请求及选中 Anthropic 渠道的 Chat 要求 temperature、top_p 均在闭区间 [0, 1]，top_k 为非负整数。初次越界在预扣费和转发之前返回指明字段的 HTTP 400，跳过重试。保留计数入口的现有契约。

[Chat 每次选路](../../../../relay/compatible_handler.go)重新检查实际渠道，避免换渠时漏检。渠道参数覆盖可能改变出站值，[自愈入口](../../../../relay/claude_param_heal.go)收到上游结构化 400 时再核对最终请求，非法时保留上游错误。合法参数遇到明确的能力拒绝仍可删除被拒字段并重试一次。

## Existing notes audit

延续[采样参数兼容](2026-10-19-claude-sampling-compatibility.md)的上游错误识别、同渠道重试、调整头与结算约定。数值范围与具体模型能力分开判断。

## Alternatives considered

仅匹配范围错误文案可少改代码，但上游可能先报能力错误。关闭自愈可以保留所有拒绝，却会使已适配的合法参数请求失败。全局限制 Chat 会误伤支持其他区间的渠道。

## Consequences

依赖上游忽略越界值的调用方会收到 400，需要修正或省略字段。普通 OpenAI Chat 继续保留自己的温度区间。

## Verification

[入口测试](../../../../relay/helper/valid_request_claude_test.go)覆盖三种模型、上下界、非整数、计数与不同渠道。[控制器模拟](../../../../controller/relay_claude_sampling_test.go)覆盖两种生成入口和流式开关，验证越界请求零上游调用、无扣款，合法请求可正常自愈。[自愈测试](../../../../relay/claude_param_heal_test.go)覆盖最终值被覆盖、其他字段越界、合法 top_p 和 top_k 兼容。
