# Agent Note: Pulse 按日分模型只读消费区间查询

Status: implemented

## Problem

Pulse 已能通过 `GET /api/internal/pulse/usage/yesterday` 按绑定身份查询用户昨天的总消费 quota，但无法一次按日期区间获取每日各模型的已记录消费情况。重新向 Pulse 开放 `LOG_DB` 直连会扩大数据库权限面；复用站内 `/api/data/self*` 接口需要向外部服务交出用户登录态；同时 `logs` 表缺少 `(user_id, type, created_at)` 联合索引，无界扫描或读取 `other` JSON 字段会拖慢线上库并影响控制台看板。

## Decision

保留 `GET /api/internal/pulse/usage/yesterday` 契约不变，新增 `POST /api/internal/pulse/usage/daily` 内部只读接口，直接复用既有 `pulse-usage` 角色、自动派生或显式 HMAC 密钥与 `PulseBenefitRateLimit()` 限流。

- **签名与入参边界**：`pulseCanonicalPayload` 签名请求体 SHA-256 而不签名 `RawQuery`，因此接口采用 `POST` JSON 请求体传参并拒绝任何 query 参数。通过 `common.DecodeJsonStrictDisallowUnknownFields` 严格解码并限制 4 KiB 请求体，拒绝未知字段（含尝试覆盖 `user_id`）、尾随 JSON 与非法类型。`start_date`/`end_date` 须为严格 `YYYY-MM-DD` 北京时间（`UTC+8`）闭区间，禁止逆序与未来日期，单次跨度上限 31 天，回溯上限 365 天（含当日共 366 天）。所有响应返回 `Cache-Control: no-store`；`common.LogConsumeEnabled` 关闭时对合法日期区间返回 503 `usage_logs_disabled`。
- **与 `yesterday` 统一的纯消费 quota 口径**：固定北京时间自然日 `[00:00, 次日 00:00)`，查 `LOG_DB` 的 `logs` 表，按已验签 `user_id`（含该身份下企业请求）仅统计 `LogTypeConsume`、不抵扣 `LogTypeRefund`，只返回整数 `quota` 不做币种换算，`completeness` 固定 `"unknown"`。无消费记录日返回 `recorded_consume_quota: null` 与 `models: []`；有零额消费记录日返回 `recorded_consume_quota: 0`。按日升序输出 `days`，每日输出 `date`、`is_final`、`recorded_consume_quota` 及按 `recorded_consume_quota DESC, model_name ASC` 排序的 `models`（`model_name`、`recorded_consume_quota`、`record_count`、`prompt_tokens`、`completion_tokens`），其中 SQL `NULL` 与空串模型名归并为 `""`。
- **三库聚合、已完成日缓存与并发隔离**：查询仅读取数值列与 `model_name`，不读 `other`。使用 SQLite、MySQL 与 PostgreSQL 共同支持的整数算术日分桶 `((created_at + 28800) - ((created_at + 28800) % 86400))` 配合 `GROUP BY day_bucket, model_name` 聚合；排序在 Go 侧完成。超过北京时间次日 `00:10`（10 分钟稳定窗口）的自然日标记 `is_final: true`，按 `user_id:date` 存入 `cachex.HybridCache`（TTL 7 天，含无记录日，读写深拷贝防共享切片/指针串改）；当日与稳定窗口内的昨日标记 `is_final: false` 实时读取。全命中缓存直接返回，不占用查询槽位；未命中连续区间按最多 7 天分块查询并逐块写回已完成日缓存；使用独立并发槽位（4 个，排队 3 秒）与 15 秒查询超时，与管理员看板和个人总览隔离。Redis 读写首次报错后，本次请求停止访问缓存，避免故障 Redis 按天数叠加每次 2 秒的超时。
- **限流归属**：`GlobalAPIRateLimit` 的豁免前缀从 Benefit 扩展到 `/api/internal/pulse/usage`。Pulse Worker 经私网单一地址访问，公共 IP 限流（默认 180 次/180 秒，且与同地址其他请求共享）会把批量区间查询压到约每秒 1 次；豁免后只受按 `pulse-usage` 角色计数的 `PulseBenefitRateLimit`（默认 600 次/60 秒）约束，与结算角色互不占用。`yesterday` 同样受益。

## Existing capabilities and impact

- **复用与扩展入口**：[api-router.go](../../../../router/api-router.go)、[pulse_signature.go](../../../../middleware/pulse_signature.go)、[pulse_daily_usage.go（controller）](../../../../controller/pulse_daily_usage.go)、[pulse_daily_usage.go（model）](../../../../model/pulse_daily_usage.go)、[json.go](../../../../common/json.go)、[META_PULSE.md](../../../../docs/META_PULSE.md)、[FEATURE_MAP.md](../../../../docs/FEATURE_MAP.md)。
- **关联活跃笔记**：
  - [昨日日志汇总](2026-11-20-pulse-daily-usage.md)：部分重叠，已互链；原 `yesterday` 接口、口径与 Answer 绑定责任保持不变。
  - [自动派生只读凭据](2026-11-20-pulse-derived-usage-key.md)：部分重叠，直接沿用 `pulse-usage` 角色及自动派生/显式密钥，无需改动 Pulse 密钥配置。
  - [个人总览大账号 503](../bug-fix/2026-11-08-personal-overview-heavy-account.md)：部分重叠，复用 10 分钟稳定窗口缓存与独立并发槽位思路，不修改个人总览路径。
  - [退役消费贡献](../simplification/2026-11-08-retire-pulse-consumption-api.md)、[移除板块](../simplification/2026-11-08-remove-pulse-panels.md)：继续生效，本接口只扩展只读日志读数，不恢复消费权益或站内页面。

