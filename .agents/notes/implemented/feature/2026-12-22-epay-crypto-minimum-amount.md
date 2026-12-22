# Agent Note: Epay 稳定币最低交易金额说明与门槛校验

Status: implemented

## Problem

Meta API 通过 Epay / BEpusdt 支持 USDT 与 USDC 共 12 个网络组合（订单以 CNY 计价，实际代币数量由收银台换算）。此前稳定币最低交易金额门槛（默认 5 USDT / 5 USDC）在钱包管理与服务端存在多处断层：

1. 前端仅在选中稳定币后展示通用网络说明，未告知最低 5 USDT / 5 USDC 交易额门槛。
2. 原有 `PayMethods[].min_topup` 按站点充值额度计数，受 `Price`、`TopupGroupRatio` 和 `AmountDiscount` 影响，无法表达链上实付下限，且对按 CNY 定价的订阅套餐无效。
3. 钱包充值页在低额档位直接禁用低于 `min_topup` 的支付按钮，仅靠桌面端 Tooltip 说明，移动端无法查看原因，也无法点选稳定币查看说明；`TOKENS` 显示模式下前后端单位及整单位约束亦存在偏差。
4. 后端 `RequestEpay` 与 `SubscriptionRequestEpay` 未校验单支付方式的最低额度或最低实付金额，低额请求会先写入 `pending` 订单再在收银台失败；计价与网关参数舍入路径也不统一。

## Decision

复用 `PayMethods` JSON 数组（零数据库迁移，SQLite / MySQL / PostgreSQL 全兼容），对 USDT 与 USDC 全部 12 个网络落地统一的最低交易金额说明、后台配置与前后端门槛校验：

1. **配置契约与服务端并发安全**：
   - 在 [payment_setting.go](../../../../setting/operation_setting/payment_setting.go) 与 [option.go](../../../../model/option.go) 中校验 `PayMethods`：拒绝 JSON `null`、非字符串值、空白或含首尾空格的 `type`、重复 `type`，以及非法或超范围的 `min_topup`（上限 `1_000_000_000`）、`min_money`（最多 2 位小数）、`min_crypto_amount`（最多 6 位小数）；[payment_setting_old.go](../../../../setting/operation_setting/payment_setting_old.go) 解析失败时不清空既有配置。
   - 新增 `PaymentSnapshot` 与 `FindPayMethod` 在 `OptionMapRWMutex.RLock()` 下原子复制支付配置快照，[topup.go](../../../../controller/topup.go) 的 `GetTopUpInfo`、`GetEpayClient`、`RequestAmount`、`RequestEpay` 共用快照与单次分组倍率计算。
   - `min_crypto_amount` 对 12 个 USDT/USDC 组合缺省按 `5` 生效（无需迁移旧配置），显式填 `"0"` 可关闭；`min_money` 对余额充值与订阅套餐前后端统一硬拦截；`min_topup` 仅作用于余额充值并在后端强制校验。
2. **十进制金额舍入与 `TOKENS` 单位一致性**：
   - [payment_amount.go](../../../../service/payment_amount.go)、[topup.go](../../../../controller/topup.go) 和 [subscription_payment_epay.go](../../../../controller/subscription_payment_epay.go) 统一以 `decimal.Round(2)` 确定最终人民币金额，并复用同一结果做门槛比较（含 `>= 0.01` 边界）、订单入库和 Epay `Money` 参数；未通过门槛时直接返回错误，不写入 `pending` 订单。
   - `GetTopUpInfo` 下发 `effective_min_topup`、`effective_stripe_min_topup`、`pay_methods[].effective_min_topup`、`usd_exchange_rate` 及用户级精确 `epay_unit_price`；`RequestAmount` 同步返回 `unit_price`（[payment_quote.go](../../../../controller/payment_quote.go)）。
   - `TOKENS` 模式下前后端统一使用换算后的有效门槛，并在 Epay（[topup.go](../../../../controller/topup.go)）、Waffo（[topup_waffo.go](../../../../controller/topup_waffo.go)）及前端校验中要求充值数量为 `QuotaPerUnit` 整数倍，避免实付与到账不一致；确认弹窗（[PaymentConfirmModal.jsx](../../../../web/src/components/topup/modals/PaymentConfirmModal.jsx)）统一使用 `formatPresetQuota`，避免重复乘以 `QuotaPerUnit`。
   - 前端 [epayMethods.js](../../../../web/src/helpers/epayMethods.js) 使用 `BigInt` 实现与服务端一致的半向上分运算（`parseMoneyToCents` / `multiplyMoneyToCents`），用于套餐列表、购买弹窗、门槛比较和推荐调档。
