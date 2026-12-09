# Agent Note: 发票明细区分平台、网关和支付机构交易号

Status: implemented

## Problem

用户拿钱包凭证核对发票时，平台订单号无法直接定位支付机构的交易。历史申请还可能只记有 Stripe 渠道名，缺少实际付款方式。横版交易明细同时列出几种长单号后，两笔交易的证明也可能把落款和公章挤到第二页。

## Decision

充值订单、套餐订单及其充值镜像、发票申请明细共用三项支付信息。`trade_no` 始终标识平台订单。网关、支付机构和实际付款方式各有自己的来源。

| 明细字段 | EPay | Stripe |
| --- | --- | --- |
| `provider_trade_no` | 已验证回调或订单查询中的网关 `trade_no` | 使用 Charge ID。只有 PaymentIntent ID 时先保存它，取得 Charge 后可升级，重复事件保留已知 Charge |
| `channel_trade_no` | 取 `api_trade_no`，缺失时取 `bill_trade_no`。长数字保持原始数字串 | 取微信或支付宝支付详情的 `transaction_id`。普通银行卡没有这项数据时留空 |
| `actual_payment_method` | 网关报告的 `type` | Charge 的 `payment_method_details.type`。详情据此区分微信、支付宝和银行卡，缺证据时仅显示 Stripe |

支付回调复用原入账事务保存已有信息。需要查单时，入账之后按订单合并重复任务，限制并发和单次查询时间。相同事件重投只补证据。创建发票时从订单复制这三项。管理员 `GET /api/user/invoices/:id` 与本人 `GET /api/user/invoices/self/:id` 都先读申请快照，再从同一用户、匹配的本地订单逐项补空。读取只影响本次响应。相同规则用于两类发票列表，按本页关联的订单批量读取。

管理员可在待审核或已开票的平台订单详情触发 `POST /api/user/invoices/:id/sync-payment-refs`。服务端按需向 EPay 或 Stripe 查单，逐笔在事务中复核申请状态及订单归属，更新申请明细、充值订单及匹配的套餐订单。成功响应的 `data.invoice` 是更新后的详情，`data.synced` 是实际写入发生变化的明细数，`data.warnings` 是逐项警告数组。部分失败仍可返回已写入的结果。人工转账沿用申请凭证，已驳回申请拒绝同步。

详情与浏览器打印共用展示逻辑，按支付机构、网关、平台的顺序分行去重，只有平台号时沿用原订单编码。横版 A4 把净表宽的 35% 留给交易号，压缩签章区前的空白，保留长表自然分页。管理员生成附件时将同一份 HTML 交给 Go 服务端 Chromium。

## Existing capability and note audit

- 部分重叠。原生 PDF 决策负责渲染及附件优先级，最低金额决策负责订单资格和手续费计算。本次分别扩展打印明细和快照字段，两项原决定继续适用。[原生发票 PDF](2026-10-27-invoice-native-pdf.md) · [最低人民币开票金额](../feature/2026-11-03-invoice-minimum-amount.md)
- 关联入口。钱包发票列表与详情沿用入口组件管理请求，支付方式和单号标签使用全站词典。续费与自动充值沿用各自已验证的支付记录，发放逻辑由各自决策负责。[账单子视图](../architecture/2026-12-04-console-form-views.md) · [全站语言](../feature/2026-10-25-site-language.md) · [Stripe 续费](../feature/2026-11-24-stripe-renewal.md) · [钱包自动充值](../feature/2026-11-24-wallet-auto-topup.md)
- 其余关键词命中属于钱包布局、报价、看板、返佣、企业空间、工单、通知、音色、控制台回归和发布流程。有些引用发票作为测试或示例，均不定义交易号来源和补录权限。活跃提案和否决记录中未找到同一决定。

## Alternatives considered

- 每次读详情都向上游查单，可以省掉显式同步入口。但打开列表、预览和生成附件会重复承担外部查询延迟，查看旧申请也会依赖上游可用性，因此 GET 只读本地数据。
- 用第三方单号覆盖平台 `trade_no`，可以沿用原有单列布局。但三个编号服务于不同的查询，覆盖后会丢失订单与原付款记录的关联。保留三层编号，通过调整列宽和签章间距适配纸面。

## Verification

真实 Gin 路由和内存 SQLite 复用同一笔合成订单验证管理员与本人详情的 JSON 字段。GET 保留已有快照值并展示本地补空结果，管理员 POST 才将较完整的值写回。回归也检查跨用户读取、普通用户同步以及未登录同步的权限边界。模型和控制器用例覆盖重投、回滚、部分失败和银行卡缺少支付机构号。`TestPaymentRefsSchemaAcrossDialects` 核对 SQLite、MySQL 和 PostgreSQL 的 GORM 类型、默认值和索引定义，后两项使用方言 dry-run。

`invoice-payment-refs.browser.mjs` 用真实组件和模拟 HTTP 响应覆盖双击、切换详情、部分成功、错误提示和本人只读，检查 1440px 桌面与 390px 手机。`invoice-send.browser.mjs` 覆盖审批、失败重试、取消附件和重发。Node 的模板、附件及 17 种语言检查共 38 项通过。`invoice-pdf.browser.mjs` 默认服务端对照覆盖 7 类文档，本机共 22 页，逐页尺寸、提取文字和像素一致。其中含两笔长单号的横版正式证明占 1 页，落款和公章均在该页。Go 全量编译、四包常规与定向竞态测试、启用 Chromium 的 PDF/邮件集成测试均通过。

## Consequences

用户可以用支付机构号核对原凭证，管理员可在历史订单上重试补录。三张表增加非空、默认空串的字段和单号索引，旧数据按需补齐。上游暂缺记录或不提供机构号时，仍只能展示已有证据。同步只更新支付元数据，已保存的 PDF 仍按原附件重发规则复用，更新历史附件需要显式替换文件。
