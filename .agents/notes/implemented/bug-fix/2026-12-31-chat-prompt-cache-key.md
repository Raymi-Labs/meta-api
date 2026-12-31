# Agent Note: Chat 重复长前缀的上游缓存键

Status: implemented

## Problem

一批 Chat 缓存测试的 18 个热请求都选回原渠道，仅 1 个报告读取。[渠道亲和](../../implemented/feature/2026-12-31-gateway-cache-affinity-signature-switch-and-claude-errors.md)已经识别长前缀，但上游收不到这个选路信号。[Responses 补键](../../implemented/bug-fix/2026-12-31-responses-prompt-cache-key.md)按入口限定，直接扩大旧规则会改变其他客户的请求。

## Decision

Root 通过 [PUT /api/option/](../../../../router/api-router.go) 单独维护 `ChatPromptCacheKeyRules`。选项值是 JSON 数组的字符串表示，以下为虚构示例。

```json
[{"token_id":7,"channel_ids":[41,42],"group":"group A","model":"gpt-5"}]
```

- 与 Responses 共用[规则解析与精确匹配](../../../../model/responses_prompt_cache_key.go)及[保存、重载锁](../../../../model/option.go)。两个选项独立生效，缺省、删除或加载非法配置时仅关闭相应入口。写入 `[]` 可热停用。
- [Chat 转发](../../../../relay/compatible_handler.go)每次选定渠道后在出站副本上[补键](../../../../service/chat_prompt_cache_key.go)，覆盖 JSON、SSE 和 [Chat 转 Responses](../../../../service/openaicompat/chat_to_responses.go)。仅处理普通 `/v1/chat/completions` 的 OpenAI 和 Azure 类型渠道。令牌 ID、实际分组、请求模型与渠道 ID 须全部匹配。已有字段含空字符串、null，渠道测试、透传和异名映射均跳过。管理员配置的参数覆盖仍在后面执行。
- 首选会话头，其次尝试 metadata 的 session_id 或 conversation_id、顶层会话字段或 conversation.id。无会话时从规范化的连续 system/developer 消息取前 2048 字节。开场较短时保留它并要求首条用户文本达到 2048 字节，只取其前 2048 字节。复用[内容规范化与显式缓存断点](../../../../service/channel_affinity_prefix.go)，摘要窗口内含媒体时跳过。
- HMAC 区分入口、令牌、实际分组、模型和来源。同一范围内换渠、追加轮次或修改窗口后的文本仍复用键。[管理员诊断](../../../../service/log_info_generate.go)仅记 `admin_info.chat_prompt_cache_key_source`，取值为 `session`、`system_prefix` 或 `first_user`。

## Existing notes audit

[Responses 的工具续接](2026-12-31-responses-prompt-cache-key.md)沿用原有优先级、最低长度和 HMAC 输入。Chat 面向重复长前缀的缓存访问，使用独立的入口和长度条件。[已有亲和规则](../feature/2026-12-31-gateway-cache-affinity-signature-switch-and-claude-errors.md)继续负责内部选路。

## Alternatives considered

固定渠道参数可以立即使用，却会混用多个令牌和前缀。整包哈希区分度高，但切换流式、追加历史或工具结果会改变键。给原 Responses 规则增加默认入口可减少配置量，旧授权却会意外扩到 Chat。

## Consequences

同一令牌下共享长开场的请求可能复用键。未提供可信会话信息且前缀不足时维持原请求。网关不改变路由或计费，实际命中仍取决于上游的缓存与调度。

## Verification

[模拟上游](../../../../relay/chat_prompt_cache_key_test.go)检查出站值、前缀、客户端值、隔离及换渠。[选项测试](../../../../model/responses_prompt_cache_key_test.go)覆盖两个开关的独立性、无效数据、并发与写入失败。另在隔离 MySQL 8.0.46 的同结构 options 表及 utf8mb4_unicode_ci 下验证重载、写入保护和回退。合成请求经过鉴权、分发与用量日志验证，未发送真实模型请求。
