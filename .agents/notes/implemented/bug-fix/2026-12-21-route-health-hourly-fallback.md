# Agent Note: 智能路由低样本时回看一小时

Status: implemented

## Problem

分组近一小时全部成功时，线路仍可能因为其他分组十几小时前的失败被避让。当前页面只解释十五分钟阈值，维护者看不到触发判断的窗口。直接丢弃较早的记录又会让多次失败、从未成功的渠道因一小时内没有调用而恢复正常流量。

## Existing capabilities and impact

[功能地图](../../../../docs/FEATURE_MAP.md)中的[线路表](../../../../web/src/pages/SmartRouting/RouteInsightTab.jsx)和[分组概览](../../../../web/src/pages/SmartRouting/GroupOverviewCard.jsx)分别展示按组逐次尝试和同组请求汇总。[管理员接口](../../../../controller/route_insight.go)使用[后台健康快照](../../../../pkg/route_insight/run.go)，状态按渠道和精确模型跨组判断。[选路与亲和](../../../../service/route_health.go)及影子决策共享快照。保留两种报表的展示周期、管理员权限和原有阈值。

延续[管理端分组概览](../simplification/2026-11-07-group-monitor-into-smart-routing.md)的可见范围。部分取代[低流量恢复](../bug-fix/2026-11-20-routing-health-recovery.md)的历史失败判断。保留[逐次尝试](../feature/2026-11-06-route-attempt-telemetry-shadow.md)、[结果不明计失败](../bug-fix/2026-11-07-route-health-counts-unknown.md)、[排除 400](../bug-fix/2026-12-21-routing-exclude-bad-request.md)、[有序选路](../feature/2026-11-07-ordered-health-routing.md)、[慢首字](../feature/2026-11-07-slow-ttft-health.md)和[会话亲和](../bug-fix/2026-12-18-claude-thinking-signature-affinity-and-heal.md)的独立规则。分组可用率、权重、告警、重试与已撤回的托管路由方案不在本次变更内。未发现重叠提案。

## Decision

复用[真实调用分钟表的历史聚合](../../../../model/route_insight.go)，一次查询给出最近一小时和二十四小时的成功及有效失败数。五分钟突发、十五分钟常规阈值、精确模型测试与短期成功恢复保持优先。样本不足时，一小时内满十次有效调用或至少三次失败，且成功率低于当前阈值才避让。二十四小时只在至少三次失败、零次成功时保护。其他证据不足的线路按未知处理，允许正常选路。

[判定函数](../../../../pkg/route_insight/health.go)在成功率低时记录判定窗口、成功及有效尝试次数。线路表使用 `current_rate_basis`，分组概览按精确模型读取 `rate_basis_by_model`。两者使用同一快照，选择报表时段不改变判断。保留原原因码和全部历史数据，无需改表、增加探测或改变线上配置。

## Alternatives considered

- 保留二十四小时的成功率阈值能利用更多样本，但少量旧失败会压过恢复后的新结果。
- 一小时后直接遗忘故障恢复更快，但多次限流且从未成功的线路也会在静默一小时后重新入选。
- 只扩大明细查询范围便于复用循环，但关闭自动测试时会把更多带直方图的分钟记录加载到每个实例。数据库条件聚合能复用既有扫描。

## Consequences

较早的零星失败不再长期阻止近期正常的渠道承担流量。样本稀少且曾经成功的线路可能较早重新入选。零成功保护随最近一次有效成功、原有实测恢复条件或旧失败出窗而解除，满足其他避让条件时仍然避让。历史分钟桶不能拆出旧版采集的 400，仍按原采样口径逐步过期。仅后台聚合的表达式改变，查询次数不增加。

## Verification

- [路由测试](../../../../pkg/route_insight/recovery_test.go)覆盖 9/10 次样本、2/3 次失败、阈值等号、1 小时边界、逾期混合历史、零成功、精确型号实测和短期优先级。[选路测试](../../../../service/route_health_test.go)核对优先级与会话亲和。
- [数据库测试](../../../../model/route_insight_dialect_test.go)在隔离 SQLite、MySQL 5.7.44、MySQL 8.0.46 和 PostgreSQL 16 上核对跨副本、跨组、两个时间边界、测试及排除事件。
- [管理接口回归](../../../../controller/route_insight_groups_test.go)验证报表 100% 和跨组 9/10 同时成立。前端单测、语言资源和生产构建通过。在 1440 和 390 像素宽的本地构建上使用模拟接口核对窗口、零成功、样本不足、旧接口缺字段、分组筛选和失败后刷新。桌面另验证分组浮层。未发起线上模型请求。
