# Agent Note: 上游钱包按来源站点显示余额

Status: implemented

## Problem

上游账户同步保存原始额度和远端单位，但换算时除以本站单位，卡片又用本站币种。运营人员无法直接核对上游控制台，站点单位不同还会影响低余额判断。

## Decision

[远端同步](../../../../model/upstream_account_remote.go)复用 New API 的 `/api/status` 和 `/api/user/self`。每份成功快照在原始额度、`remote_quota_per_unit` 之外保存[筛选后的显示配置](../../../../model/upstream_account_display.go)。只存当前展示模式需要的字段。充值价格不参与余额换算。缺失或空的余额视为同步失败，真实的零与负余额保留。

[账户列表和趋势](../../../../model/upstream_account.go)用快照本身的单位换算钱包、累计用量、订阅及区间消费，缺少单位的旧记录沿用本站单位。单位发生变化的相邻快照跳过一次差值并在趋势中提示。列表、同步和趋势复用 `remote_display`，不新增网络请求或权限。读取仍需 `upstream_account.read`，手动同步需 `upstream_account.manage`。

[金额展示](../../../../web/src/pages/UpstreamAccounts/utils.js)按上游的 USD、CNY、CUSTOM 或 TOKENS 处理。CNY 用上游 `usd_exchange_rate`，CUSTOM 用上游符号及倍率，TOKENS 按快照单位还原原始额度。未取得有效显示设置以及 sub2api 账户使用基础美元。卡片、详情、累计用量、订阅和单账户警戒线使用相同的显示单位。全局警戒线仍按本站币种编辑，排序和风险比较使用 USD。同步失败和从未取得余额的账户显示占位符。

## Existing notes audit

[分组与警戒线](../feature/2026-12-09-upstream-account-alert-settings.md)继续定义阈值存储和排序。站点发现、别名、渠道归属、额度不足通知、现金收益提案及 OpenRouter 财务均有独立职责，本次保持原有权限和数据来源。

## Alternatives considered

- 给单个域名固定倍率改动小，但上游可改币种或倍率，同类站点也会遇到相同问题。
- 页面打开时查询各上游能拿到当下配置，但它可能与余额采集时间不同，且会多出跨站请求。
- 把人民币金额直接写到 USD 字段可复用原界面，却会让跨站排序和警戒线比较混入不同单位。

## Consequences

`profit_board_remote_snapshots` 由 GORM 增加可空的 `remote_display` 文本列。每次同步会多存少量配置，旧程序可以省略该列。历史快照无法追溯当时的币种，下一次成功同步后即可按有效配置显示。更正远端单位后，单位原本不同的站点可能改变预警状态。阈值数值、真实余额、计费和渠道配置均不改写。

## Verification

- [模型测试](../../../../model/upstream_account_display_test.go)验证模拟上游、不同单位、缺失与零余额、币种解析、旧快照、失败和趋势。`TestUpstreamAccountDisplayMigrationAndSync` 复用 `UPSTREAM_DISCOVERY_TEST_DSN`，在 SQLite、MySQL 5.7 和 8.0、PostgreSQL 15 上通过。在 MySQL 8.0.46、utf8mb4_unicode_ci 的生产快照表纯结构副本上执行两轮迁移，旧列与索引保持不变，旧写法仍可插入。
- [前端单测](../../../../web/src/pages/UpstreamAccounts/utils.test.js)验证混合币种、微小余额、排序和预警。[浏览器验收](../../../../web/scripts/upstream-account-grouping.browser.mjs)使用模拟接口覆盖桌面、移动、卡片与详情、警戒线回写、单个和全部同步切换倍率与币种。发现页及只读权限回归通过。
