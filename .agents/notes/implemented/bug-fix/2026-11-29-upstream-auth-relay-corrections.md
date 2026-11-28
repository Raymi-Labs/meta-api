# Agent Note: 上游认证与中继兼容修正

Status: implemented

## Problem

当前主分支与 `upstream/main` 已形成独立演进历史，无法安全地直接合并。上游近期修复中仍有一组适用于 Meta API 现有架构的问题：密码重置依赖数据库字符串比较并暴露邮箱存在性，验证码校验与删除不是原子操作；Gemini 内联音频会被按图片计费；Claude 顶层联合 schema、SSE 帧尾换行和 thinking token 映射存在协议兼容缺口；OpenAI 转 Gemini 时会丢失缓存 token 元数据；DeepSeek 原生端点能力声明不完整；匿名公共分组查询还会访问不存在的用户记录。

这些问题跨越认证、计费、provider adapter、流式响应和公开接口，不能只复制上游单个提交而不核对本地能力与既有合同。

## Existing capabilities and impact

- 密码重置已有邮件验证码和用户邮箱查询，但当前校验后再删除令牌，存在并发重复消费窗口；数据库排序规则也可能把视觉近似邮箱当作同一账号。
- Gemini 已统一收集流式和非流式 usage，但缺少音频时长估算，且把所有非空 `inlineData` 计作图片。
- Claude schema 转换保留属性顺序，见 [Schema 顺序保留](2026-10-24-schema-order-preservation.md)；本次在不含顶层联合时继续字节级保留，在 Anthropic 不接受的顶层联合场景做受限扁平化。
- Claude usage 已有流式合并机制，见 [Kimi usage 字段保留](2026-09-29-kimi-usage-field-preservation.md) 中确立的“未出现字段不覆盖”原则。
- Gemini 音频定价已有 OpenRouter 方向的处理，见 [OpenRouter Gemini 音频定价](../feature/2026-11-01-openrouter-gemini-audio-pricing.md)；本次补齐 Gemini 原生响应缺失 usage 时的兜底。
- 本次延续 [上游中继修正](2026-11-21-upstream-relay-corrections.md) 的本地适配策略，不引入仓库中不存在的 RelayKit、插件系统或特定支付通道。

## Decision

1. 密码重置使用完整邮箱的小写标准化值作为账号身份键，数据库只做候选集查询，再由 Go 精确比较；未找到或出现多条精确匹配都返回统一响应。邮件只发往数据库中保存的地址，重置只按唯一用户 ID 更新。验证码增加常量时间比较和原子消费，避免并发复用；发送失败只清理本次生成且仍为当前值的验证码。
2. Gemini 内联输出按 MIME 类型分类：图片仍按每张 1400 token，`audio/L16` 与 `audio/pcm` 按采样率、声道数和有效 Base64 字节推导时长，再按每秒 25 token 计费。只有 provider 未给出 completion usage 时才启用兜底，文本估算优先，避免重复计费。
3. Claude 工具 schema 仅在顶层出现 `oneOf`、`anyOf` 或 `allOf` 时扁平化为 object：合并属性，冲突属性转为嵌套 `anyOf`；`oneOf`/`anyOf` 的 required 取交集，`allOf` 取并集。无顶层联合时保持原始 JSON。
4. Claude SSE 数据行不再自带尾随换行，由统一事件渲染器负责帧分隔；usage 映射新增 `output_tokens_details.thinking_tokens`，遵循字段缺失不覆盖、显式零覆盖和不超过 output token 的约束。
5. OpenAI 转 Gemini 时保留 cached token 元数据，并允许纯 usage 流式块进入转换；DeepSeek 能力元数据声明 OpenAI、Responses 与 Anthropic 三类原生格式。
6. 匿名公共分组查询在用户 ID 不存在时跳过所有用户/企业数据库访问，只使用公开分组配置；企业付款人仍要求真实登录用户。

## Alternatives considered

### 直接合并上游主分支

优点是完整获得上游实现；缺点是两边历史和架构已经分叉，上游同时包含本仓库不存在的 RelayKit、插件和支付通道，冲突范围远超本次问题，且容易破坏 Meta API 的企业计费与发布合同。因此不采用。

### 仅复制每个上游提交的最小差异

优点是改动少；缺点是上游补丁依赖其当前模型、邮件发送和中继抽象，机械复制会漏掉本地并发令牌、企业分组、usage 合并与 schema 顺序约束。因此不采用。

### 按本地合同逐项适配

改动需要覆盖更多测试，但能复用现有层次、保持三数据库与企业功能兼容，并把每项修复限制在对应能力边界内。因此采用。

## Verification

- 视觉近似邮箱不能获取或重置其他账号；合法大小写差异仍可定位唯一账号；未注册与已注册邮箱返回相同的公开响应。
- 同一验证码并发提交时最多一次成功，重置仅更新唯一用户 ID，重置链接参数正确转义。
- Gemini 音频、图片、无效媒体和 provider 已报告 usage 的计费测试通过，流式与非流式结果一致。
- Claude 顶层联合 schema 可被扁平化，无联合 schema 保持原始 JSON；SSE 帧仅有统一分隔；thinking token 在流式合并中正确保留、覆盖与钳制。
- Gemini cached token、DeepSeek 原生端点声明和匿名公共分组查询均有回归测试。
- 定向回归覆盖邮箱精确匹配、并发令牌消费、邮件失败清理、Gemini 内联媒体、Claude schema/SSE/thinking usage、cached token、DeepSeek 能力和匿名分组查询。
- `go test ./...`、新增路径的定向 `go test -race`、前端 `bun run build`、`make verify-notes`、发布策略检查与发布工具 29 项单元测试均通过。首次全量 Go 与前端构建并行时曾因 `web/dist` 正在重建而触发 embed 瞬时缺文件，构建完成后单独重跑全量 Go 测试通过。

## Consequences

- 历史数据库中如果存在仅大小写不同的重复邮箱，密码重置会安全失败并要求人工去重；这是有意的失败关闭策略。
- Gemini 音频 token 是 provider 未返回 usage 时的估算；异常 MIME 参数、无效 Base64 或超出合理采样范围会忽略音频而不是猜测计费。
- 顶层联合 schema 扁平化会扩大部分分支约束；仅用于绕过 Anthropic 不接受顶层联合的限制，嵌套联合保持原语义。
- 匿名查询不再触发用户 ID 0 的缓存或数据库读取，依赖该副作用的非公开代码会被测试揭示。
