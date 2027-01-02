# Agent Note: 移除模型下架管理，保留历史停用约束

Status: implemented
Archived: 2027-01-02

## Problem

不再需要原厂巡查、人工下架及审核流程。已有批准生效的停用记录，移除管理流程不能让这些型号和别名重新可用。

## Existing capabilities and impact

[模型管理](../../../../web/src/components/table/models/ModelsActions.jsx)、侧栏及用户提示原先消费[管理和通知接口](../../../../router/api-router.go)。[启动流程](../../../../main.go)原先分别负责外部公告发现、已有批准记录及渠道映射快照；[权限](../../../../model/model_permission.go)和[出站检查](../../../../relay/channel/api_request.go)依赖后者。原厂退役及批量审核两篇旧决定被取代；合作云接入历史与模型资料同步不因移除管理而改变。

## Decision

删除外部公告任务、审核和补录接口、通知和相应界面。保留历史批准记录只读约束，不删除旧表或改渠道。保留数据回滚兼容，不再新建采集和审核事件表。

## Alternatives considered

仅关闭巡查开关仍可手动改动，不满足移除要求。整体回退旧合并会一并撤销已生效的限制。把停用直接改写到模型权限既覆盖原策略，也无法完整保留别名和出站拦截。

## Consequences

[原有记录](../../../../model/model_retirement.go)在启动时按 approved 加载，只有已有批准记录的节点继续刷新本地数据库快照，以反映渠道和别名变化，不再访问公告网站。原有生效时间继续适用，待审和忽略记录不生效。没有新增或恢复入口；如需重新供应，需单独复核并迁移历史限制，不能只加渠道。未修改普通模型权限或官方价格同步。

移除 `/api/models/retirements` 系列和 `/api/user/retirement_notices`。旧版页面须刷新：旧列表和通知地址可能命中通用按 ID 读取的路由并返回参数或权限错误。升级前复核已批准记录（含未来计划），切换期间禁止从旧节点写入。旧库保留历史表，不清表；回退到旧版会重新启用原入口和定时任务。

## Verification

[路由测试](../../../../router/model_retirement_test.go)核对管理路由未注册及旧请求失效；[模型测试](../../../../model/model_retirement_test.go)验证历史限制、混合映射与快照读取失败，另有分发及出站测试。SQLite 和模拟上游不替代 MySQL、PostgreSQL 实库验证。[浏览器回归](../../../../web/scripts/model-admin.browser.mjs)使用模拟接口验证桌面管理及移动只读视图仍可加载列表、显示资料同步和预填组，不调用移除的管理接口。

[历史快照：原厂退役审核与全站下架](../../archived/feature/2026-12-26-model-retirement.md)

[历史快照：下架管理的选择范围与整批审核](../../archived/feature/2026-12-26-retirement-selection.md)
