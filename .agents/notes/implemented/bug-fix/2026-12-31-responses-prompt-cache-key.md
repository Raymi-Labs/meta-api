# Agent Note: 无状态 Responses 工具续接缺少稳定缓存键

Status: implemented

## Problem

生产兼容性复测中，省略 prompt_cache_key 的无状态工具调用偶发推理项被移除。成对测试里同一轮复用键时 15/15 次保留，省略时 2/15 次保留。另一批省略键时有 14/15 次保留。观察不能证明因果。原有亲和只决定网关的渠道选择，供应商收不到网关内部的会话标识。

## Decision

[Chat 的独立补键规则](2026-12-31-chat-prompt-cache-key.md)复用精确匹配和会话处理，不扩大本选项的授权范围。

[Root 配置接口](../../../../router/api-router.go)的 `PUT /api/option/` 接收 `ResponsesPromptCacheKeyRules`。`value` 为 JSON 数组的字符串形式，每条规则同时指定 `token_id`、`channel_ids`、`group` 和 `model`。下列是虚构示例，部署值仅存在受管环境。

```json
[{"token_id":7,"channel_ids":[41,42],"group":"group A","model":"gpt-5"}]
```

- [选项保存与重载](../../../../model/option.go)按相同顺序串行处理整组规则。只有数据库写入成功才发布[精确匹配表](../../../../model/responses_prompt_cache_key.go)，无规则或读取到格式错误的记录时关闭。数据库读取失败时沿用现有配置。关闭时将规则设为 `[]`，无需重启。未配置时默认关闭，旧版忽略此选项。
- [OpenAI 适配器](../../../../relay/channel/openai/adaptor.go)只处理原生 `/v1/responses` 的出站副本，[补参逻辑](../../../../service/responses_prompt_cache_key.go)根据鉴权后的令牌 ID、最终选中分组、请求模型及当前尝试的渠道 ID 判断。每次换渠重新检查。客户端显式键（含空值）、请求体透传、渠道测试、异名模型映射、Chat 和 compact 均不补参。已有渠道参数覆盖仍最后执行。
- 按[会话标识与首轮规范化](../../../../service/channel_affinity_prefix.go)优先读取会话头、`conversation`、`metadata.session_id` 和 `metadata.conversation_id`。无会话标识且未使用 `previous_response_id` 时，只取首条用户输入的文本指纹，忽略系统开场和后续工具项。首轮有效文本不足 64 字节时跳过。复用既有 8192 字节前缀上限。HMAC 绑定令牌、分组、模型、来源与会话种子。允许同一规则内的多个渠道在故障回退时使用稳定值。
- [管理员诊断](../../../../service/log_info_generate.go)仅在发起补参的尝试上记录 `admin_info.responses_prompt_cache_key_source`，取值 `session` 或 `first_user`。客户端请求诊断保持原始语义，补参没有写回原请求。不会改选路、计费公式或对上游推理项及错误的处理。

## Existing notes audit

[渠道亲和与续聊](../../implemented/feature/2026-12-29-channel-affinity-reliability-and-coverage.md)与[共享系统前缀](../../implemented/feature/2026-12-31-gateway-cache-affinity-signature-switch-and-claude-errors.md)均部分重叠，保留内部选路规则。共享系统提示可以作为渠道亲和线索，单独用作上游会话键会合并许多独立用户请求。

## Alternatives considered

- 渠道参数覆盖可立即设置固定值，但会混用同渠道的不同客户及会话。
- 要求所有调用方传值最准确，现有无状态客户端难以统一升级。
- 使用整个请求体或每轮随机值容易隔离请求，但工具结果、历史和流式开关变化后键会改变。

## Consequences

无状态客户端追加函数调用和工具结果时可使用与首轮一致的缓存键。没有会话 ID 时，同一令牌下相同的开场内容可能共享键，首条输入被截断、重写或缺失则可能失去连续性。补参改变上游所见的请求字段，要求完全原样转发的链路应关闭规则。上游是否采用该键、命中缓存或保留推理项仍需独立实测。

## Verification

[出站请求测试](../../../../relay/responses_prompt_cache_key_test.go)通过模拟上游核对流式首轮、非流式续接、切换渠道、原始推理与工具项、显式键、隔离及禁用路径。[选项测试](../../../../model/responses_prompt_cache_key_test.go)覆盖无效输入、关闭、并发读取与写入失败。另在隔离 MySQL 8.0.46、`utf8mb4_unicode_ci` 与同结构 options 表验证启用、重载和撤销。未使用生产客户凭据发起验收请求。
