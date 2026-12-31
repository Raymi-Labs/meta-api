# Agent Note: 系统前缀缓存亲和、Claude 思考签名自愈开关与 Messages 错误契约

Status: implemented

[Responses 出站缓存键补全](../bug-fix/2026-12-31-responses-prompt-cache-key.md)复用会话识别工具，按独立的精确范围开关生效。此处的亲和规则仅决定网关内部选路。

部分替代[Claude 错误类型、本地错误状态与流式首包宽限](../bug-fix/2026-12-09-claude-error-status-and-keepalive-grace.md)中“本地 `ErrorTypeNewAPIError` 保留 `new_api_error`”的子决定；该篇的 3 秒流式首包宽限、上游 5xx 不降级规则、请求校验 400 与无渠道 503 保持。

## Problem

生产排查（Claude 基准评测密钥及多渠道路由审计）暴露了网关在 Claude 兼容与提示词缓存场景下的三类共性问题：

1. **尾部变化请求缓存穿透**：无显式会话头/字段的客户端（如评测套件、共享大系统提示词的批处理或独立对话）携带相同的大段 `system`（或带 `cache_control` 断点的静态前缀），但每轮 `messages[0]` 用户问题不同。原有 `promptPrefixFingerprint` 仅对首条用户消息哈希并忽略 `system`，导致同类请求在不同渠道间散落并重复支付多倍 Prompt Cache 写入费。
2. **思考签名自愈不可按场景关闭**：原有实现中，只要非透传 Anthropic 渠道遇到无效 `thinking.signature` 拒绝，网关即静默剥离历史 `thinking` 块并同渠道重试返回 HTTP 200。线上多中转号池确实强依赖该兜底（近期单实例触发超千次），默认行为不能直接关闭；但面向官方/直连或严格协议校验渠道时，运营无法在不开启整包透传的前提下关闭有损自愈、直接暴露上游 400 错误。
3. **`/v1/messages` 本地与中间件错误偏离 Anthropic 规范**：此前 `ToClaudeError()` 对本地 `ErrorTypeNewAPIError` 保留了 `"new_api_error"`，且鉴权、限流、分发、输出预算预检、请求体超限、系统过载、异常恢复与未匹配路由在 `/v1/messages` 上返回 OpenAI 风格错误体（缺少顶层 `"type":"error"`，或携带非标准错误类型 `"new_api_error"` / `"new_api_panic"` / `"rate_limited"`）。严格按 Anthropic 规范解析错误信封与 8 种标准错误类型的 SDK/评测会直接判契约失败。

## Existing capability and notes audit

已核对 `.agents/notes/` 活跃笔记与代码入口，并完成互链：

- [按会话绑定与准入校验](2026-12-29-channel-affinity-reliability-and-coverage.md)（部分重叠，已互链）：延续其“显式会话标识与自动会话头优先于 `prompt_prefix`”的层级、令牌/用户隔离、版本化临时绑定与回退开关边界；本篇在 [service/channel_affinity_prefix.go](../../../../service/channel_affinity_prefix.go) 之上扩展大前缀指纹规则，不改写旧篇决定。
- [保留活跃会话的渠道绑定并处理 Claude 中转签名拒绝](../bug-fix/2026-12-18-claude-thinking-signature-affinity-and-heal.md)与[回答前的中转和流内拒绝](../bug-fix/2026-12-23-claude-initial-signature-rejection.md)（部分重叠，已互链）：保留既有签名匹配、出站历史核验、非空助手内容检查、纯保活证据与单次重放边界，仅在其入口新增全局布尔开关与渠道三态覆盖（透传模式下仍强制禁用）。
- [Claude 错误类型、本地错误状态与流式首包宽限](../bug-fix/2026-12-09-claude-error-status-and-keepalive-grace.md)（部分取代本地 `new_api_error` 保留决定，已互链）：该篇因当时缺乏证据暂未映射本地错误；本篇在确认 Anthropic 错误契约验收失败后，将本地 Claude wire 错误统一映射至 8 种标准类型并补齐 `/v1/messages` 中间件信封。

