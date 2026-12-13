# Agent Note: 支付记录按原订单核对发票状态

Status: implemented

## Problem

[账单](../../../../web/src/components/topup/modals/TopupHistoryModal.jsx)以发票明细主键建索引，读取时使用订单类型与原订单编号。已开票的充值再次显示申请入口。取最近 100 张发票也无法覆盖历史支付或管理员跨用户查询。

## Decision

复用已有的[支付查询](../../../../controller/payment_record.go)，仅账单请求携带 `include_invoice_status=1`。对已鉴权且已分页的成功记录[批量查询](../../../../model/payment_invoice_status.go)同用户、同类型、同订单的状态，已开票优先于申请中，再优先于已驳回。成功支付的 `invoice_status` 为空字符串表示未查到申请。旧服务或状态查询失败时省略字段，页面回退到最近 100 张发票，按原订单关联。保留发票详情的明细主键。

从支付记录打开[申请](../../../../web/src/components/topup/modals/history/InvoiceApplyModal.jsx)时传 `preferred_order_type` 和 `preferred_order_id`。[候选查询](../../../../model/invoice.go)在本人已通过开票资格的集合中将命中项移到首位，再分页，防止旧订单被首屏截断。无匹配或从通用入口打开时沿用原有顺序。

## Alternatives considered

逐页拉取全部发票会把无关资料下载到浏览器，管理员的读取量还会随全站交易增长。仅调整索引键会遗漏旧记录。

## Consequences

不改变数据表、写入或开票资格。范围与[手机账单](2026-12-13-mobile-billing-open.md)有交集，本文独立记录服务端查询契约。已有钱包布局和控制台表单笔记继续约束入口与操作。


## Verification

- [模型测试](../../../../model/payment_invoice_status_test.go)覆盖 101 笔更新申请、驳回重申、不同用户、同编号不同订单类型及待支付排除。[接口测试](../../../../controller/payment_record_test.go)核对默认不加字段、本人及管理员权限范围、无发票抬头外发、目标订单跨页置顶、已占用及他人订单排除。本地 SQLite 下 model 和 controller 涉及 PaymentRecord、PaymentInvoiceStatus、Invoice、AffWithdrawal 的 87 个顶层用例通过。未连接生产、MySQL 或 PostgreSQL。
- [触摸回归](../../../../web/scripts/mobile-console.browser.mjs)校验旧服务明细主键与原订单编号不同、新字段存在时不下载发票列表、连续打开两笔订单时的目标参数和勾选金额。新查询能力需要配套后端，旧服务的回退范围仍为最近 100 张。
