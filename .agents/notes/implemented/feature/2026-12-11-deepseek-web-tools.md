# Agent Note: DeepSeek 网页工具代理与按次结算

Status: implemented

## Problem

ChatShare3 需要用 Meta API 令牌调用 DeepSeek 网页搜索和抓取。现有 DeepSeek 专用渠道支持模型推理、原生 Responses 和余额查询，尚无独立网页工具入口。

## Decision

两个 `/v1/tools` POST 复用 TokenAuth、令牌限流、模型请求限流和 Distribute。路径决定虚拟模型，客户 JSON 中的字段不参与内部选路。常规、亲和和指定渠道的候选都经过协议能力检查，DeepSeek 是这两个端点支持的渠道类型。

网关用选中渠道的基址和 Key 提交原始 JSON，由 DeepSeek 验证参数并抓取网页。取得固定价预留后、发起唯一一次上游 HTTP 请求前，在同一选中渠道执行既有并发/RPM 容量准入。拒绝不出站并退预扣，取得的并发名额覆盖响应读取并在所有出口释放。网关不跟随重定向，也不重发 429。常规上游状态、正文、Content-Type 和 Retry-After 原样返回；结构化账号池或无可用渠道错误沿用[错误公开规则](../bug-fix/2026-12-07-account-pool-error-privacy.md)，客户端只见公开原因，管理员诊断保留经脱敏的原始错误。HTTP 200 内的错误对象也不能触发结算，不扫描网页正文查错误词。

模型固定价复用分组和时段倍率，通过 BillingSession 预扣。钱包复用既有原子预留和账本，防止并发请求共用同一余额。Search 要求 `results` 至少含一项带非空标题或网址的结果，空占位不计费，Fetch 以非空白 `content` 为成功。成功记录普通消费日志，`billing_unit` 为 `request`，`deepseek_tool` 区分 `search` 和 `fetch`。失败和空结果走统一退款。普通无限额令牌的扣、退只调整已用量；剩余额度不参与，套餐令牌仍走套餐账本。

[DeepSeek 原生 Responses](../bug-fix/2026-10-18-deepseek-native-responses.md) 继续定义生成请求的协议、适配与历史字段，本篇定义独立工具的选路与账单。关于 DeepSeek 余额和推理后缀的功能地图条目仍指向原实现，独立工具有自己的入口。

## Official API

Search 的 `query` 为 1–128 个 Unicode 字符且不能全为空白，`count` 为 1–50、默认 10，`ori_question` 可空、非空时 1–128 字符，`localization` 默认为空 IP 字符串，`need_content` 默认为 false。计费检查 `results` 中是否有结果项，各项 `content` 可以为空。[网页搜索](https://api-docs.deepseek.com/zh-cn/api/search/)

Fetch 的 `url` 最长 8192 字符，要求带 host 的 HTTP/HTTPS 地址且不能含用户凭据。响应为 `title` 和 Markdown `content`，计费检查正文。[网页抓取](https://api-docs.deepseek.com/zh-cn/api/fetch/)

直接调用每千次成功请求 5 元或 0.75 美元，限 HTTP 200 且有结果。错误采用 OpenAI 格式，`param` 恒为 null。指南列出 400、401、402、403、404、408、413、429、500、504，其中 403 为 Fetch 安全拒绝，404 为 Fetch 未取得可用正文。Search 每账号 100 QPS，Fetch 每账号 25 QPS，Fetch 另有目标域名限速。各 Key 共享账号限额，429 原样转发。[中文指南](https://api-docs.deepseek.com/zh-cn/guides/search/) · [英文指南](https://api-docs.deepseek.com/guides/search/)

## Alternatives considered

- 扩展生成请求的通用 Relay 循环可复用适配器调度，但这些端点没有 model 或 token usage。其结果判定与重试边界独立，使用同一鉴权和选渠链配合专用处理器更直接。
- 成功后再扣费可以省去退款，但余额并发耗尽时会留下已发生的上游成本。调用前用现有账本预留固定价，按结果结算。

## Configuration

1. 在渠道管理编辑 DeepSeek 类型渠道。基址使用 `https://api.deepseek.com`，按现有渠道方式配置 DeepSeek API Key，在可用分组启用 `deepseek-web-search` 和 `deepseek-web-fetch`。列表没有这两个名字时添加为自定义模型。
2. 在「系统设置 → 分组与模型定价设置 → 模型定价设置」为两项选择按次计费，或手动编辑「模型固定价格」中的 `ModelPrice`。以官方美元成本为例，分组与时段倍率均为 1 时，每项为 `0.00075` 美元/次。
3. 如果令牌启用了模型白名单，加入所需工具模型。若用 `DEEPSEEK_WEB_SEARCH_MODEL` 或 `DEEPSEEK_WEB_FETCH_MODEL` 环境变量自定义名称，渠道、定价和令牌使用相同名称。ChatShare3 请求 JSON 不需要 `model`。
4. 在渠道的模型列表中单独点击「测试」，确认后针对该渠道发送一次固定样本，上游可能收费。批量及自动测试不执行网页工具。见[单项测试边界](../bug-fix/2026-12-12-deepseek-tool-channel-test.md)。

## Consequences

管理员必须为启用的工具显式设固定价。额度不足、缺价、非零有效价格小于一个最小额度单位均在出站前拒绝；显式零价或零倍率与既有免费策略一致。基址若已带 `/v1` 不重复拼接。上游超限原样返回，客户端自行安排下一次尝试。响应解码前有 32 MiB 上限，同时检查声明长度和实际读取量（包括没有 Content-Length 的响应）。超限不传递不完整正文，返回 502 并退款。这两个接口复用现有 GORM 账本表，无数据库迁移。

## Verification

`go test ./router -run '^TestDeepSeekWebToolsRelayAndBilling$' -count=1` 通过。通过真实中继路由连接本地 HTTP 上游和 SQLite，覆盖双接口鉴权、模型白名单、按路径选模型、错误渠道拒绝、原始字节、钱包与令牌扣退、消费日志和 429 单次提交。另覆盖无限额令牌的两个计数、满渠道零出站、跨令牌 RPM、错误公开投影、正文误判、超大及分块响应边界。未用真实 DeepSeek 付费账号。
