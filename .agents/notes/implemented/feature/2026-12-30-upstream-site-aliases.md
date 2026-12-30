# Agent Note: 上游监控站点别名

Status: implemented

## Problem

同一个服务的管理面板用域名，转发渠道用带端口的 IP。只比较主机和端口会重复提示，简单忽略又会在最后一个监控删除后漏报。

## Decision

[未配置卡片](../../../../web/src/pages/UpstreamAccounts/components/UnconfiguredSites.jsx)预填渠道地址。[工具栏弹窗](../../../../web/src/pages/UpstreamAccounts/components/SiteAliasModal.jsx)支持手工输入、按域名或账户名搜索、查看和解除关联。别名只参与[已有监控判定](../../../../model/upstream_account_discovery.go)，沿用[渠道发现与外链规则](2026-12-30-upstream-account-channel-discovery-and-links.md)的主机与端口规范化、可见渠道范围和请求刷新逻辑。别名不用于外链、凭据、同步、计费或请求转发。

- [路由](../../../../router/api-router.go)和[控制器](../../../../controller/upstream_account.go)只向有全部渠道查看权限的上游账户读者返回 `configured_sites` 和 `site_aliases`。本人范围也排除已覆盖地址，但不暴露全站映射。新增和移除均要求上游账户管理与全部渠道查看权限。
- [存储](../../../../model/upstream_site_alias.go)使用选项 `UpstreamAccountSiteAliases`，保存规范别名到主站的 JSON 映射。主站必须直接存在于上游账户、CRS 或 CPA 中，停用仍算已录入。禁止链式关联和覆盖其他主站。解除时核对原主站，避免旧弹窗删除他人的重新关联。
- 忽略和别名在同一事务中按固定顺序锁定。关联成功时清除同地址的忽略项，保证解除后可以恢复提示。读取时同时查询两项，配置损坏时终止发现，避免展示错误候选。[通用选项接口](../../../../controller/option.go)不提供直接写入别名的入口。

## Alternatives considered

- 按账户 ID 绑定容易定位单个账号。同站多账号时删除其中一个会过早恢复提示。
- 解析 DNS 能自动归并部分域名，但共享 IP 不证明是同一站点，端口也无法推断。

## Consequences

同站多个账户可以共享任意多个不同入口，全站最多保存 1000 个别名。最后一个主站监控消失时，关联记录保留并标出失效，有渠道的地址恢复发现。重新录入同一主站会恢复关联。地址转让或端口改作他用时，管理员需解除原关联。旧版本忽略此选项。

## Verification

- [模型测试](../../../../model/upstream_site_alias_test.go)覆盖端口、同站多账户、移除最后一个监控、失效解绑、忽略互斥、写入冲突、并发及损坏配置。SQLite、MySQL 5.7 和 8.0、PostgreSQL 15 均通过，外部库使用每个用例独立空库的 `UPSTREAM_DISCOVERY_TEST_DSN`。另在 MySQL 8.0.46、utf8mb4_unicode_ci 纯结构副本上用两个模拟账户和十四条渠道验证关联和恢复。
- [路由测试](../../../../router/upstream_account_discovery_test.go)检查全站管理、只读、本人及无渠道权限。[浏览器测试](../../../../web/scripts/upstream-account-discovery.browser.mjs)使用模拟接口覆盖桌面预填、冲突重试、解绑、移动端手工录入及权限，保留[原分组回归](../../../../web/scripts/upstream-account-grouping.browser.mjs)。