## Alternatives considered

- **`GET /api/internal/pulse/usage/daily?start_date=...&end_date=...`（query 参数）** — 最贴近传统 REST 只读风格；但现有 `pulseCanonicalPayload` 不包含 `RawQuery`，使用 query 参数会让区间边界脱离 HMAC 签名保护，若修改签名规范又会破坏既有 Pulse 接入。
- **读取 `quota_data` 小时汇总表** — 已有 `(user_id, created_at)` 索引且含 `model_name`/`quota`，大跨度查询极快；但受 `DataExportEnabled` 开关与异步落库窗口影响，且不包含任务补差消费记录，会与 `yesterday` 接口及 `logs` 事实口径不一致。
- **在 `logs` 表增加 `(user_id, type, created_at)` 联合索引或新建日汇总表** — 超大账号首次冷启动扫描最快；但线上 `logs` 体量大，启动自动迁移同步建索引有锁表停服风险，建新表还需改动多处计费写入与历史回填，超出只读查询范围。
- **在 Meta API 侧换算 USD/CNY 金额并抵扣退款** — 下游展示无需自行换算；但会与既有 `yesterday` 的纯消费整数 `quota` 口径分裂，并将内部只读接口与站点币种/汇率展示设置耦合。

## Consequences

- **收益**：Pulse 无需新增密钥或改动签名规范，即可一次获取最多 31 天按日×模型的纯消费 `quota` 与 token 读数，并与 `yesterday` 保持严格同口径；已完成历史日缓存与 7 天分块降低了重复扫表开销；独立并发槽位避免影响控制台看板。
- **代价与已知上限**：
  - 未加 `(user_id, type, created_at)` 联合索引，超大流量账号冷启动首次查询 31 天仍可能触及 15 秒超时（逐块写入已完成日缓存后重试可收敛）；若未来高频查询或超时成为常态，应另行安排在线加索引或离线汇总。
  - 已缓存的历史自然日（TTL 7 天）不会即时感知管理员事后删除或清理日志，与 `completeness: "unknown"` 语义一致。
  - 仅统计已记录 `LogTypeConsume` 行，`record_count` 包含任务补差等消费日志条数，且不抵扣 `LogTypeRefund`。

## Verification

- `go test -race -count=1 ./common -run 'Test(CoreLayersAvoidDirectEncodingJSONCalls|DecodeJsonStrictDisallowUnknownFields)'`、
  `go test -race -count=1 ./middleware -run 'TestPulse'`、
  `go test -race -count=1 ./model -run 'TestPulse(Yesterday|DailyUsage)'`、
  `go test -race -count=1 ./controller -run 'TestPulse(Yesterday|DailyUsage)'`、
  `go test -race -count=1 ./router -run 'TestPulseDailyUsage'` 全部通过。
  - 覆盖范围：`yesterday` 与单日区间严格同值（含零额、无记录 `null`、跨日边界秒、排除退款/充值/错误、跨用户隔离）、多模型聚合与空/`NULL` 模型名合并、确定性排序、日期与跨度/回溯边界校验、10 分钟稳定窗口与缓存深拷贝、全缓存命中免查库、7 天分块与局部缓存拼接、并发槽位隔离与满载返回繁忙、严格 JSON 解码与防 `user_id` 越权、自动派生/轮换/显式/禁用密钥与防篡改重放、`SetApiRouter` 端到端路由验签。
- 全包回归 `go test -count=1 ./common ./middleware ./model ./controller ./router`、`go vet ./common ./middleware ./model ./controller ./router`、`go build -o /dev/null .`、`make verify-notes` 全部通过。
- 复审修正：Redis 故障短路由 `TestPulseDailyUsageRedisCacheAndFailureShortCircuit`（miniredis + go-redis 命令计数，确认 Redis JSON 往返含空日、失败时 24 天区间只发出 1 次 Redis 命令并回退日志库）覆盖；限流豁免由 `TestGlobalAPIRateLimitSkipsPulseBenefitBoundary` 覆盖 `usage/yesterday` 与 `usage/daily`，`TestGlobalAPIRateLimitDoesNotSkipSimilarPublicPath` 确认 `usage-public` 等相似前缀仍受公共限流。
- 多库测试 `TestPulseDailyUsageAcrossDatabases` 在本机 SQLite 上通过；因本机未提供 `TEST_MYSQL_DSN` 与 `TEST_POSTGRES_DSN`，MySQL/PostgreSQL 子用例已跳过，SQL 表达式已按三库标准核对。未部署。
