# Agent Note: 完整移除全站原厂退役机制

Status: implemented

## Problem

原厂公告不决定本站各供应渠道的实际可用性。仅删除审核页而继续执行历史决定会留下无法在后台恢复的停用状态，还要不断重算启用渠道的别名。目标是移除 #259 整个机制，不是将原规则换个存储位置。

## Existing capabilities and impact

[模型资料](../../../../web/src/components/table/models/index.jsx)管理广场展示，实际请求沿用[调用权限](../../../../model/model_permission.go)、[分发与渠道选择](../../../../middleware/distributor.go)及[输入能力校验](../../../../service/input_capability.go)。[原审核](../../archived/feature/2026-12-26-model-retirement.md)和[批量审核](../../archived/feature/2026-12-26-retirement-selection.md)被替代；合作云接入历史和独立报价同步不受影响。

## Decision

移除公告任务、管理与通知、启动读取、五秒轮询、建表和各层独立停用判断。保留旧表数据，不改渠道或权限，不按历史记录推断当前可用性。

## Alternatives considered

仅关闭原厂自动发现仍可手工下架。只读保留旧规则能保持停用，但会留下无管理入口的限制和轮询。迁移至模型权限会覆盖当前策略，且改变别名语义。

## Consequences

新版本不读写下架、事件及巡查表，不再运行每周巡查、五秒刷新或到期限制。旧表保留原样，禁止把升级当作删除历史数据的授权。下架记录不再覆盖现有可见与调用权限，原先被拦的精确型号、别名和渠道映射如果仍有可用渠道且权限允许，可能重新展示和接受调用。此前只读保留限制的本地方案没有发布。

升级前核对渠道和权限，在旧节点停止受理管理变更后切换，避免新旧节点对同一型号产生不同结果。回退至旧版将重新读取以往决定，包括此间到期的计划。管理及用户提醒接口不再提供，旧客户端应刷新；部分旧请求会命中按 ID 查询并返回参数或权限错误。变更不触发真实上游验证或补价。

## Verification

[路由](../../../../router/model_retirement_test.go)覆盖旧入口撤销；[分发](../../../../middleware/model_retirement_test.go)在无旧表及保留旧表两种 SQLite 数据下验证精确型号、映射、候选和普通权限。临时 SQLite 验证确认正常启动迁移不创建旧表、不改存量行；未接入 MySQL 和 PostgreSQL。非启动路径的并行快速迁移在基线及本分支都出现过不相关的重复建表错误。[浏览器](../../../../web/scripts/model-admin.browser.mjs)使用本地构建和模拟响应覆盖桌面 Root、移动只读及普通用户的整页访问和请求。

[历史快照：移除模型下架管理，保留历史停用约束](../../archived/simplification/2027-01-02-remove-retirement-management.md)
