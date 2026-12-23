# Agent Note: 看板「分组监控统计」并入智能路由「分组概览」

Status: implemented

## Problem

同一类「分组成功率」此前有三套各自计算的统计：数据看板的「分组监控统计」（`/api/monitor/channels?group_by=group`，读使用日志，消费记录算成功、错误记录算失败）、面向普通用户的分组健康（`group_health_*` 表）、管理员智能路由页的线路观测（`route_attempt_metrics`，按每次尝试）。看板那份口径最粗：内容违规、客户端断开等用户自身错误也算分组失败，成功率偏低，与另两处对不上；关闭错误日志（`ERROR_LOG_ENABLED`）后失败不再写入，成功率接近 100%；它显示的消耗额度在使用日志的「分组汇总」已有同口径数据。用户认为重复，要求并入智能路由模块，并选择按分组健康口径重做而不是原样搬移。

## Decision

[一小时回看](../bug-fix/2026-12-21-route-health-hourly-fallback.md)让不健康渠道浮层和逐次尝试表展示相同的跨组判定依据。分组和影子统计的[默认时段与实际范围](../bug-fix/2026-12-22-smart-routing-status-and-retry.md)独立于健康判定。

后续调整见[400 排除规则](../bug-fix/2026-12-21-routing-exclude-bad-request.md)。分组概览和模型详情统一排除 400，已排除次数不再标注为用户错误。

- 删除看板 `ChannelMonitorPanel` 及其语言切换测试 `web/scripts/channel-monitor-language.test.jsx`（同时从 `test:site-language` 移除），并清理只被它使用的 11 条界面文案。
- 智能路由页顶部新增「分组概览」卡片（`web/src/pages/SmartRouting/GroupOverviewCard.jsx`），数据来自新增的管理员接口 `GET /api/route_insight/groups?hours=`（1–168，默认 1）：
  - 请求结果用分组健康口径：[滚动一小时](../bug-fix/2026-12-23-smart-routing-rolling-hour.md)读 `group_health_minute_metrics`，长窗口读 `group_health_half_hour_metrics`，全部模型、全部实例按分组求和（`model.SumGroupHealthMetricsByGroup`，一条 `GROUP BY group_name`，三种数据库通用）。同一请求在同组内重试只算一次，明确的用户错误排除并单列。
  - 管理员看全部分组：不按用户可用分组或模型可见性过滤（与用户侧 `/api/health/groups` 不同，故放在 `AdminAuth` 的 `/api/route_insight` 下）；不列 `auto`；分组设置里有但没有样本的分组也列出；有样本但已不在分组设置里的分组标「已不在分组配置中」。
  - 「当前不健康渠道」取线路健康快照（`routeinsight.UnhealthyRoutes`）：健康按渠道 × 模型判定，渠道的能力覆盖其全部分组 × 模型，所以一条不健康线路计入该渠道所在的每个分组；只列启用中的渠道，悬浮显示渠道名、模型和原因。快照过期时显示「—」（未知），不显示为 0。
  - 成功率颜色复用分组健康的分级（计入统计不足 30 次灰色，≥95% 绿，≥80% 橙，其余红），悬浮显示成功、服务失败、未归因和已排除次数。
  - 点「查看渠道」把下方「渠道逐次尝试」表格筛到该分组并滚动过去，可在表头标签上取消。
- 消耗额度不搬：卡片底部说明请到使用日志的「分组汇总」查看，并给出链接。
- `/api/monitor/channels` 接口保留：已没有页面调用，但管理员脚本可能仍在用，删除无收益。渠道管理的用量视图走 `/api/channel/usage`，与它只共享日志聚合定义，不受影响。

## Alternatives considered

- 原样把看板面板搬到智能路由页：改动最小，但同一页面会出现两种算法的成功率（日志口径与线路观测/分组健康口径），用户已明确不选。
- 在前端把「渠道逐次尝试」按分组相加：不用新接口，但那是每次尝试的计数，重试多的分组会被放大，也只有 3 天数据；分组健康表本来就是按请求、同组重试合并统计，口径更适合分组层面。
- 复用用户侧 `/api/health/groups`：它按当前用户的可用分组和模型可见性过滤，管理员看不到全部分组，且只支持 24/72 小时；放宽它会把管理员视角混进用户接口。
- 读每小时表而不是半小时表：两张表都保留 7 天，半小时表能给出「最近 1 小时」这类短窗口。

## Consequences

收益：分组层面的成功率在管理员页与用户看到的分组健康一致，并与下方逐渠道数据在同一页面对照；看板少一块与其他口径冲突的数字。

代价与限制：看板不再有按分组的请求数、消耗和平均响应时间速览，消耗改到使用日志「分组汇总」查看；分组健康是上线后新积累的数据，旧日志不回填；原先半小时对齐的短窗口最多少算半小时，现按分钟统计；不健康渠道只反映本实例读到的最新快照（快照本身汇总多实例数据）。

## Verification

Go：新增 `controller/route_insight_groups_test.go`，覆盖以下情况：多模型与多实例求和、窗口外旧桶不计、按请求数排序后列出无样本的已配置分组、不列 auto、已删除分组标记、成功/服务失败/未归因/已排除计数与首字均值、不健康渠道按所在全部分组计入、停用渠道和健康线路不列、窗口上限 168 小时。另新增 `pkg/group_health/admin_totals_test.go`（SQLite 与本地 PostgreSQL 实测通过，MySQL 无可用实例跳过）和 `TestUnhealthyRoutesFollowSnapshotFreshness`（快照过期返回未知）。`controller`、`service`、`model`、`middleware`、`router`、`relay/...`、`pkg/...`、`setting/...` 全部通过，gofmt 与 vet 无问题。

前端：Prettier 通过。语言测试逐个文件运行全部通过（site-language 30、site-language-i18n 3、api-language 2、semi-locale 6、public-language 19、语言资源 18）；这 5 个 bun 文件放在同一条命令里运行时有 2 项失败，在 HEAD 的原样副本上同样失败，与本次改动无关。Vite 生产构建与完整二进制构建通过。

本地 SQLite 实例（写入模拟的半小时分组统计和逐次尝试数据）实机检查：
- 24 小时窗口按请求数排序，颜色分级正确；5 小时前的数据在「最近 1 小时」下不计入。
- 渠道 #4 计入「企业级」、#9 计入「OpenAI · 鹈鹕王」，悬浮显示「#4 e-gpt claude-opus-5-5（近期集中失败）」。
- 「查看渠道」筛选逐次尝试表并滚动过去，表头标签可取消。
- 看板已不再显示分组监控统计。
- 手机宽度下表格在卡片内横向滚动。

未部署。