## Decision

1. **系统/缓存前缀优先的 Prompt Prefix 亲和**：
   - [service/channel_affinity_prefix.go](../../../../service/channel_affinity_prefix.go) 的 `promptPrefixFingerprint` 在显式 Gemini `cachedContent`（`gcache:`）之后、首条用户消息（`pfx:`）之前，优先尝试大前缀提取（阈值 `minCachedSystemPrefixBytes = 2048` 字节，受 `maxAffinityPrefixHashBytes = 8192` 上限约束，继续按令牌/用户作用域隔离）：
     - 系统前缀（`syspfx:<scope>:<hex24>`）：覆盖 Anthropic 顶层 `system`（字符串或数组；数组存在 `cache_control` 断点时仅哈希至最后一个带 `cache_control` 的块，自动忽略其后动态系统块）、OpenAI Chat 开头连续 `system`/`developer` 消息（尊重消息级与内容块级 `cache_control` 断点）、OpenAI Responses `instructions` 及开头 `system`/`developer` 输入项、Gemini `systemInstruction` / `system_instruction`。两种 Gemini 字段在短前缀回退时也等价。只识别非空字符串类型的 `cache_control.type` 与字符串文本。连续系统消息用两遍扫描定位最后一个断点并截取，避免为每个消息保留一份解析结果。
     - 用户前置缓存块（`upfx:<scope>:<hex24>`）：若系统前缀不足 2048 字节，检查首条用户消息内容数组是否显式以 `cache_control` 切分出前置缓存块与尾部动态块（`0 <= lastCachedIdx < len-1` 且前置块达 2048 字节）。单块或末尾滚动 `cache_control` 继续走 `pfx:`，保持多轮对话稳定。
     - 其余短动态系统提示词与普通对话继续回落到原有 `pfx:` 首条用户消息逻辑。
   - [service/channel_affinity.go](../../../../service/channel_affinity.go) 中显式规则源与自动会话头/字段仍严格优先于 `prompt_prefix`。

2. **全局与渠道级 Claude 思考签名自愈开关**：
   - [setting/model_setting/claude.go](../../../../setting/model_setting/claude.go) 的 `ClaudeSettings` 新增 `ThinkingSignatureHealEnabled bool`（JSON 键 `thinking_signature_heal_enabled`，配置键 `claude.thinking_signature_heal_enabled`，默认 `true`），由[选项接口](../../../../controller/option.go)调用[选项模型](../../../../model/option.go)校验和规范化。单次写入使用 GORM upsert，与同步加载串行，避免较早的数据库读覆盖新保存的值。非法存量值保留上次有效设置。[配置管理器](../../../../setting/config/config.go)为热更新、批量加载、导出及自愈判定共用读写锁，保存回调在快照完成并释放锁后执行，允许回调再发布选项。
   - [dto/channel_settings.go](../../../../dto/channel_settings.go) 的 `ChannelSettings` 新增 `ClaudeThinkingSignatureHealMode CapabilityMode`（JSON 键 `claude_thinking_signature_heal_mode,omitempty`，取值 `inherit`/`enabled`/`disabled`，默认 `inherit`），接入 `ChannelSettings.Validate()`。
   - [relay/claude_thinking_signature_heal.go](../../../../relay/claude_thinking_signature_heal.go) 由 `isClaudeThinkingSignatureHealEnabled(info)` 统一门控：全局或渠道请求体透传开启时始终返回 `false`；否则渠道 `enabled`/`disabled` 覆盖全局，`inherit`/空值读取 `claude.thinking_signature_heal_enabled`。关闭后不剥离思考块、不重试，直接将上游签名拒绝交由既有 Claude 错误处理返回 HTTP 400。
   - 前端在「模型设置 → Claude 设置」（[ModelSetting.jsx](../../../../web/src/components/settings/ModelSetting.jsx)、[SettingClaudeModel.jsx](../../../../web/src/pages/Setting/Model/SettingClaudeModel.jsx)）提供全局开关，在 Anthropic（`type === 14`）渠道编辑器的「渠道额外设置」（[ChannelExtraSection.jsx](../../../../web/src/components/table/channels/modals/editor/ChannelExtraSection.jsx)、[EditChannelModal.jsx](../../../../web/src/components/table/channels/modals/EditChannelModal.jsx)、[loadChannelDetails.js](../../../../web/src/components/table/channels/modals/editor/loadChannelDetails.js)、[submitChannelForm.js](../../../../web/src/components/table/channels/modals/editor/submitChannelForm.js)、[channelEditorHandlers.js](../../../../web/src/components/table/channels/modals/editor/channelEditorHandlers.js)、[channelEditorHelpers.js](../../../../web/src/components/table/channels/modals/editor/channelEditorHelpers.js)）提供三态覆盖，并同步 17 种站点语言的开关说明与三态选项。选项接口返回 HTTP 200 时仍须检查每项的 `success`，避免将部分保存失败显示为成功。

