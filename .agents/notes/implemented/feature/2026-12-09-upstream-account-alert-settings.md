# Agent Note: 上游账户分组、排序与余额警戒线

Status: implemented

## Problem

账户管理（`/console/upstream-accounts`）的「上游账户」页签原有列表按后端固定的「启用在前、名称字母序」展示，且钱包风险着色在前端写死为 `< $10` 告急、`< $50` 偏低。运维账号增多后，管理员无法按线路或用途分组查看，无法默认将低余额账户排在前面，也无法按不同账户消耗体量设置余额警戒线；同时纯订阅、同步失败、未同步或已停用账户的钱包余额常为 `0`，简单按余额升序会把无效账户误排到最前面。

## Decision

### 数据模型与接口契约

- 在既有 `profit_board_upstream_accounts` 表增加 `group_name`（`varchar(64)`，索引，空串表示未分组）与可空 `balance_alert_threshold_usd`（`decimal(18,6)`，可为 `NULL`）。SQLite 旧库通过 `model/main.go` 的 `ensureUpstreamAccountColumnsSQLite()` 补列，MySQL 与 PostgreSQL 通过 GORM `AutoMigrate` 迁移。
- `balance_alert_threshold_usd` 三态语义：`NULL` 继承全局默认警戒线，`0` 关闭该账户的低余额预警，`> 0` 为该账户独立的 USD 警戒线（按 6 位小数规整并归一化 `-0`）。
- 控制器 `controller/upstream_account.go` 在 `SaveUpstreamAccount` 解析顶层 JSON 键集区分省略与显式清除：旧客户端（含 OpenRouter 编辑表单）省略字段时保留数据库现值；显式传 `group_name: ""` 清空分组，显式传 `balance_alert_threshold_usd: null` 写回 SQL `NULL` 恢复继承。
- 全局默认警戒线沿用既有 `options` 表键 `UpstreamAccountDefaultBalanceAlertThresholdUSD`（缺省 `50` USD），由 `AdminAuth` 保护的 `GET/PUT /api/upstream_accounts/settings` 读写；读取直接查库以避免多副本缓存陈旧，写入同步更新本地 `OptionMap`。`GET /api/upstream_accounts` 保持数组响应结构向后兼容。

### 前端四层排序、视图与风险口径

- 「上游账户」页签默认平铺视图（`flat`），支持一键切换按分组视图（`grouped`）及搜索/分组筛选/仅看预警；默认排序为钱包余额从少到多（`balance_asc`），可选余额从多到少、名称 A–Z、最近同步，视图与排序偏好经白名单校验后持久化在 `localStorage`。
- 有效警戒线统一通过 `resolveAccountBalanceAlertThreshold` 解析，且同时驱动排序置顶、卡片状态条与详情抽屉（`AccountDetailSideSheet`）金额色调，替代原有硬编码 `$10/$50`，并使用项目 `tailwind.config.js` 支持的 Semi 语义色令牌。
- 四层排序与防 `$0` 误伤口径：仅「启用 + 展示钱包 + 非同步失败 + 至少存在一次有效余额快照」的账户参与钱包预警与余额排序：
  1. Tier 0（低于有效警戒线且警戒线 `> 0`）：任何排序方式下始终排在最前；按分组视图中单独汇总到顶部跨组「低于警戒线」置顶区（卡片保留原分组标签，下方分组不重复渲染）。
  2. Tier 1（正常钱包账户）：按所选排序排列。
  3. Tier 2（启用但不参与钱包余额判断）：依次为同步失败 → 待同步 → 纯订阅模式。
  4. Tier 3（已停用 / 未配置）：一律沉底。
- 币种换算：前端按站点当前显示币种（`getDisplayCurrency`）展示和输入警戒线，输入期间保持本地原始输入不反向回写汇率以避免浮点抖动，保存时单向折算为 USD；全局警戒线读写使用版本号隔离异步竞态。

## Existing notes audit

- [OpenRouter 账户财务](2026-11-02-openrouter-account-finance.md) 持有 OpenRouter 账户 CRUD、管理员权限和财务读取边界；本次仅扩展上游账户元数据并兼容旧表单省略字段，不改变 OpenRouter 余额/消费来源。
- [上游账户现金收益提案](../../proposed/feature/2026-11-03-upstream-cash-profit.md) 与 [现金账本 v1](2026-11-03-upstream-cash-ledger-v1.md) 涉及采购与现金利润口径；余额警戒线仅用于运维巡检预警，不参与现金账本计算。

## Alternatives considered

- **仅提供全局统一警戒线（不支持单账户覆盖）**：实现更简短，但在默认平铺且余额升序下“低于警戒线置顶”与“余额升序”重叠，也无法区分高消耗主力号与小额备用号的不同红线。最终选择全局默认 + 单账户可选覆盖，留空即退化为全局统一，兼顾零门槛与精确预警。
- **新建独立账户分组表或告警配置表**：可独立版本化，但引入额外表迁移、关联维护与独立分组管理页；当前只需轻量分组名称与全局默认阈值，复用账户表与 `options` 表更简洁。
- **纯前端 `localStorage` 存分组与警戒线**：无需后端改动，但换设备或其他管理员打开会丢失运营分组与全局阈值；改为分组与阈值落库，仅将个人浏览偏好（平铺/按分组、排序）留在 `localStorage`。
- **全局默认只读进程内 `OptionMap`**：多副本部署下其他实例更新无法及时生效；改为直接查库并在写入后同步缓存。

## Consequences

- **收益**：管理员打开「上游账户」即可默认看到余额最少且低于警戒线的活跃账户，支持按分组巡检与跨组低余额置顶，高消耗主力号可单独抬高警戒线，且纯订阅、同步失败、待同步和已停用账户不会以 `$0` 误触发低余额预警。
- **代价与边界**：`profit_board_upstream_accounts` 增加两列（向后兼容，可空/默认值安全）；MySQL 与 PostgreSQL 依赖 GORM `AutoMigrate`（本轮在 SQLite 实机跑通补列与回归测试，MySQL/PG 语法与类型兼容性经静态审查确认）；余额警戒线仅覆盖「上游账户」页签的 `newapi` / `sub2api` 账户，不涉及 OpenRouter/CRS/CPA 页签、告警推送或自动路由切换。
- **验证**：后端 `model` / `controller` / `router` `-race` 单元测试全过（含 SQLite 补列、`NULL` 写回、旧表单省略保留与 `AdminAuth` 鉴权）并经独立只读审查通过；前端 46 个单元测试、36 项语言资源检查（17 语言全同步）、`bun run build` 与自包含 Puppeteer 浏览器验收脚本（`web/scripts/upstream-account-grouping.browser.mjs`，`pageerror=0`、`console.error=0`，桌面 1440×900 与移动 390×844 截图核验）全过并经独立技术复审通过。