3. **后台设置与钱包交互**：
   - [SettingsPaymentGateway.jsx](../../../../web/src/pages/Setting/Payment/SettingsPaymentGateway.jsx) 在「虚拟币支付」区提供 6 位小数 `min_crypto_amount`（默认 5，失焦自动规范 `.5`→`0.5`，未编辑失焦不覆盖单网络自定义配置）和可选 2 位小数 `min_money` 批量设置，无已启用网络时禁用输入并提示，按站点汇率显示折合人民币参考值，并展示结构化字段校验错误。
   - [RechargeCard.jsx](../../../../web/src/components/topup/RechargeCard.jsx)、[index.jsx](../../../../web/src/components/topup/index.jsx)、[walletFormat.js](../../../../web/src/components/topup/walletFormat.js)、[PaymentConfirmModal.jsx](../../../../web/src/components/topup/modals/PaymentConfirmModal.jsx) 与 [CryptoPaymentNotice.jsx](../../../../web/src/components/topup/CryptoPaymentNotice.jsx) 保持主充值页清爽（点击「充值」前不前置展示稳定币说明条、低额警示条、按钮门槛角标或覆盖预设卡价格，支付方式按钮与「充值」按钮保持可点选），自动匹配同时校验网关级与方式级最低数量，且区分系统自动选中与用户手动选择（真实分组报价返回后自动重匹配）。
   - 点击「充值」后在 [PaymentConfirmModal.jsx](../../../../web/src/components/topup/modals/PaymentConfirmModal.jsx) 内统一展示单条说明或警示（绝不叠放两条提示）：达标时展示蓝色网络/最低额说明；低于硬门槛时展示红色拦截警示、禁用「确定」并提供一键调档按钮；仅未配置 `min_money` 且预计 CNY 实付低于 `min_crypto_amount × usd_exchange_rate` 时展示合并后的黄色软提醒（含网络防跨链提示）与一键调档按钮，不硬锁下单。点击「调整为 {{amount}}」直接在弹窗内更新额度并即时重新报价，达标后可直接点「确定」。
   - [SubscriptionPlansCard.jsx](../../../../web/src/components/topup/SubscriptionPlansCard.jsx) 通过 `paymentBucket(m.type) === 'epay'` 排除 Waffo 通道；[SubscriptionPurchaseModal.jsx](../../../../web/src/components/topup/modals/SubscriptionPurchaseModal.jsx) 下拉展示门槛、按十进制校验 `min_money`，以单条互斥提示（红色拦截 / 黄色软提醒 / 蓝色说明）呈现并提供遵循 `renew`/`stack` 上限的一键调份数按钮。
   - 补齐 17 种前端语言资源（`web/src/i18n/locales/*.json`）。

## Related decisions

- [稳定币多网络配置](../../implemented/feature/2026-10-09-epay-crypto-networks.md)：部分重叠，本篇在其 `PayMethods` 单一配置来源和 12 个 USDT/USDC 组合上扩展门槛字段与校验，不改变网络清单、CNY 订单与 Epay 签名回调契约。
- [单通道 TRC20 接入](../../implemented/feature/2026-10-09-epay-usdt-trc20.md)：部分重叠，继续遵守“new-api 不独立换算链上最终币额、由收银台确定精确数量”的边界。
- [钱包档位报价与结算布局](../../implemented/feature/2026-12-04-wallet-preset-quotes.md)：部分重叠，保留单次报价与预设自动匹配习惯，并允许低额档位主动点选受限支付方式查看说明和一键调档。
- [Stripe 支付展示](../../implemented/feature/2026-10-12-stripe-checkout-display.md)、[钱包经典布局](../../implemented/feature/2026-10-30-wallet-classic-layout.md)、[发票与支付记录](../../implemented/bug-fix/2026-12-13-payment-invoice-status.md)：无关，不改变账单记录、开票或 Stripe 计费语义。

