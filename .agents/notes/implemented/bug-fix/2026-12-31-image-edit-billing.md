# Agent Note: 图片编辑表单与阶梯计费共用尺寸

Status: implemented

## Problem

图片编辑已解析 multipart 表单，通用表达式却只读取 JSON。尺寸和数量都缺失时可能先命中预览价，出站预留补上 n 后反而命中不支持的尺寸。

## Decision

[表单校验](../../../../relay/helper/valid_request.go)拒绝重复计价字段，允许多张参考图。[计费输入](../../../../relay/helper/billing_expr_request.go)从已解析的图片编辑请求提取 size、quality、数值 n 和 output_format，不引入文件、提示词或自报的内部计量。已有快照优先，预估、逐次预留和按实际张数结算共用同一尺寸。JSON 仍读原始正文。

## Existing notes audit

[图片输入输出计价](../../implemented/feature/2026-10-31-image-input-output-pricing.md)限定阿里专用计量，[图片 Token](../../implemented/bug-fix/2026-11-29-image-token-catalog.md)处理 H3 用量，[Grok 端点](../../implemented/bug-fix/2026-12-23-grok-image-chat-endpoint.md)处理选渠。视频快照、工作台默认值和工单附件不负责图片编辑计费。未找到持有此表单契约的提案。

## Alternatives considered

- 修改单一型号的预览价或缺省按 1K 收费虽可绕过负值，但高分辨率请求会少扣，非法尺寸也可能放行。
- 整个表单转 JSON 支持任意字段，但会引入无关素材、重复值与数值类型歧义。复用已解析字段即可，不再次解析文件。

## Consequences

尺寸校验提前到预估阶段；图片编辑明确命中负值 `unsupported_size` 时返回 400 和可读的尺寸提示，不把其他计价异常归为用户错误。重复的 size、quality、output_format 和原有 n、parameters 均拒绝，不从多个值中猜测计价依据。新增表单计费字段须显式加入投影，不自动接受任意参数。渠道权限、上游能力和售价不变。

## Verification

[正式路由回归](../../../../router/image_edit_billing_test.go)使用本地模拟上游和隔离钱包。修复前双图 1376x768 复现 400，修复后按单张 1K 结算；覆盖 JSON 双图、默认数量、2K 部分返回、无效或缺失尺寸零出站与零消费。另用公开价表的完整表达式对照旧版和修复版，1K、2K、4K、8K 各抽一个尺寸通过。定向竞态检测通过。模拟结果不表示线上已发布或已实付出图。
