# Agent Note: 客户端反馈一键生成工单

Status: implemented

## Problem

客户端反馈最初设计为单向报错收集，管理员在「工单管理 → 客户端反馈」只能查看脱敏描述与错误摘要并切换处理状态，无法直接向提交反馈的用户追问复现步骤或回复处理进展。若要联系用户，管理员必须离开反馈页再另寻沟通途径，或让用户重新创建站内工单并再次粘贴报错信息，沟通断层且重复成本高。

## Existing capabilities and impact

- **业务目标**：管理员在客户端反馈列表或详情弹窗中点击一次即可为该反馈生成关联的站内工单，并直接打开对应工单详情回复用户；已生成工单的反馈显示工单编号并支持一键跳转，同时支持在管理员工单详情中跳回原客户端反馈。
- **已核对现有实现与复用**：
  - 客户端反馈：`model/desktop_feedback.go`、`service/desktop_feedback.go`、`controller/desktop_feedback.go`、`dto/desktop_feedback.go`、`router/api-router.go`、`web/src/pages/DesktopFeedback/index.jsx`。
  - 站内工单：`model/ticket.go`、`service/ticket.go`、`controller/ticket.go`、`router/ticket-router.go`、`web/src/pages/Ticket/TicketAdmin.jsx`、`web/src/pages/Ticket/TicketAdminDetail.jsx`、`web/src/pages/Ticket/TicketDetail.jsx`。
  - 权限目录与通知计数：`constant/admin_permission.go`（Root、`legacy_admin`、`support` 均同时具备 `desktop_feedback.manage` 与 `ticket.write`）、`web/src/helpers/adminPermissions.js`、`web/src/hooks/common/useNotifications.js`。
- **活跃笔记关联**：
  - [客户端报错在平台后台统一处理](2026-10-26-desktop-feedback.md)：保留客户端单向上报、脱敏、UUID 幂等与静默 SQL 日志边界，本次扩展反馈到工单的转换与关联字段。
  - [站内工单与封禁申诉](2026-11-18-support-tickets.md)：复用既有工单表、消息、附件、通知与自动关闭机制，不改变普通用户建单与申诉流程。
  - [供货商申请与工单管理工作台](2026-12-05-partner-apply-and-ticket-workbench.md)：复用 `/console/ticket-admin` 三页签工作台、`?tab=`/`?id=` 深链与 `TICKET_QUEUE_CHANGED` 共享计数刷新。

## Decision

### 数据模型与事务幂等

- `model.DesktopFeedback` 增加增量字段 `TicketID int`（`gorm:"not null;default:0;index"`），`tickets` 表不新增字段。`model/main.go` 在 `migrateDB()` 与 `migrateDBFast()` 的 `AutoMigrate` 之外补充 `ensureDesktopFeedbackColumnsSQLite()`，确保旧 SQLite 表通过 `ALTER TABLE ... ADD COLUMN` 补齐 `ticket_id` 与索引，兼容 SQLite、MySQL >= 5.7.8 与 PostgreSQL >= 9.6，且不破坏旧版本回退。
- `service.BuildDesktopFeedbackTicketDraft` 基于已持久化且脱敏的 `DesktopFeedback` 构造工单草稿：
  - 标题固定前缀 `[客户端反馈 #<id>] ` 拼接描述首个非空行，清理控制字符与换行并严格截断至 100 字符内（超长补 `…`）。
  - 首条消息为 Markdown 格式，包含反馈编号、客户端版本、操作系统、页面/工具、UTC 提交时间、问题描述与按动态反引号围栏包裹的错误摘要；总长度严格限制在 5000 字符以内，超长时按预算保留元信息与问题描述，并在截断或省略处提示回原客户端反馈查看完整记录。
  - 工单分类固定复用 `other`，保持现有枚举、筛选与通知文案不变。
- `model.CreateTicketFromDesktopFeedback` 在静默 GORM 日志会话事务内执行：
  - 对 `desktop_feedbacks` 目标行加 `FOR UPDATE` 行锁；若 `TicketID > 0` 且对应工单存在，直接返回该工单与当前反馈并标记 `created = false`，保证重复与并发点击严格幂等。
  - 校验反馈所属用户存在且未被封禁（不存在或已封禁时返回明确 400 错误，避免创建用户无法访问的普通工单）。
  - 不受用户侧 5 个未结工单上限与每小时 3 单防刷限流限制，防止阻断客服主动跟进。
  - 创建 `Ticket`（`UserID = feedback.UserID`、`Category = other`、`Status = in_progress`、`Assignee = actorID`、`UserUnread = true`、`StaffUnread = false`），写入首条 `user` 角色消息承载反馈摘要及一条 `system` 审计事件 `created_from_desktop_feedback`（前端对话流自动隐藏系统事件）。
  - 同事务更新 `desktop_feedbacks.ticket_id`、`updated_at`、`updated_by`，并将仍为 `pending` 的反馈推进为 `in_progress`（`in_progress`/`resolved` 保持原状态）。
- 点击生成工单时仅置 `UserUnread = true`（用户站内可见未读标记），不立即发送外部邮件/Webhook，也不触发面向 Root 的 `NotifyTicketCreated`；待管理员在自动打开的工单详情中发出首条公开回复时，复用既有 `NotifyTicketStaffReply` 发送一次含直达链接的通知。
- 工单后续解决或关闭不会反向修改 `desktop_feedbacks.status`，避免 24 小时等待超时自动关闭或用户自行关闭误将未修复的客户端缺陷标为已解决。

### 接口、权限与工作台联动

