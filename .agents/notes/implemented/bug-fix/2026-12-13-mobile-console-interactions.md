# Agent Note: 手机控制台的侧栏触摸边界和弹层可达性

Status: implemented

## Problem

390px 触摸视口下，工单创建、详情和日志列设置使用 600、800、448px 宽的弹窗，左侧控件落到屏外。打开日期面板后，`innerWidth` 和文档宽度同时增长到 568px，可视宽度仍是 390px。打开侧栏后点右侧仍能创建工单或切换充值预设，滑动会滚动正文。改版前的 e9dfbefd9 与 f68f0df74 都能复现工单创建、日志选列与日期越界、菜单点透和背景滚动，不能根据改版时间推定来源。

弹窗放得下也不代表可用。三类日志把隐藏列计入全选，普通用户点全选无变化，改选后取消也会保存。任务日志还显示了仅管理员可用的用户列。320px 账单输入订单号并按状态过滤后，输入框只剩 12px，重置按钮落在遮罩上。

## Decision

- [布局](../../../../web/src/components/layout/PageLayout.jsx)在顶栏下方用遮罩接收外部点按，正文设为 inert；[样式](../../../../web/src/index.css)只在遮罩存在时限制根滚动，不和 Semi 争写 body 的内联锁。[侧栏](../../../../web/src/components/layout/SiderBar.jsx)独立滚动，手机收起直接关闭，只有桌面折叠修改偏好。
- 非居中的普通弹窗在手机按容器限宽，保留已有居中表单的尺寸规则。[创建工单](../../../../web/src/pages/Ticket/index.jsx)在手机将标签置顶，[详情](../../../../web/src/pages/Ticket/TicketDetail.jsx)允许元信息换行。账单对实际嵌套的弹窗限宽，[关键词与按钮](../../../../web/src/components/topup/modals/history/PaymentRecordsTab.jsx)按空间换行。
- 三类日志复用[时间范围字段](../../../../web/src/components/common/ui/LogDateRange.jsx)。窄屏纵排双月，横屏短窗口限制月份滚动区高度，时间滚轮有独立的最小高度。Semi 的 `needConfirm` 仍在选择预设时触发 `onChange`，直接使用 Form.DatePicker 会导致取消也改值。手机用同一 `withField` 字段只在确认或清空时回写，桌面保留即时编辑。
- [列设置](../../../../web/src/components/common/ui/LogColumnSelector.jsx)根据各页面传入的角色可选列计算全选和半选。重置、选列和计费显示修改只改草稿；至少选一列才能确认，确认后由原 hook 写入角色偏好。保留[打开列设置切入完整视图](../feature/2026-10-29-model-detail-log-view.md)的行为。维持 Semi 弹窗挂载并切换 visible，避免开发模式下条件挂载时弹窗未显示。

## Alternatives considered

- 原生手机日期控件可省去弹层布局，但需重复处理预设、校验、起止时分秒及已有表单状态。保留 Semi 能复用原有字段和查询契约。
- 仅隐藏页面横向溢出虽能消除横滚条，但不能让用户点到负坐标的控件。仅增加侧栏外点击监听也不能阻止底层操作先触发。
- 只改全选判断可修正显示，但取消仍会写入偏好；事后回滚还会让未确认值短暂生效。

## Consequences

[原有控制台流程](../architecture/2026-12-04-wave4-console-closure.md)、[日志筛选快照](../feature/2026-10-30-log-visible-filters.md)和[账单归属](../architecture/2026-12-04-console-form-views.md)不变。工单走[本人路由](../../../../router/ticket-router.go)和[工单读写](../../../../controller/ticket.go)；[钱包询价](../../../../controller/topup.go)不创建订单，[支付记录](../../../../controller/payment_record.go)和日志沿用[现有权限](../../../../router/api-router.go)。不改模型、计费、时间单位和分页。手机选日期多一步确认。Semi 升级时应回归弹层结构、滚轮高度和取消语义。

## Verification

[浏览器回归](../../../../web/scripts/mobile-console.browser.mjs)在 Vite 生产模式构建和本地合成 API 上通过 11 项 Chrome 触摸测试：320、360、390px 竖屏和 667×375 横屏；覆盖遮罩阻断询价、菜单内外滚动、导航及折叠偏好，账单筛选和重置，工单创建至回复，三种日志的角色选列、取消和确认、结束时间滚轮及近 7 天查询、管理员横屏日期取消。另验收深色手动跨月、点空白放弃修改、Esc、跨断点收起、1440px 双月及桌面输入。旧版侧栏、工单、绘图日志、顶栏、令牌、使用日志视图脚本和 40 项相关单测通过。未连接真实账号、支付服务或生产数据库，未在实体手机或 Safari 验证。