3. **Anthropic `/v1/messages` 错误契约统一**：
   - [types/error.go](../../../../types/error.go) 导出 `ClaudeErrorTypeForStatus(statusCode int) string`，并将 `ToClaudeError()` 的 `default`（含本地 `ErrorTypeNewAPIError`）分支统一为 `upstreamClaudeErrorType(e.StatusCode, string(e.errorCode), string(e.errorType))`，确保所有面向 Claude 的 wire 错误仅输出 8 种官方标准类型（且 5xx 永不降级为 4xx 类型），空消息兜底为标准类型名；`ToOpenAIError()`、内部 `errorType`/`errorCode` 与失败日志字段保持不变。
   - [middleware/utils.go](../../../../middleware/utils.go) 导出 `IsClaudeMessagesRequest(c)`（精确匹配 `/v1/messages` 与 `/v1/messages/` 前缀）及 `writeRelayMiddlewareError`，覆盖 [middleware/utils.go](../../../../middleware/utils.go)（`abortWithOpenAiMessage` 与 `abortWithRequestBodyTooLarge` 413→`request_too_large`）、[middleware/distributor.go](../../../../middleware/distributor.go)（输出预算预检）、[middleware/performance.go](../../../../middleware/performance.go)（系统过载补齐顶层 `"type":"error"`）、[middleware/request_failure_log.go](../../../../middleware/request_failure_log.go)（中继 panic 恢复）、[middleware/recover.go](../../../../middleware/recover.go)（通用/中继 panic 恢复）、[middleware/rate-limit.go](../../../../middleware/rate-limit.go)（`abortWithRateLimit` 429→`rate_limit_error`）、[middleware/gzip.go](../../../../middleware/gzip.go)（非法 gzip 400→`invalid_request_error`）与 [controller/relay.go](../../../../controller/relay.go)（`RelayNotFound` 404→`not_found_error`）。非 `/v1/messages` 路径继续输出既有 OpenAI 格式。
   - [原生 Claude 响应解析](../../../../relay/channel/claude/relay-claude.go)在 HTTP 200 和 SSE 中识别缺少嵌套类型的错误，避免将原始错误当作成功响应发送。两处本地请求体超限均映射为 `request_too_large`。[前端分离部署](../../../../router/main.go)的未知 Messages 路径也返回 404，避免将查询参数重定向到前端。中间件的内部故障在客户端隐藏数据库、Redis 与 panic 细节。已开 SSE 的 panic 通过原有事件写入器返回，已完成的响应不追加 JSON。
   - 原生 `/v1/messages` 严格对齐 Anthropic 必填参数规范：[请求校验](../../../../relay/helper/valid_request.go)使用可复用请求体存储解码 `ClaudeRequest`，缺失/`null` 的 `max_tokens` 返回 400 `max_tokens: Field required`，`max_tokens: 0` 返回 400 `max_tokens: Input should be greater than or equal to 1`；[ClaudeHelper](../../../../relay/claude_handler.go) 移除原生 `/v1/messages` 上 `request.MaxTokens == 0` 时静默回填 `claude.default_max_tokens` 的逻辑并作为纵深校验返回 400 `invalid_request`（`skipRetry`）。OpenAI `/v1/chat/completions` 转 Claude（[relay-claude.go](../../../../relay/channel/claude/relay-claude.go)）继续保留 `claude.default_max_tokens` 缺省回填。

