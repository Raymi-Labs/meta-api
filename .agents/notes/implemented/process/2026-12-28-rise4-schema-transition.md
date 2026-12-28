# Agent Note: RISE-4 复制期间的表结构重新验收

Status: implemented

## Problem

独立全备 B 和只读导入回执覆盖 138 张表。生产在追平期间升级并新增两张权限表和渠道归属字段。两端结构相同仍不能直接通过最终对账，事后改写旧回执会破坏数据来源证明。

## Decision

保留原始全量证据并核对从 B 开始的 binlog。在隔离的 MySQL 中，用原始结构和固定生产镜像重现升级。以受限、单独固定摘要的结构变更证明连接原始结构和最终结构。未提供证明继续严格比对 B。拒绝无关变更、删除、日志表结构变化及额外 DDL。两端实际结构、同版蓝绿演练和业务文件各自验收。只刷新目标机预置资料。

[隔离演练](../../../../scripts/server-release/exercise-migration.py)从原始纯结构依次运行本地固定镜像，并取演练库 binlog 的业务 DDL 原文摘要。[区间审计](../../../../scripts/server-migration/audit-source-binlog.py)可在隔离副本并发读文件，按原次序合并，保留同一语句的重复执行。只接受已复现的两张权限新表和渠道表变更。业务 DDL 的大小写、字面量和索引声明次序均须一致。[最终对账](../../../../scripts/server-migration/mysql-final-audit.py)仍先校验 B 和对应导入回执，再绑定演练证据、源应用镜像、MySQL 身份及完整增量链。

## Existing notes audit

- [RISE-4 准备](../../implemented/process/2026-12-24-rise4-preparation.md) 与 [蓝绿入口](../../implemented/process/2026-12-25-blue-green-migration-entrypoints.md) 部分重叠，保留其严格缺省检查与停写边界，本次补充已知升级后的独立证据。
- [OVH 迁移准备](../../implemented/process/2026-10-26-ovh-migration-preparation.md) 和 [生产切换](../../implemented/process/2026-10-26-ovh-production-cutover.md) 的单写、隔离和旧日志前缀边界继续生效。备份告警修复与本次无关。

## Alternatives considered

重新建库和播种能得到新全量证据，但需要额外完整恢复周期，且不能破坏在线追平的只读副本。仅按两端一致或调整表数放行会同时接受两端复制过来的错误 DDL。

## Verification

本地运行迁移、存储与发布入口测试。在 RISE-4 用隔离 MySQL 8.0.46 验证双快照恢复、日志后缀和冻结保护。拒绝错误镜像、错序和多余 DDL、未授权表变化、过期回执、缺文件和越界位点。串行与并行审计回执一致。

在 v1.63.0 的准备位点，按五次更新复现了 19 条业务结构语句，原始 B 的 138 张表和原导入回执保持不变。首次演练中 GORM 创建权限表时索引排列与线上存在差异，已逐项确认仅涉及索引次序。仅采用原始 DDL 摘要与实际 140 张表定义全部匹配的完整隔离演练。源端保持写入，目标持续双只读追平。未执行生产停写或切流。

## Consequences

私有回执、数据和配置仅存放于受控主机。新版本或新 DDL 需要复核。源端日志在保留期后会轮换，须保留核验过的连续副本。最终仍要在冻结坐标重审、完成两端数据对账并同步 Redis 与文件尾部。旧日志前缀的限制不变。操作边界见[迁移说明](../../../../docs/installation/rise4-migration.md#复制期间发生应用升级)。

冻结坐标的完整证据可通过[已审计日志续审与双端并行对账](2026-12-28-rise4-cutover-duration.md)取得。
