# Agent Note: 账户管理渠道 URL 未配置发现与卡片外链跳转

Status: implemented

## Problem

新建中转渠道后，运维需要逐条比对渠道与余额监控。一个站点常有多个模型入口，直接比较完整 URL 会重复提示。余额告急时，还要手工复制地址、去掉 API 路径才能打开控制台。

## Decision

### 发现范围与计数

[账户管理](../../../../web/src/pages/UpstreamAccounts/index.jsx)沿用[分组和预警规则](2026-12-09-upstream-account-alert-settings.md)。[钱包卡片](../../../../web/src/pages/UpstreamAccounts/components/UpstreamWalletCard.jsx)在平铺和分组两种模式下都可显示独立的[未配置站点](../../../../web/src/pages/UpstreamAccounts/components/UnconfiguredSites.jsx)。候选不参与已配置账户的统计、排序或余额预警。筛选器使用数字标识，允许用户自定义同名字符串分组。搜索匹配站点、渠道名、类型、标签和分组。默认展示含启用或自动停用渠道的站点。只匹配手动停用渠道时仍能切换显示。

[路由](../../../../router/api-router.go)的 `GET /api/upstream_accounts/unconfigured` 要求 `upstream_account.read`。[控制器](../../../../controller/upstream_account.go)复用[渠道归属隔离](2026-12-26-channel-owner-scope.md)。全站读者可以查看全部候选和没有关联渠道的忽略记录。仅有 `channel.read_own` 时，查询限定在本人的 `created_by`，摘要和计数均取自本人渠道。没有渠道查看权限时，返回 `channel_scope: none` 和两个空数组。

[渠道发现模型](../../../../model/upstream_account_discovery.go)仅选取非空自定义地址、渠道标识、状态、名称、类型、分组、标签和核对 CRS 绑定所需的设置。响应不含渠道 Key、设置、URL 查询参数或片段。排除内置直连地址、别名、已绑定有效 CRS 站点的渠道，以及已录入上游账户、CRS、CPA 的站点。停用的监控仍算已配置。任一监控来源读取失败，发现请求整体报错，避免提示重复添加。

站点按小写主机名与非默认端口归并，规范化域名尾点、国际化域名、IPv6 和带前导零的端口。HTTP 80 与 HTTPS 443 各自省略默认端口。相同标识同时有两个协议时优先预填 HTTPS 根地址。忽略名单里显式保留的 `:443` 来自 HTTP，不能再按 HTTPS 默认端口消去。

### 保存、忽略与恢复

- 「配置添加」只预填站点名称、地址及默认账户类型，沿用[新建抽屉](../../../../web/src/pages/UpstreamAccounts/components/AccountEditSideSheet.jsx)的凭据校验。保存需要 `upstream_account.manage`。首次同步失败仍显示已保存的记录，重试同步无需重新创建。
- `POST /api/upstream_accounts/unconfigured/{ignore,restore}` 同时要求管理上游账户和查看全部渠道。一个域名可能横跨多个归属人，仅凭本人看见一条渠道就修改全站忽略名单会影响其他运维。响应仅确认目标 `host` 和 `ignored` 状态。
- 忽略名单存入 `options.UpstreamAccountIgnoredDiscoveryHosts`，最多 1000 项。单进程按提交顺序更新本地选项缓存。跨实例通过事务内创建缺失行并加锁读取，避免两次添加相互覆盖。SQLite 的首次写入取得写锁。读取直接查库，损坏的名单不会被空数组覆盖。[保存上游账户](../../../../model/upstream_account.go)后清理对应忽略项。清理失败写入日志，发现时优先排除已配置账户。
- [账户请求](../../../../web/src/pages/UpstreamAccounts/hooks/useUpstreamAccounts.js)对写入后的查询禁用在途 GET 合并，并校验请求顺序。返回上游账户页签时重新核对 CRS 和 CPA，发现失败时清空过期候选并提供独立重试。用户或渠道权限范围变化时清理列表和表单。

### 站点链接

[链接组件](../../../../web/src/pages/UpstreamAccounts/components/UpstreamWebsiteLink.jsx)用于已配置账户、未配置及忽略站点、[详情](../../../../web/src/pages/UpstreamAccounts/components/AccountDetailSideSheet.jsx)、[CRS](../../../../web/src/pages/UpstreamAccounts/components/CRSDashboardCard.jsx)和 [CPA](../../../../web/src/pages/UpstreamAccounts/components/CPAAccountDashboard.jsx)。[地址解析](../../../../web/src/pages/UpstreamAccounts/utils.js)保留站点子路径和端口，去除常见 API 后缀、查询参数和片段。仅允许无凭据的 HTTP(S) 地址。无效地址显示文本。链接以 `noopener noreferrer` 在新标签页打开，点击和按键不会触发外层卡片。

## Alternatives considered

- 前端拉取渠道列表能省去发现接口，但需要遍历分页并复制多类监控的去重逻辑。单独的后端查询只返回审核所需字段，原有账户列表保持不变。
- 为各归属人分别存储忽略状态可下放操作权限，但同一站点会在转交后重新进入待审列表。当前按全站统一审核，限制共享名单写权限，复用已有选项表。
- 直接打开完整 API 地址便于核对接口，但经常得到 JSON 或 404。只去除明确的接口后缀，保留部署在子路径下的面板。

## Consequences

渠道发现无需新增表或远程探测。扫描成本随可见渠道数量增长。API 与控制台地址不同时，由管理员核对后[关联站点别名](2026-12-30-upstream-site-aliases.md)。相同主机和端口下的多个路径只提示一次，管理员可以手动修改预填地址或另外新建账户。

## Verification

- [模型测试](../../../../model/upstream_account_discovery_test.go)覆盖跨监控去重、归属隔离、端口、忽略和恢复、保存清理及并发更新。默认运行 SQLite。用 `UPSTREAM_DISCOVERY_TEST_DSN` 为每个测试指定独立空库，可在 MySQL 5.7、8.0 和 PostgreSQL 15 上运行相同用例。
- [控制器](../../../../controller/upstream_account_test.go)和[路由测试](../../../../router/upstream_account_discovery_test.go)检查响应字段、只读、本人、无渠道权限及全站管理员的读写边界。
- [工具单测](../../../../web/src/pages/UpstreamAccounts/utils.test.js)、[浏览器发现流程](../../../../web/scripts/upstream-account-discovery.browser.mjs)和[分组回归](../../../../web/scripts/upstream-account-grouping.browser.mjs)覆盖链接、预填、双击、首次同步失败、旧响应、空列表重试、跨页签刷新、权限和移动端。浏览器使用模拟接口，不访问外部监控站点。
