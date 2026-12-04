# Agent Note: 工单申诉、绘图日志、订阅跳转与令牌回归收口

Status: implemented

## Problem

工单详情的迟到响应可能关闭正在查看的工单，绘图日志的延迟重置可能提交旧条件。订阅订单异步返回后打开新窗口会受到浏览器限制。两套令牌浏览器脚本依赖旧单选控件，无法验证当前表单的保存载荷。

## Decision

- 管理队列复用用户工单面板。管理和申诉详情按工单 ID 与请求序号隔离响应，卸载时作废在途读取。申诉路由走公开查额页的独立布局分支。仅替换页面内部顶栏会造成实际路由出现双顶栏，组件级夹具无法发现这个问题。
- 绘图日志沿用任务日志的工具栏布局。重置时同时把新时间范围和空筛选交给表单及第一页请求。请求序号决定哪些响应可以更新数据行、分页、错误及加载状态。
- 订阅订单复用钱包的同标签页跳转与表单提交工具。跳转校验通过后关闭购买弹窗，校验失败保留续费目标、支付方式和份数。[已购订阅视图](../../../../web/src/components/topup/SubscriptionStatus.jsx)负责展示到期时间与期末取消续费。
- 令牌回归在 Vite 临时入口挂载实际编辑器和测试弹窗，使用 puppeteer-core 驱动本机 Chrome。夹具记录写入载荷并允许测试控制指定请求的完成顺序，覆盖选择器、账号切换、关闭重开及跨令牌保存。见[分组选择决策](../feature/2026-11-07-token-group-multi-picker.md)和[钱包支付成本](../feature/2026-11-05-wallet-payment-costs.md)。

## Alternatives considered

- **在订阅购买中继续保留 `window.open('_blank')` 新标签页打开** — 新标签页可保留原钱包页停留状态，但在 `await API.post` 异步返回后浏览器已丢失瞬时用户激活态，移动端 Safari 与现代桌面浏览器会直接拦截弹窗，且缺少 URL 协议校验；复用 `paymentNavigation.js` 同标签页跳转与钱包主充值体验完全一致。
- **安装 `playwright` 运行旧令牌浏览器脚本并仅做最小选择器替换** — 可少改测试脚手架代码，但会引入额外依赖与浏览器二进制体积，且旧断言本身基于已废弃的单选与必答 Auto 逻辑；改用仓库标准 `puppeteer-core` 重写更轻量且与工单、发票回归工具链一致。

## Consequences

工单队列的首个多选框保留待处理状态筛选，清空后查询全部。申诉页的品牌、语言和主题控件不会抢占创建表单的首个输入框。订阅支付在当前标签页继续，份数和续费限制由购买表单执行。浏览器回归需要本机 Chrome，可用 CHROME_PATH 或 PUPPETEER_EXECUTABLE_PATH 指定路径。

## Testing

- 工单常规与竞态脚本通过。[响应式回归](../../../../web/scripts/console-ticket-mj.browser.mjs)覆盖详情关闭重开后的迟到错误、绘图筛选编码、立即重置和请求失败恢复。
- [令牌创建](../../../../web/scripts/token-create-selector.browser.mjs)与[路由测试](../../../../web/scripts/token-routing.browser.mjs)通过，包含保存失败重试、历史配置、目标分组载荷及移动端布局。
- [订阅支付回归](../../../../web/scripts/subscription-payment.test.mjs)与 payment-navigation.test.mjs 通过。使用合成订单校验 Stripe、Creem 的 GET 和 EPay 的 POST、非法地址留在弹窗、购买及叠加上限、指定续费目标与期末取消续费。
- 真实 Chrome 打开构建产物的四个路由和关联弹窗，接口提供本地测试数据。390px、1440px 的亮暗模式均无页面横向溢出及 pageerror。17 语言检查、ESLint、Prettier、前端构建及五个公开路由预渲染通过。
