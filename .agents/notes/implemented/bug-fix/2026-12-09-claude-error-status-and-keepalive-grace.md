# Agent Note: Claude 错误类型、本地错误状态与流式首包宽限

Status: implemented

部分替代[流式等待保活与下游交付诊断](2026-11-18-stream-wait-continuity.md)中“首次心跳约1秒”的取值；该篇的5秒持续间隔、诊断、协议与重放门槛保持。

[系统前缀缓存亲和、Claude 思考签名自愈开关与 Messages 错误契约](../feature/2026-12-31-gateway-cache-affinity-signature-switch-and-claude-errors.md)部分替代本篇中“本地 `ErrorTypeNewAPIError` 保留 `new_api_error`”的子决定，将本地 Claude 错误统一映射至 8 种标准类型并补齐 `/v1/messages` 中间件错误信封；本篇的 3 秒流式宽限、上游 5xx 不降级规则、校验 400 与无渠道 503 保持。

## Problem

Anthropic 的 400 错误体只有 `type: "invalid_request_error"`，没有 `code`。通用错误解析把它保存为 OpenAI 形态后，`ToClaudeError()` 用 `fmt.Sprintf("%v", Code)` 生成 Claude `type`，结果是 `"<nil>"`。流式请求的首次心跳在1秒后提交 HTTP 200，之后的失败只能写成 SSE `error` 事件；下游中转和客户端无法识别 `"<nil>"`，按500处理。

本地错误也有同类问题。`types.NewError` 默认状态为500：请求解析/校验失败近7天15次返回500；本地敏感词拦截近7天682次返回500，其中676次命中未配置时的默认占位敏感词；无可用渠道同样返回500，与真实内部/数据库错误混在一起。

最近24小时全站 `is_stream=1, status_code=400` 共3,463条，其中1,569条已被首次心跳转为 HTTP 200 SSE。按失败耗时分布（原生400 / 已转200）：`<1s` 1843/11、`1-2s` 50/753、`2-3s` 1/290、`3-4s` 0/128、`4-5s` 0/71、`>=5s` 0/316。历史样本中有调用方约在4秒静默时断开。

## Decision

对上游错误（`ErrorTypeOpenAIError` 与 `ErrorTypeClaudeError`），`ToClaudeError()` 只输出8种标准 Anthropic 错误类型：`invalid_request_error`、`authentication_error`、`permission_error`、`not_found_error`、`request_too_large`、`rate_limit_error`、`api_error`、`overloaded_error`。OpenAI 形态先取规范化后的标准 `Type`，再取字符串或 `ErrorCode` 形式的标准 `Code`；Claude 形态取规范化后的标准 `type`。HTTP 状态≥500时只接受 `api_error` 与 `overloaded_error`，错误体里的4xx类型（如 `invalid_request_error`、`permission_error`、`rate_limit_error`）被忽略，5xx永不降为4xx。`upstream_error`、`openai_error`、`new_api_error`、`"<nil>"`（含前后空白、不分大小写）、空值、供应商私有类型及被忽略的4xx类型按返回状态映射：400/401/403/404/413/429/529 对应各自类型，其他4xx为 `invalid_request_error`，5xx、0及其他状态为 `api_error`。本地 `ErrorTypeNewAPIError` 不受此约束，保留既有的 `new_api_error`；任何分支得到空值或 `<nil>` 时按状态兜底。只改写 Claude 输出副本：`RelayError`、`ToOpenAIError()`、错误码和消息不变。

`resolveClaudeErrorStatusCode()` 只在上游 HTTP 状态不可用（流内200）时按类型推断，新增 `not_found_error → 404`、`request_too_large → 413`。真实4xx/5xx状态优先，不增加宽泛的消息子串匹配。

`helper.GetAndValidateRequest` 失败（请求体过大仍为413）对所有中继格式返回400与 skip-retry，并入原 Decisions 分支。校验器已返回的 typed `*types.NewAPIError`（输出预算的 `max_tokens_exceeded`、`bad_request_body`、`read_request_body_failed` 等，均为每次新建的实例）原样保留错误码、cause 与 `param`，只把状态为0或旧默认500的实例（Rerank/Embedding 仍用 `types.NewError`）改为400；其他错误包装为 `invalid_request`。本地敏感词拦截返回400 `sensitive_words_detected` 与 skip-retry，错误不再依赖一个为 nil 的 `err`；客户端消息仍是错误码文本，组健康继续通过 `ExcludeUserError` 排除，失败日志分类仍为 `content_policy`。Ali TTS 的敏感词拒绝原本就是400 `invalid_request`，不改。