## Alternatives considered

- 单独锁住选项表可避免同步选项时的部分竞态，但无法覆盖配置管理器直接加载与导出，且将保存回调放在读锁中会阻塞同一管理器的写入。自愈判定直接读取同一把配置锁下的两个布尔字段，避免访问模型默认令牌数映射。

- **将所有 `system`（不论长度）直接纳入首轮指纹**：实现最简单，但会把携带短动态 `system`（如含时间戳的几十字节提示词）的同会话多轮拆成不同键，破坏既有会话粘性与 `TestPromptPrefixFingerprintStabilityAndIsolation`。2048 字节门槛叠加 `cache_control` 截断尾部动态块可兼顾尾部变化缓存复用与短动态系统提示词稳定。
- **默认全局关闭 Claude 思考签名自愈**：可直接消除静默剥块行为，但会冲击当前强依赖该兜底的多中转号池线上可用性。保留默认开启并提供全局 + 单渠道三态覆盖，既向后兼容又能对直连/严审渠道精确关闭。
- **仅改 `ToClaudeError()`，不动中间件**：改动面最小，但鉴权 401/403、限流 429、分发 400/404/410/503、请求体超限 413、系统过载 503、非法 gzip 400、panic 500 及未匹配路由 404 均在进入 `controller.Relay` 之前中止响应，仍会返回非 Anthropic 信封。
- **仅删 `ClaudeHelper` 自动补 `max_tokens`，不在网关预检**：若后端接的是会自动补 `max_tokens` 的中转或非 Anthropic 渠道，缺失 `max_tokens` 的请求仍会返回 HTTP 200，且白白消耗一次上游请求与预扣；在 `GetAndValidateClaudeRequest` 直接按 Anthropic 规范返回 400 `invalid_request_error` 并保留 OpenAI Chat→Claude 的缺省回填，可保证全渠道一致且零上游开销。

## Verification

签名回传、递增对话及缓存空闲复测见[Claude 渠道准入复测](../testing/2026-12-31-claude-channel-acceptance.md)。

本地 SQLite、内存缓存与模拟上游验证（不含生产真实流量）：

- `GOMAXPROCS=2 go test -race -p 2 -count=1 ./types ./dto ./setting/... ./middleware` 全包通过；定向 `-race` 回归 `./relay`（`TestStripThinking|TestTryHealClaude|TestClaude`）、`./service`（`TestPromptPrefix|TestAffinity|TestHeaderAffinity|TestAutoSession|TestResponsesPrevious|TestChannelAffinity`）与 `./controller`（`TestRelayClaudeThinkingSignatureHeal|TestRelayRequestValidationKeepsTypedClientErrors|TestRelayNotFoundUsesAnthropicEnvelopeOnClaudeMessages|TestUpdateOptionClaudeThinkingSignatureHealEnabled`）全部通过（注：全量 `go test -race ./relay` 仍存在既有 `relay/channel_capacity_test.go` 与异步额度通知读取 `common.RedisEnabled` 的无关竞态，堆栈不经过本批改动）。
- 非 race 全包回归 `GOMAXPROCS=2 go test -p 2 -count=1 ./relay ./service ./router ./controller`、`go vet ./types ./dto ./setting/... ./middleware ./relay ./service ./controller ./router` 与 `go build .` 全部通过。
- 新增及更新测试：
  - [service/channel_affinity_system_prefix_test.go](../../../../service/channel_affinity_system_prefix_test.go)：覆盖 Anthropic 字符串/数组/多断点+动态尾块、短缓存块回落、OpenAI Chat/Responses、Gemini、用户前置 `cache_control` 切分与滚动尾块保护、跨令牌隔离及显式会话头优先。
  - [dto/channel_settings_test.go](../../../../dto/channel_settings_test.go)、[relay/claude_thinking_signature_heal_test.go](../../../../relay/claude_thinking_signature_heal_test.go)、[controller/thinking_signature_heal_test.go](../../../../controller/thinking_signature_heal_test.go)、[controller/option_claude_heal_test.go](../../../../controller/option_claude_heal_test.go)：覆盖三态校验、全局/渠道/透传优先级真值表、关闭自愈时返回 400 `invalid_request_error` 不重试、选项布尔校验与默认值导出。
  - [types/error_claude_test.go](../../../../types/error_claude_test.go)、[middleware/claude_error_contract_test.go](../../../../middleware/claude_error_contract_test.go)、[middleware/request_failure_log_test.go](../../../../middleware/request_failure_log_test.go)、[middleware/input_capability_test.go](../../../../middleware/input_capability_test.go)、[middleware/model_retirement_test.go](../../../../middleware/model_retirement_test.go)、[controller/relay_request_validation_status_test.go](../../../../controller/relay_request_validation_status_test.go)：覆盖全部状态码标准类型映射、`/v1/messages` 全中间件与 404 信封、OpenAI 路由不变与失败日志原始 `error_code` 保留。
