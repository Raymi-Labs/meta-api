# Agent Note: 移除对话日志前端导出入口

Status: implemented

## Problem

[最初的记录方案](../feature/2026-12-29-request-content-logging.md)把逐条核查与批量导出放在同一页面。运营人员核查单条用量时无需下载整批对话，Root 的页面也不应提供直接导出正文的操作。

## Decision

[使用日志工具栏](../../../../web/src/components/table/usage-logs/UsageLogsActions.jsx)对所有角色移除正文 JSONL 入口。[日志 Hook](../../../../web/src/hooks/usage-logs/useUsageLogsData.jsx)删除对应的确认、请求和下载逻辑。[单条详情](../../../../web/src/components/table/usage-logs/modals/RequestContentLogModal.jsx)移除一键复制完整 JSON 的操作。[采集设置](../../../../web/src/pages/Setting/Operation/SettingsContentLog.jsx)在全部站点语言中说明逐条查看的权限。

## Alternatives considered

- 仅向 Root 展示仍允许 Root 在前端导出，无法满足要求。
- 禁用后端接口能阻断脚本导出，但会改变已有离线处理的权限边界，超出本次前端调整范围。

## Consequences

普通用量 CSV 继续使用原有接口和权限，不包含对话正文。Root 和获授 `log.content_read` 的管理员仍可逐条查看、手动复制可见文字，也可通过[服务端接口](../../../../controller/log_content.go)导出 JSONL。已经打开的旧页面需刷新。采集、保留期和已有数据均不变。

## Verification

- [本地浏览器测试](../../../../web/scripts/model-detail-log-view.browser.mjs)用带有正文标记的模拟日志覆盖桌面 Root、移动端授权管理员、未获授权管理员及普通用户。核查查看入口、请求与回复、导出与复制按钮、Root 用量 CSV 的下载名称和实际请求路径。
- 日志单元测试、语言资源校验、前端构建及路由权限和导出范围测试通过。检查前端源码和构建产物，不再包含正文导出接口路径。