- `POST /api/desktop-feedback/:id/ticket` 挂在 `/api/desktop-feedback` 路由组下（已要求 `desktop_feedback.manage`），并串联 `RequireAdminPermission(PermTicketWrite)`、`TicketAccountAuth(RoleAdminUser)` 与 `TicketRequestBodyLimit()`，强制同时具备客户端反馈管理与工单处理权限，防止越权建单或单持工单权限反查反馈内容。响应返回 `{ ticketId, created, feedback }`。
- `dto.DesktopFeedbackDetail` 增加 `ticketId` 字段，列表、详情与状态更新接口同步返回。
- `GET /api/admin/ticket/:id` 在管理员具备 `desktop_feedback.manage` 权限时，通过 `desktop_feedbacks.ticket_id` 索引点查并返回 `desktop_feedback_id`；普通用户接口 `/api/ticket/:id` 与无反馈权限的管理员均不返回该字段。
- 前端 `web/src/pages/DesktopFeedback/index.jsx` 在表格操作列与详情弹窗提供一键「生成工单」（仅对具备 `ticket.write` 权限的管理员展示），点击后更新本地状态、派发 `TICKET_QUEUE_CHANGED` 刷新共享计数与红点，并直接通过 `TicketAdmin` 切换至 `?tab=tickets&id=<ticketId>` 打开工单详情；已生成工单的记录展示「工单 #ID」/「前往工单 #ID」（具备 `ticket.read`/`ticket.write` 可直接跳转，仅有反馈权限展示只读标签）。表格列宽收敛至 960px 基准，1280px 桌面端无需横向滚动即可直接点击「生成工单」。
- 前端 `web/src/pages/Ticket/TicketAdmin.jsx` 与 `TicketAdminDetail.jsx` 支持在工单详情页点击「关联客户端反馈 #ID」一键跳回 `?tab=desktop-feedback&id=<feedbackId>`，使用 `replace: false` 保留浏览器返回栈。全部 17 种站点语言同步补齐 8 条新增文案。

## Alternatives considered

- **点击后先弹出预填的创建工单表单让管理员编辑后再提交。** 优点是可在建单前调整标题或附带首条回复；但与“点击一下生成对应的工单”的诉求相比多了一次弹窗确认，且前端提交正文需要重复维护长度、控制字符与脱敏校验。采用服务端一键派生并直接打开工单详情，兼顾一步直达与自由回复。
- **把关联键放在 `tickets.feedback_id` 而不是 `desktop_feedbacks.ticket_id`。** 优点是工单详情无需查反馈表；但客户端反馈列表每页都要展示是否已转工单与对应工单号，放工单表会引入列表关联查询，也无法用反馈行锁直接约束一条反馈最多对应一单。将 `ticket_id` 放在 `desktop_feedbacks` 并建索引，列表零额外查询、幂等行锁直接落地，工单详情反链仅一次索引点查。
- **生成工单时把状态设为 `waiting_user` 并立即给用户发送邮件/Webhook。** 优点是用户立即收到外部通知；但管理员尚未写出回复时用户打开工单只能看到自己的报错，随后管理员回复又会发出第二封提醒，且 `waiting_user` 会触发 24 小时自动关闭定时任务。采用 `in_progress` + `UserUnread = true`，待管理员发首条公开回复时自然转 `waiting_user` 并发送一次正式通知。
- **复用 `model.CreateTicket` 并沿用用户 5 个未结工单与每小时 3 单限流。** 代码更短；但该限流用于防止用户刷单，客服主动跟进反馈时若因用户已有 5 个未结工单而被拒会直接阻断沟通。独立事务校验用户有效状态并由反馈行锁保障唯一性。

## Consequences

- **收益**：管理员在客户端反馈列表或详情页点击一次即可创建并进入对应站内工单回复用户，双向跳转与待办红点口径一致（反馈 `pending -> in_progress` 扣减反馈待办，新工单 `in_progress` 计入工单待办直至回复/解决/关闭），且严格隔离双重 RBAC 权限与私密 SQL 日志。
- **代价与已知上限**：超长描述叠加多条长错误在工单首条消息中会按 5000 字符上限截断，管理员可通过工单详情的反馈反链回到原反馈查看完整报错；管理员若点击生成工单后未发送回复，工单将保持 `in_progress` 计入待办红点直至处理。生产数据库升级与发布仍走受保护的 `newapi-update` 入口，本次未在真实 MySQL/PostgreSQL 实例执行联机验证（已通过方言模型测试与 SQLite 升级/竞态测试）。

## Verification

- `go test -race ./dto ./model ./service ./controller ./router -run "DesktopFeedback|Ticket|AdminRBAC" -count=1` 全部通过：覆盖服务端草稿构造与 5000 字符/反引号围栏/控制字符边界、12 并发一键建单幂等与零 SQL 日志泄漏、`pending -> in_progress` 与 `resolved` 状态保持、旧 SQLite 表增量列升级与 MySQL/PostgreSQL 方言字段校验、用户 5 单上限旁路、双重 RBAC 权限隔离（普通用户/仅反馈权限/仅工单权限均返回 403）、工单详情反链权限隔离及关闭工单不改写反馈状态。
- `go build ./...` 通过。
- `cd web && bun run check:language-resources`（17 种语言 36 项检查）与 `bun run build` 通过。
- `cd web && node scripts/desktop-feedback.browser.mjs`、`bun run test:tickets` 及 Prettier 检查全部通过，覆盖列表与详情弹窗一键生成工单、失败重试、计数刷新、工单与反馈双向跳转、浏览器返回栈、无 `ticket.write`/`ticket.read` 权限按钮隔离及 1280px/390px 界面截图核对。
- `make verify-notes` 与 `git diff --check` 通过。