- 前端与笔记校验：`bun test src/components/table/channels/modals/channelEditorHelpers.test.js`、`node --test src/components/table/channels/modals/channelFormUtils.test.js`、`bun run check:language-resources`（17 语言全部通过）、`bun run build` 与 `make verify-notes` 通过。

审查回归覆盖 `TestClaudeHealConcurrentConfigReload`（修复前用 `-race` 复现）、选项持久化回调与无效存量值、关闭后包装 500 和首帧拒绝、UTF-8 字节边界与无效断点、未标类型的上游失败、panic 后的 SSE、两种前端部署下的鉴权与未匹配路由。补充运行 `go test -race ./relay/channel/claude` 以及路由和模型的定向竞态测试。

原生 `/v1/messages` `max_tokens` 必填回归见 [valid_request_claude_test.go](../../../../relay/helper/valid_request_claude_test.go)、[claude_handler_max_tokens_test.go](../../../../relay/claude_handler_max_tokens_test.go) 与 [relay_request_validation_status_test.go](../../../../controller/relay_request_validation_status_test.go)，覆盖缺失、`null`、`0`、负数/字符串/浮点、空体、无 `Content-Type` 与可复用请求体校验。

## Consequences

[输入计数](./2026-12-31-claude-count-tokens-and-relay-headers.md)复用 Messages 鉴权和错误格式。原生生成必须提供小写 `max_tokens`，计数端点不要求该字段，也不绑定生成会话或触发签名自愈。

- **收益**：
  - 共享大段系统提示词或用户前置 `cache_control` 块的尾部变化请求稳定收敛至同一渠道，避免多渠道轮询放大缓存写入成本。
  - 运维可按全局或单渠道粒度控制 Claude 思考签名自愈：多中转号池继续默认受保护，官方直连/严审渠道可强制关闭并如实返回上游 400。
  - `/v1/messages` 全链路（含鉴权、限流、分发、校验、过载、压缩、异常与 404）严格遵守 Anthropic `{"type":"error","error":{"type":"...","message":"..."}}` 与 8 种标准错误类型，不再输出 `"new_api_error"` 或缺少顶层 `"type"`。
- **代价与已知上限**：
  - 同一令牌下大量无会话标识且共享同一份 ≥ 2048 字节静态 `system` 的高并发请求会优先命中同一亲和渠道，需依赖渠道并发上限在满载时向组内其他渠道分流。
  - 若已有客户端在 `/v1/messages` 上字符串匹配旧的 `"new_api_error"`、`"new_api_panic"` 或 `error.code` 字段，需切换为按 Anthropic 标准 8 类 `error.type` 识别（服务端日志与 OpenAI 端点维持原字段不变）。
  - 原生 `/v1/messages` 请求不再静默代填 `max_tokens`，任何省略或传入 `<= 0` `max_tokens` 的非标客户端会立即收到 HTTP 400 `invalid_request_error`（与官方 Anthropic API 一致）；OpenAI `/v1/chat/completions` 转 Claude 不受影响。
  - 无需数据库迁移。
