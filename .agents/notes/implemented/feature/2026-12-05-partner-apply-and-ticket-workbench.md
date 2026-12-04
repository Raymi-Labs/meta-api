# Agent Note: 供货商申请与工单管理工作台

Status: implemented

## Problem

运营希望参考外部站点的「供货商申请」页面，让上游站点在控制台提交站点信息、联系方式和多分组倍率报价，平台比价后由管理员联系。管理端已有「工单管理」和独立的「客户端反馈」两个侧栏入口，再为供货商申请新增顶级入口会继续膨胀管理侧栏；客户端反馈也没有待处理提醒，只能靠管理员主动打开页面。

## Decision

供货商申请使用独立的 `partner_applications` 数据和接口：用户 `POST/GET /api/partner-apply`，管理员 `GET /api/admin/partner-apply`、`GET/PATCH /api/admin/partner-apply/:id`。申请提交后不可修改或删除，用户视图不含 `user_id`、`admin_note`、`reviewer_id`、`reviewed_at`。后端负责最终校验、限频、静默 SQL 日志与 Root 通知，深链为 `/console/ticket-admin?tab=partner&id=<id>`。

用户页 `/console/partner-apply` 挂在侧栏「个人中心」（钱包管理之后、个人设置之前），`/partner-apply` 保留查询串和 hash 跳转到该路径；顶栏五项导航不变。页面还原参考结构：双栏说明卡与三步流程、`role="note"` 的双行警示、站点信息、1~20 个分组（21 个平台可搜索、倍率默认 1、主要模型回车去重最多 30 个）和「我的提交」分页列表。前端在 `partnerApplyShared.js` 里镜像后端的枚举、长度、控制字符、http/https 主机名与常见密钥规则，只为即时反馈，服务端仍是唯一权威。列表失败显示错误横幅与重试按钮，不伪装成空列表；站点链接仅在解析为 http/https 且有主机名时渲染为外链。

### 管理工作台契约

- `/console/ticket-admin` 是工单、供货商申请、客户端反馈的唯一管理入口，`?tab=tickets|partner|desktop-feedback`（未知回退 tickets）。工作台只挂载当前页签；`?id=` 只交给当前页签的详情弹窗（挂载时及站内跳转到另一条时打开，自身打开/关闭回写 URL 不重复请求），换页签时删除 `id`。默认页签不改写 URL，保持工单页 `.ticket-toolbar` 中首个 `.semi-select` 为状态多选。
- 列表与详情请求都按代次提交结果，迟到响应 must not 覆盖较新的筛选或详情。
- 客户端反馈页以 `embedded` 模式复用 `DesktopFeedback`，保留筛选栏「刷新」按钮与全部原交互；`/api/desktop-feedback/*` 与 `POST /api/user/desktop-feedback` 不变。`/console/desktop-feedback` 在 `AdminRoute` 内重定向并保留其他查询参数，普通用户先被拦截，不发管理请求。
- 管理侧栏移除 `admin.desktopFeedback`，`migrateSidebarConfig` 删除旧配置中的该键；后台侧栏设置与个人侧栏设置的默认值改用 `mergeAdminConfig(null)`，与 `DEFAULT_ADMIN_CONFIG` 单一来源保持一致。

### 计数与刷新

`GET /api/admin/ticket/unread` 一次返回 `count`、`pending_count`、`partner_pending_count`、`desktop_feedback_pending_count`。`useNotifications` 的 `staffTicketUnread` 保持工单未读原义；另导出三类待办，任一大于 0 时侧栏「工单管理」显示红点，铃铛对管理员累加供货商申请与客户端反馈待办。通知弹窗不新增页签，在「我的工单」里给出三个带计数的直达按钮。工单详情、供货商审核、客户端反馈任一保存成功都派发 `TICKET_QUEUE_CHANGED`，铃铛、红点与工作台页签徽章重新读取同一接口；不新增轮询。

## Alternatives considered

- **把供货商申请或客户端反馈并入 `tickets` 表。** 能共用一张列表、状态和未读字段，管理端代码最少；但工单是带附件和指派的双向对话，客户端反馈按 reportId 幂等，供货商申请是提交后不可改的多分组报价单，合表会让状态机和权限分支互相渗透，也会破坏客户端已有的幂等约定。只在管理入口与计数层合并。
- **为供货商申请再加一个管理侧栏入口，或保留客户端反馈独立入口。** 实现最直接、互不影响；但与用户要求的收敛相反，管理员仍要在多个入口之间找待办。
- **工作台三个页签同时挂载、用 CSS 隐藏。** 切换更快；但会在打开工单管理时并发请求三个列表，非激活页签的 `.semi-table`/`.semi-select` 还会干扰既有浏览器回归和读屏顺序。按需挂载并懒加载两个新面板。
- **把供货商与反馈待办直接计入 `staffTicketUnread`。** 改动少一个字段；但工单回归脚本以该值断言工单未读，语义也会从“未读消息”变成“待办总数”。新增独立字段，红点和铃铛在使用处求和。

## Verification

- 前端（本分支）：`bun run check:language-resources`（17 种语言补齐 81 条文案、占位符一致）、`bun run build`、`bun run test:tickets`、`node --test scripts/console-ticket-mj.browser.mjs`、`bun test scripts/top-navigation.test.jsx` 通过。
- `web/scripts/desktop-feedback.browser.mjs` 改为未设置 `DESKTOP_FEEDBACK_TEST_URL` 时自启 `dist` 预览，验证旧路由跳转到 `?tab=desktop-feedback`、原有筛选/详情/转义/保存失败重试/列表失败重试/390px，以及保存后计数刷新、页签徽章消失和普通用户不触发管理请求。
- `web/scripts/partner-apply.browser.mjs` 用隔离 API fixture 跑构建产物：别名跳转、侧栏入口、必填/空主机名/密钥拦截、`sk-zhangsan` 放行、模型去重、提交载荷、重置与历史刷新、失败重试、普通用户访问管理深链与旧路由均不发管理请求；管理员侧栏无旧入口、红点展开/折叠可见、铃铛直达按钮、三页签按需挂载、筛选参数与迟到响应隔离、联系方式复制、状态与内部备注保存后计数刷新、`?id=` 深链（含已挂载时站内跳转到另一条）与旧客户端反馈深链。截图覆盖 1440/390 与亮/深色（含原生深色启动），输出到系统临时目录。
- 后端接口、三库兼容与 `-race` 由并行后端分支验证；真实前后端联调在集成阶段补记。

## Consequences

- 管理员只需看一个入口和一个红点，三类待办共用一次计数请求；代价是工单管理页面承担三种领域的 UI，后续新增审核类事务应优先评估是否同样以页签接入，而不是再开侧栏入口。
- 前端校验规则与后端是两份实现，修改枚举、长度或密钥规则时 must 同步 `partnerApplyShared.js` 与服务端，否则用户会看到前端放行、后端拒绝的错误提示。
- 旧书签 `/console/desktop-feedback` 继续可用；保存在用户或站点配置里的 `admin.desktopFeedback` 被前端忽略，后端默认配置同步移除。
- 工单原有约定见[站内工单与封禁申诉](2026-11-18-support-tickets.md)，客户端反馈的数据与脱敏边界见[客户端报错反馈](2026-10-26-desktop-feedback.md)；两者底层模型不变。