## Alternatives considered

- **仅在前端写死静态文案**：改动最小，但无法适配不同网络或后续网关门槛调整，也无法在下单前阻止低额请求写入无效 `pending` 订单，因而否决。
- **未配置 `min_money` 时按站点静态汇率做服务端硬拦截**：实现简单，但 USDT/USDC 兑 CNY 汇率在 BEpusdt 侧实时波动，静态汇率硬拦截可能误拒临界合法订单；改为“显式配置 `min_money` 时前后端硬拦截，未配置时前端按参考汇率软提醒 + 一键调档”。
- **实时请求 Epay / BEpusdt 查询链上汇率与动态限额**：精度最高，但需跨仓库改造网关协议并在每次选档时增加外部同步依赖，且违背既有“new-api 不独立换算最终币额”的边界，因而否决。

## Testing

- Go 后端：`go vet`、`go test -race` 及定向回归（[payment_setting_test.go](../../../../setting/operation_setting/payment_setting_test.go)、[topup_epay_usdt_test.go](../../../../controller/topup_epay_usdt_test.go)）覆盖 `PayMethods` 校验、12 网络门槛、`TOKENS` 换算与 Epay/Waffo 整单位拦截、半分舍入（`34.675 → 34.68`）、`0.01` 边界、套餐 `min_money` 不写 `pending` 订单，以及 `PayMethods` / `PayAddress` / `Price` / `MinTopUp` / `amount_discount` / `TopupGroupRatio` 并发更新竞态检查；全量 `go build ./...` 通过。
- 前端单测与语言门禁：`bun test src/helpers/epayMethods.test.js src/components/topup/walletFormat.test.js`（52 项测试、310 项断言）、`bun run check:language-resources`（17 种语言全部一致）、定向 ESLint / Prettier、`bunx vite build` 与既有节点测试（`wallet-payment-request`、`payment-navigation`、`payment-record-view`、`subscription-payment`）全部通过。
- 浏览器端到端回归（[wallet-crypto-minimum.browser.mjs](../../../../web/scripts/wallet-crypto-minimum.browser.mjs)）：7 项 Chromium 用例覆盖软提醒与确认弹窗调档、硬拦截、390px/1440px 明暗模式无溢出、`TOKENS` 模式、分组倍率自动切换 vs 手动选方式、显式 `min_money` 抑制软提醒及套餐 `renew`/`stack` 上限、后台 6 位小数（`5.123456`、`0.000001`、`.5→0.5`、7 位拒绝、混合配置失焦保留）、套餐 `32.035→32.04` 列表与弹窗一致且排除 Waffo，以及混合网关 `500,000` 自动切 Waffo 与 `750,000` 非整数倍拦截。
- 经 `codex/gpt-6.3-astra` 多轮审查并最终通过复审。

## Consequences

- **收益**：全部 12 个 USDT/USDC 网络开箱即明确提示最低 5 USDT / 5 USDC 交易额并提供一键调档；管理员可零迁移细粒度配置或关闭门槛，配置 `min_money` 后前后端按同一十进制分精度拦截并杜绝无效 `pending` 订单；移动端无需悬停 Tooltip 即可查看受限原因。
- **代价与边界**：未配置 `min_money` 时，前端软提醒基于站点 `USDExchangeRate` 计算，最终链上币额与放行仍以 Epay / BEpusdt 收银台实时汇率为准，管理员需在汇率波动较大时自行填写留有余量的 `min_money` 切换为确定性拦截；`TOKENS` 模式要求输入为 `QuotaPerUnit` 整数倍以保证实付与到账一致。