无可用渠道返回503 `get_channel_failed`：重试选路 `可用渠道不存在（retry）`、容量选路 `可用渠道不存在（capacity）`、固定渠道容量申请及分发设置中的 `channel is nil`。渠道查询返回 `err` 的分支保持500，用于区分真实内部/数据库错误。`ClassifyFailure` 对 `get_channel_failed` 仍归为服务失败。

请求级保活首次心跳等待 `min(period, initialStreamPingDelay)`，`DefaultInitialStreamPingDelay = 3s`；持续间隔仍由 `NormalizeStreamPingInterval` 限制在 `MaxPingInterval = 5s` 内。间隔小于3秒的配置仍按间隔触发首次心跳。按上述24小时样本，1-3秒内被转为200的1,043条（66.5%）在3秒宽限下可直接返回原生400，3秒仍低于历史4秒断开点。

## Existing capability and notes audit

- [流式等待保活与下游交付诊断](2026-11-18-stream-wait-continuity.md)：部分替代。只改首次心跳宽限，旧篇顶部已加互链提示，其 `## Decision` 保留原文。
- [流式交付生命周期](2026-10-24-stream-delivery-lifecycle.md)：相邻。writer 交接、join 与回收逻辑不变。
- [DeepSeek 心跳后补救](2026-10-25-deepseek-heartbeat-adjustment.md)、[响应头超时切换](2026-11-15-header-timeout-failover.md)、[Claude 拒绝换渠道](../feature/2026-11-22-claude-refusal-channel-retry.md)：相邻。宽限变长只会让更多请求停在“未提交”状态，纯保活证据和重放门槛不变。
- [组健康结果计量](2026-10-22-group-health-outcome-accounting.md)：相邻。敏感词通过显式排除计入用户错误，与状态码无关。
- [Gemini 向量输入校验](2026-10-24-gemini-embedding-input-validation.md)：相邻。内部 typed 400 仍可通过 `errors.As` 取得，返回状态与错误码不变。
- [模型输出上限在预扣前校验](2026-12-03-verified-output-limit.md)：相邻。直接进入 Relay 的输出预算错误仍是400 `max_tokens_exceeded`/`bad_request_body`，OpenAI 形态带 `invalid_request_error` 与 `param`，失败分类为 `user_request`，失败日志保留专用提示；统一校验状态时保留这一 typed 错误，不重新包装。
- [VM 动态容量](../feature/2026-11-04-vm2api-dynamic-channel-capacity.md)：相邻。容量满载错误原本就是429/503。
- 其他命中（K3 完整性、上游能力切换、空输出、Claude 采样、DeepSeek 历史思考、Claude 自适应补救、取消诊断、回退健康闭环）只涉及关键词，各自决定保持；没有完全吸收或过时提案。
- 本批没有读取或修改 `setting/sensitive.go`。默认占位敏感词仍会在未配置时启用，需要另行处理；本批只修正其拦截后的状态码。

## Alternatives considered

- **保持1秒，只修错误类型**：改动最小，而且标准 `type` 已能让下游正确分类。但流内错误仍会丢失 HTTP 状态和 Retry-After，会被 SDK 当作200响应处理；1,043条可恢复原生状态的请求也得不到改善。放弃。
- **4秒或更长宽限**：可以再多救回128条（3-4秒）。但会贴近或超过历史4秒断开点，对断连的伤害大于收益。放弃。
- **首次心跳前缓冲错误、提交后改写状态**：HTTP 状态一旦提交就无法改写，因此不可行。
- **本地 `new_api_error` 也按状态映射**：能进一步统一 Claude 语义。但这会改变所有本地错误的既有类型，影响依赖该值的客户端和监控；本地错误大多在宽限内以原生状态返回，HTTP 状态已有权威性。本批保留，留待有证据时再改。
- **把所有 `get_channel_failed` 都改为503**：写法统一。但渠道查询返回 err 时可能是数据库或内部异常，改成503会掩盖服务端故障。只改“确实没有渠道”的分支。

## Verification

