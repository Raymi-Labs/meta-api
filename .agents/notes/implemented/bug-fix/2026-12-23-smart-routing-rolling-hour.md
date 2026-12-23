# Agent Note: 智能路由最近一小时按分钟滚动

Status: implemented

## Problem

管理员在 10:42 查最近一小时，分组从 10:00 起算，影子对照却从 09:00 起算。同一次排查在两个表里会遗漏或多算事故期间的流量，过整点还会突然改变样本量。

## Decision

沿用渠道逐次尝试的分钟精度。分组概览按组、影子决策按模型各自保留短期分钟快照，查询下界为服务端请求时间减一小时。分歧样本跟随相同分钟和模型过滤。保留多实例幂等刷写、原长窗口、权限及选路规则。三个报表显示各自实际时段。

本次替代[原短窗口](2026-12-22-smart-routing-status-and-retry.md)的整桶选择，扩展[影子统计](../feature/2026-11-06-route-attempt-telemetry-shadow.md)和[分组概览](../simplification/2026-11-07-group-monitor-into-smart-routing.md)。已核对[一小时健康回看](2026-12-21-route-health-hourly-fallback.md)、[400 排除](2026-12-21-routing-exclude-bad-request.md)、流停滞和有序健康选路，均沿用。无重叠提案。

## Alternatives considered

- 按重叠时间折算半小时和小时桶可以立即展示旧数据，但流量突发时会把窗口外的故障摊进来。
- 按渠道尝试求和可以省去新表，却无法还原同组重试折叠后的请求，也没有影子决策和最终交付结果。
- 把全部历史改存分钟会简化查询，却放大长窗口的存储和读取，影响公开分组健康及旧版本回退。

## Consequences

管理员在 10:42 刷新，三个接口都以 09:42 至 10:42 为查询范围。按分钟起点过滤，保留当前分钟已落库的部分。下界落在分钟中间时，舍弃跨下界的那一分钟，最多少算 59 秒。分歧样本使用同一个分钟条件，仍只保留本实例最近 200 条。一次请求内固定取时，页面沿用手动刷新。

[分组采集](../../../../pkg/group_health/collector.go)只额外保存各组的请求结果和时延，排除探测。[影子采集](../../../../pkg/route_insight/run.go)额外按模型保存决策和交付计数。每份快照沿用进程独立 UUID、5 秒批量刷写和退出刷写。两张新增表每小时清理两小时前的记录。长窗口仍只读原表，旧版本回退可以继续读取原汇总。

旧数据无法拆分。启动首小时若没有窗口之前的分钟记录，[管理接口](../../../../controller/route_insight.go)保守提示统计可能不完整。低流量实例重启也可能看到提示。混合版本期间只统计已升级实例的分钟数据，提示无法识别每个缺失的副本。

## Verification

[分组聚合](../../../../pkg/group_health/admin_totals_test.go)与[路由存储](../../../../model/route_insight_dialect_test.go)在隔离 SQLite、MySQL 5.7 和 8.0、PostgreSQL 16 验证建表、幂等写入、跨实例汇总或清理。[影子统计](../../../../pkg/route_insight/route_insight_test.go)与[管理接口](../../../../controller/route_insight_groups_test.go)覆盖跨日、边界、重刷、短长窗口切换、模型筛选、样本、升级提示与快照。两套采集器通过 Go 竞态检查。[前端测试](../../../../web/src/pages/SmartRouting/format.test.js)检查跨日时段和粒度。前端、文档、服务端构建通过。未接入生产流量。
