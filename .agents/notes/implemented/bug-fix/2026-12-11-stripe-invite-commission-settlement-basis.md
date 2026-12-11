# Agent Note: Stripe 钱包充值返佣按结算实付金额折算

Status: implemented

## Problem

Stripe 结算 3 USD 的充值，过去有没有返佣、返多少，取决于付款人看见的币种。无 CNY 呈现的手动和自动充值会漏返，同一笔支付若呈现为 20.80 元，则连同展示汇率的溢价一起计佣。原因是返佣复用了发票的 `TopUp.CNYPaymentAmount()`。

## Decision

`TopUp.inviteCommissionAmounts()` 为即时入池、未版本化 pending 对账、档位分配和月池校准提供完整返佣基数及人民币等值；资格累计使用独立的 `inviteCommissionPaidCNY()`，避免将 quota 定价校验带入资格判断。Stripe 钱包充值通过 `InferPaymentProvider` 和 `resolveTopUpPaymentOrderType` 识别。入池与对账在事务中从数据库读取 `amount` 和 `trade_no`，`Amount == 0` 且单号以 `sub` 开头（忽略大小写）的 Stripe 订阅镜像继续走 `CNYPaymentAmount()` 路径。

对带有效结算币种的 Stripe 钱包实付记录，quota 基数为 `floor(PaidMoney × QuotaPerUnit / StripeUnitPrice)`，档位人民币等值为 `PaidMoney × Price / StripeUnitPrice`。两者分别用十进制乘除计算。前者取整数商并检查 int64 上限。后者保留分子和除数，单笔分配向下取分，资格累计按精确分数比较 1 元门槛。三笔各值 1/3 元的充值可以达标。

入池及台账重算要求 `PaidMoney`、`StripeUnitPrice`、`Price`、`QuotaPerUnit` 都为有限正数；Stripe 钱包资格则只依赖有效实付、`StripeUnitPrice` 和 `Price`，不读取 `QuotaPerUnit`，避免支付能力配置影响人民币资格。Stripe 订单缺实付或有效币种时跳过，旧 pending 缺证据记 `paid_money_missing`。单价配置错误时写系统错误日志，新订单跳过返佣且不创建台账；修正配置后不会自动追补这些新订单。已存在的 pending 台账仍按退避重试，未结月份校准会在配置错误时回滚，修正配置后可重新结算或校准。其他支付商和订阅镜像的返佣基数沿用 `CNYPaymentAmount()` 及既有 quota 换算。发票继续读取原 CNY 实付或呈现金额及既有兼容回退。

## Existing notes audit

- 支付时快照、后台重试和无台账历史单的处理属于[实时返佣结算](../feature/2026-10-31-invite-realtime-settlement.md)。
- 收益矩阵、整数分和月度限额属于[档位返佣引擎](../feature/2026-11-18-invite-tier-commission-engine.md)。
- `auto_*` 扣款成功后进入同一 TopUp 支付事务，授权与扣款规则见[钱包自动充值](../feature/2026-11-24-wallet-auto-topup.md)。
- 活跃笔记中的 Stripe 入口展示和套餐续费分别涉及 UI 与订阅协议，两者均未定义钱包返佣基数。

## Alternatives considered

- **A1，优先 CNY 呈现、缺失时回退。** 能恢复纯 USD 订单的返佣，但等额结算仍会因客户选择了不同展示币种而产生不同佣金。
- **手工维护 USD 汇率。** 可以直接查到美元折合金额，但引入第二套站点定价，需要处理汇率与 `StripeUnitPrice` 不同步及非美元结算的情况。
- **直接用 `TopUp.Money`。** 到账时即可取得该值，但赠送权益、分组倍率与实际扣款可以不同，折扣后会按原权益多返。

## Verification

`go vet ./model/`、`go test -race ./model -run 'Test.*Invite|Test.*Commission|Test.*Invoice|Test.*TopUp|Test.*Stripe' -count=1`、`go test ./model ./controller ./service -count=1`、`make verify-notes` 和 `git diff --check` 验证代码与笔记。模型测试覆盖 USD/CNY、USD/HKD、USD/ZAR、无呈现、折扣、`auto_*`、订阅镜像、资格临界点、错误 Stripe 单价跳过、非 Stripe 资格与定价解耦、月池系数及旧 pending。既有发票回归覆盖有 CNY 呈现时的票面金额及纯 USD 的拒开结果。

`Price=0.2`、`StripeUnitPrice=0.03`、`QuotaPerUnit=500000` 时，实付 3 和 150 分别得到 50,000,000 与 2,500,000,000 quota，人民币等值分别为 20 和 1,000。`git grep CNYPaymentAmount` 可核对两处发票调用及返佣中的兼容分支。

## Consequences

`StripeUnitPrice` 应与站点 Stripe 结算币种的单价一致。支付时写入的台账快照保留原值，未版本化 pending、资格历史累计和未结月份的池基数在计算时读取站点定价。月池汇总仍扫描当月的成功支付，不为无台账历史订单补建逐单返佣。此次仅涉及金额计算和既有字段读取，数据库无需迁移。

Stripe 钱包返佣只校验 `PaidCurrency` 的格式是否有效，不按币种做汇率换算。历史重算直接按当前 `StripeUnitPrice` 折算订单原始 `PaidMoney`。因此，只要还有未结月份或未版本化 pending 台账，就应保持站点 Stripe 结算币种不变。