- `types/error_claude_test.go` 覆盖 Anthropic 无 code 400、标准 type/code 优先、规范化、占位与 `"<nil>"`、供应商类型按 404/413/429/529/422 映射、上游500/503/0保持 `api_error`、无 RelayError、Claude 透传与本地 `new_api_error`；序列化结果不含 `<nil>`。OpenAI 形态保持原值。另覆盖 status 500/502/503/529 下 OpenAI 形态 type/code/typed code 与 Claude 形态 type 携带 `invalid_request_error`/`permission_error`/`rate_limit_error` 时回退 `api_error`（529为 `overloaded_error`），以及 `WithClaudeError` 传入 `""`、`" <nil> "`、`new_api_error`、`" Overloaded_Error "`、私有类型时的映射，并断言 `RelayError` 与 `ToOpenAIError().Type` 保留原始值。
- `relay/channel/claude/relay_claude_capacity_test.go` 覆盖 `not_found_error`/`request_too_large` 在流内200下的映射，真实500/503优先，`api_error` 不因消息含 invalid 改判。`relay_claude_test.go` 的 `mystery_error` 仍由 `ToOpenAIError()` 原样输出。
- `relay/helper/stream_keepalive_initial_delay_test.go` 固定3秒常量、低于4秒且不改变5秒持续间隔；实际计时验证间隔≥宽限时首个心跳等待宽限，间隔<宽限时按间隔触发。真实 HTTP 首帧测试缩短宽限，验证旧超大间隔不会推迟首帧。另验证未规范化的 period≤0 与宽限≤0 时首次等待回退默认值而非立即触发。
- `controller/relay_keepalive_test.go` 的校验失败用例改为断言原生 JSON 400、不含 ping 和 `<nil>`；它原先锁定的500正是本次修正的错误映射。
- `controller/relay_request_validation_status_test.go` 经 `controller.Relay` 覆盖 Chat `max_tokens`/`max_completion_tokens`、Responses `max_output_tokens` 超限与重复预算字段：HTTP 400、`error.type == "invalid_request_error"`、`error.param`、错误码 `max_tokens_exceeded`/`bad_request_body`、`OutputTokenParamError()` 非空、`FailureUserRequest` 与 skip-retry 均保留；普通校验失败（缺 model、Claude 缺 messages、Rerank 旧默认500）返回400 `invalid_request`。临时关闭 typed 保留分支后，前4个用例失败。
- 2026-12-09 定向返工后本地执行：`go test -race -count=1 ./types/... ./relay/channel/claude/... ./middleware/...` 通过；`./relay/helper/...` 在 race 下跳过 `TestStreamScannerHandler` 通过、不开 race 全量通过（该用例的 race 源于并行测试改写全局设置，在当前 HEAD 干净 worktree 可复现，堆栈不经过本批改动文件）；`go test -race -count=1 ./controller/...` 首轮一次失败，输出被截断未能定位用例，随后3次全量重跑均通过，本批触及的 controller 用例在 race 下 `-count=5` 通过；`go vet`（上述五组包）、`GOPROXY=off go build .` 与 `make verify-notes` 通过。`./service/...` 在 race 下存在既有的全局 `common.RedisEnabled` 竞态：`service/log_export_test.go:19` 写入、`service/image_billing_test.go:174` 退款协程读取，本轮复现为 `TestLogExportLock` 失败，堆栈不经过本批改动文件，不开 race 时通过。首轮另测 `./relay/` 在 race 下通过，`./relay/channel/openai/...` 在 race 下因 `relay_responses_test.go` 等改写全局设置失败、不开 race 通过，本轮未改动相关路径。生产效果需在受保护部署后按相同窗口和口径复核。

## Consequences

- **收益**：Claude 下游不再收到 `"<nil>"` 或占位类型，流内错误也能分类为正确的4xx/5xx；参数错误、敏感词拦截与无可用渠道返回可操作的状态，不再与真实500混淆；多数快速失败的流式400保留原生 HTTP 状态。
- **代价与已知上限**：所有启用保活的流式请求，首次心跳最多晚2秒；在3-4秒静默断开的调用方将失去这一段的心跳覆盖。3秒以上的400仍以 SSE 错误返回。本地 Claude 错误仍是 `new_api_error`：若请求在3秒心跳提交 HTTP 200 之后才命中本地错误，SSE `error` 帧的 `type` 仍为 `new_api_error`，下游只能按该值或消息分类。默认占位敏感词仍会继续拦截，只是改为400。若部署后3-4秒的断连率上升，或下游仍因类型误判5xx，需要重新评估本决定。
