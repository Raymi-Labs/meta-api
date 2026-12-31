# Agent Note: 移除使用日志前端对话查看入口与弹窗

Status: implemented

## Problem

[请求与返回内容日志](../feature/2026-12-29-request-content-logging.md)将对话正文写入独立日志库用于离线打标签与排查，[移除对话日志前端导出入口](2026-12-31-remove-content-log-export-ui.md)随后去除了前端批量导出与复制完整 JSON 的按钮，但仍在使用日志页为 Root 和获授 `log.content_read` 的管理员保留了「查看对话内容」入口与详情弹窗。网页后台不应提供直接查看用户对话正文的能力，避免在日常查看用量日志时通过浏览器直接浏览敏感对话内容。

## Decision

彻底移除网页后台的对话正文查看入口与详情弹窗，同时保留后台采集及独立日志机写入链路：

- 删除[单条正文详情弹窗](../../../../web/src/components/table/usage-logs/modals/RequestContentLogModal.jsx)的全部可执行代码，原文件仅保留上游许可声明，并在[使用日志入口](../../../../web/src/components/table/usage-logs/index.jsx)移除弹窗挂载。
- 在[使用日志列定义](../../../../web/src/components/table/usage-logs/UsageLogsColumnDefs.jsx)与[使用日志表格](../../../../web/src/components/table/usage-logs/UsageLogsTable.jsx)移除详情列和展开行的「查看对话内容」入口，对包括 Root 和获授 `log.content_read` 权限的管理员在内的所有角色均不显示。
- 在[使用日志 Hook](../../../../web/src/hooks/usage-logs/useUsageLogsData.jsx)移除弹窗状态、`canReadLogContent` 判定及 `/api/log/content/:request_id` 请求逻辑。
- 在[运营设置页](../../../../web/src/pages/Setting/Operation/SettingsContentLog.jsx)保留采集开关、范围上限、独立库状态（`/api/log/content/status`）与历史清理（`DELETE /api/log/content/`），并同步全部 17 种站点语言资源，说明网页后台不再提供对话正文查看或导出入口，直接调用 API 仍需 `log.content_read` 权限。移除查看入口和弹窗专用的翻译键。

## Alternatives considered

- **通过开关或仅对非 Root 隐藏查看入口** — 最强论据是 Root 临时排障时仍可在页面点开查看。否决原因：业务明确要求连 Root 也禁止在网页后台查看对话，只保留后台写入独立日志机。
- **同步下线后端 `GET /api/log/content/:request_id` 与 `GET /api/log/content/export` 接口** — 最强论据是可同时阻断通过已登录浏览器会话直接调用接口。否决原因：本次改动范围限定在前端查看入口与弹窗，保留服务端受 `log.content_read` 保护的接口与离线流程边界；若后续要求一并封禁服务端 HTTP 读取接口可另行收窄。
- **直接关闭正文采集开关** — 最强论据是不再新增正文记录。否决原因：违背持续写入独立日志机的需求，且停采本身不会隐藏保留期内已有记录的前端查看入口。

## Consequences

- **收益**：包括 Root 在内的所有角色在网页后台均无法通过界面查看或导出用户对话正文，前端源码与构建产物中不再包含正文查看弹窗或正文读取/导出请求；后台向独立日志机写入、运营设置状态查看、手动清理、主节点定时清理以及普通用量 CSV 导出均保持不变。
- **代价与边界**：服务端受 `log.content_read` 保护的查询与 JSONL 导出接口（[controller/log_content.go](../../../../controller/log_content.go)）以及管理员列表的 `has_content` 布尔标记（[controller/log.go](../../../../controller/log.go)）仍保留；已经打开的旧浏览器页面需在业务机升级后刷新生效。

## Verification

- [本地浏览器测试](../../../../web/scripts/model-detail-log-view.browser.mjs)在服务端返回 `has_content: true` 时覆盖桌面和移动端的 Root 与获授 `log.content_read` 的管理员，也覆盖未授权管理员及普通用户，确认所有角色均不渲染「查看对话内容」「请求与模型返回内容」「导出内容」「JSONL」，不发起任何 `GET /api/log/content/` 请求。展开行仍可核对请求 ID 并创建工单，Root 的普通用量 CSV 导出（`GET /api/log/export`）正常。
- [路由回归](../../../../router/log_content_test.go)为同一请求分别写入计费说明和对话记录。个人、普通管理员、授权管理员和 Root 的用量列表以及个人和全站用量 CSV 均保留请求 ID 和计费说明，不返回请求正文、回复或预览。另行验证正文接口的授权和拒绝路径。
- `node --test scripts/usage-log-*.test.mjs scripts/log-scope-contract.test.mjs`、`bun run build`（含语言校验和预渲染）、`go test ./router ./controller ./service ./model -run 'ContentLog|LogContent|UsageLog|LogExport|WalkExportLogs'` 与 `make verify-notes` 均通过。生产构建产物中仅保留采集设置需要的状态、重连及清理路径。
