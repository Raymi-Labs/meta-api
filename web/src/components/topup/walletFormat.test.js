/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { expect, test } from 'bun:test';
import {
  computeMinimumEligibleCount,
  estimatePrice,
  evaluatePaymentThresholds,
  formatInteger,
  formatPresetQuota,
  meetsPaymentHardThresholds,
  paymentBucket,
  presetGrid,
  quoteBasis,
  resolvePayMethod,
  recommendedPreset,
} from './walletFormat';

test('额度遵循显示币种，数值分组并消除浮点尾差', () => {
  expect(formatInteger(null)).toBe('—');
  expect(formatPresetQuota(5000, { type: 'USD', symbol: '$', rate: 1 })).toBe(
    '$5,000',
  );
  expect(formatPresetQuota(1001, { type: 'CNY', symbol: '¥', rate: 7.1 })).toBe(
    '¥7,107.1',
  );
  expect(
    formatPresetQuota(10, { type: 'CUSTOM', symbol: '⚡', rate: 1 }, 2),
  ).toBe('⚡10.00');
  expect(formatPresetQuota(5000, { type: 'TOKENS' })).toBe('5,000');
});

test('通道单位价剔除源折扣，再应用目标折扣', () => {
  expect(['alipay', 'stripe', 'waffo', 'waffo:2'].map(paymentBucket)).toEqual([
    'epay',
    'stripe',
    'waffo',
    'waffo',
  ]);
  const basis = quoteBasis({ amount: 18, currency: 'CNY' }, 100, 0.9);
  expect(basis.currency).toBe('CNY');
  expect(estimatePrice(basis, 500, 0.8)).toBe(80);
  expect(estimatePrice(undefined, 10)).toBeNull();
});

test('推荐档优先100，末格补齐每行', () => {
  const presets = (values) => values.map((value) => ({ value }));
  expect(recommendedPreset(presets([100, 200, 300]))).toBe(100);
  expect(recommendedPreset(presets([1, 2, 3]))).toBe(2);
  expect(recommendedPreset([])).toBeNull();
  for (let n = 0; n < 20; n++) {
    const { columns, span, mobileSpan } = presetGrid(n);
    expect((n + span) % columns).toBe(0);
    expect((n + mobileSpan) % 2).toBe(0);
  }
  expect(presetGrid(5).columns).toBe(3);
  expect(presetGrid(7).columns).toBe(4);
});

test('自定义输入保留已选方式，预设或停用时切换到可用方式', () => {
  const methods = [
    { type: 'alipay', min_topup: 1 },
    { type: 'wxpay', min_topup: 10 },
  ];
  for (const count of ['', 1, 15, 150]) {
    expect(resolvePayMethod(methods, 'wxpay', count, null, () => true)).toBe(
      'wxpay',
    );
  }
  expect(resolvePayMethod(methods, 'wxpay', 1, 1, () => true)).toBe('alipay');
  expect(resolvePayMethod(methods, 'wxpay', 10, 10, () => true)).toBe('wxpay');
  expect(
    resolvePayMethod(methods, 'wxpay', 150, null, (type) => type === 'alipay'),
  ).toBe('alipay');
  expect(resolvePayMethod(methods, '', 150, null, () => true)).toBe('alipay');
  expect(resolvePayMethod([], 'wxpay', 150, null, () => true)).toBe('');
});

test('稳定币默认 5 USDT/USDC 软提示与配置 min_money 硬拦截互不混淆', () => {
  const usdtSoft = { type: 'usdt.trc20', name: 'USDT / TRC20' };
  const softEval = evaluatePaymentThresholds({
    method: usdtSoft,
    count: 2,
    minTopUp: 1,
    estimatedMoney: 14.6,
    currency: 'CNY',
    usdExchangeRate: 7.3,
  });
  expect(softEval.hardBlocked).toBe(false);
  expect(softEval.softCryptoWarning).toBe(true);
  expect(softEval.minCryptoAmount).toBe(5);
  expect(softEval.cryptoCoin).toBe('USDT');
  expect(softEval.referenceMoney).toBe(36.5);
  expect(softEval.targetMoney).toBe(36.5);

  const usdcOk = evaluatePaymentThresholds({
    method: { type: 'usdc.base', name: 'USDC / Base' },
    count: 5,
    minTopUp: 1,
    estimatedMoney: 36.5,
    currency: 'CNY',
    usdExchangeRate: 7.3,
  });
  expect(usdcOk.hardBlocked).toBe(false);
  expect(usdcOk.softCryptoWarning).toBe(false);

  const usdtHard = {
    type: 'usdt.erc20',
    name: 'USDT / Ethereum (ERC20)',
    min_money: '38',
    min_crypto_amount: '5',
  };
  const hardEval = evaluatePaymentThresholds({
    method: usdtHard,
    count: 5,
    minTopUp: 1,
    estimatedMoney: 36.5,
    currency: 'CNY',
    usdExchangeRate: 7.3,
  });
  expect(hardEval.hardBlocked).toBe(true);
  expect(hardEval.belowMinMoney).toBe(true);
  expect(hardEval.softCryptoWarning).toBe(false);
  expect(hardEval.targetMoney).toBe(38);
  expect(meetsPaymentHardThresholds(usdtHard, 5, 36.5, 'CNY')).toBe(false);
  expect(meetsPaymentHardThresholds(usdtHard, 6, 43.8, 'CNY')).toBe(true);

  // M3: 已显式配置 min_money 且实付满足时，不再触发参考汇率软提醒
  const explicitMinMoneyOk = evaluatePaymentThresholds({
    method: { type: 'usdt.trc20', min_money: '30', min_crypto_amount: '5' },
    count: 5,
    minTopUp: 1,
    estimatedMoney: 31,
    currency: 'CNY',
    usdExchangeRate: 7.3,
  });
  expect(explicitMinMoneyOk.hardBlocked).toBe(false);
  expect(explicitMinMoneyOk.softCryptoWarning).toBe(false);
});

test('H1: TOKENS 模式下按 QuotaPerUnit 对齐数量门槛并支持服务端 effective_min_topup', () => {
  const rawMethod = {
    type: 'usdt.trc20',
    min_topup: '5',
    min_crypto_amount: '0',
  };
  const evalTokens = evaluatePaymentThresholds({
    method: rawMethod,
    count: 500000,
    minTopUp: 500000,
    estimatedMoney: 7.3,
    currency: 'CNY',
    usdExchangeRate: 7.3,
    currencyType: 'TOKENS',
    quotaPerUnit: 500000,
  });
  expect(evalTokens.minimumQuota).toBe(2500000);
  expect(evalTokens.belowQuota).toBe(true);
  expect(evalTokens.hardBlocked).toBe(true);
  expect(
    computeMinimumEligibleCount({
      minimumQuota: evalTokens.minimumQuota,
      targetMoney: evalTokens.targetMoney,
      basis: { currency: 'CNY', unitRate: 7.3 / 500000 },
      discounts: {},
      currencyType: 'TOKENS',
      quotaPerUnit: 500000,
    }),
  ).toBe(2500000);

  // 服务端已下发 effective_min_topup 时不重复相乘
  const serverScaled = {
    ...rawMethod,
    effective_min_topup: '2500000',
  };
  expect(
    evaluatePaymentThresholds({
      method: serverScaled,
      count: 2500000,
      minTopUp: 500000,
      estimatedMoney: 36.5,
      currency: 'CNY',
      usdExchangeRate: 7.3,
      currencyType: 'TOKENS',
      quotaPerUnit: 500000,
    }).hardBlocked,
  ).toBe(false);

  // H1: 非整倍 TOKENS 输入（如 2,750,000）被拦截并建议向上对齐到 3,000,000
  const nonMultiple = evaluatePaymentThresholds({
    method: serverScaled,
    count: 2750000,
    minTopUp: 500000,
    estimatedMoney: 40.15,
    currency: 'CNY',
    usdExchangeRate: 7.3,
    currencyType: 'TOKENS',
    quotaPerUnit: 500000,
  });
  expect(nonMultiple.invalidTokensStep).toBe(true);
  expect(nonMultiple.hardBlocked).toBe(true);
  expect(
    computeMinimumEligibleCount({
      minimumQuota: nonMultiple.minimumQuota,
      targetMoney: nonMultiple.targetMoney,
      basis: {
        currency: 'CNY',
        exactUnitPrice: '7.3',
        unitRate: 7.3 / 500000,
      },
      discounts: {},
      currencyType: 'TOKENS',
      quotaPerUnit: 500000,
      currentCount: 2750000,
    }),
  ).toBe(3000000);
  // H1: Waffo 在 TOKENS 模式下同样执行 QuotaPerUnit 整数倍校验（拒绝 750,000，放行 500,000）
  const waffoMethod = { type: 'waffo:0', name: 'Waffo Card', min_topup: 1 };
  expect(
    evaluatePaymentThresholds({
      method: waffoMethod,
      count: 750000,
      minTopUp: 1,
      estimatedMoney: 1.5,
      currency: 'USD',
      currencyType: 'TOKENS',
      quotaPerUnit: 500000,
    }).invalidTokensStep,
  ).toBe(true);
  expect(
    evaluatePaymentThresholds({
      method: waffoMethod,
      count: 500000,
      minTopUp: 1,
      estimatedMoney: 1,
      currency: 'USD',
      currencyType: 'TOKENS',
      quotaPerUnit: 500000,
    }).hardBlocked,
  ).toBe(false);
});

test('M2: 使用精确 unit_price 并考虑半分舍入下界，且缺少 basis 时返回 null', () => {
  // 7.30 * 0.95 = 6.935 -> 5 单位实付 34.675 四舍五入为 34.68，恰好满足 34.68 时必须推荐 5
  expect(
    computeMinimumEligibleCount({
      minimumQuota: 1,
      targetMoney: 34.68,
      basis: quoteBasis({ amount: 6.94, currency: 'CNY' }, 1, 1, {
        exactUnitPrice: '6.935',
      }),
      discounts: {},
      currencyType: 'USD',
    }),
  ).toBe(5);

  // 目标 34.70 时 5 单位仅 34.68 < 34.70，必须推荐 6 而不是 5
  expect(
    computeMinimumEligibleCount({
      minimumQuota: 1,
      targetMoney: 34.7,
      basis: quoteBasis({ amount: 6.94, currency: 'CNY' }, 1, 1, {
        exactUnitPrice: '6.935',
      }),
      discounts: {},
      currencyType: 'USD',
    }),
  ).toBe(6);

  // targetMoney > 0 但缺少有效 basis 时绝不跳过校验返回不合格最小额度
  expect(
    computeMinimumEligibleCount({
      minimumQuota: 1,
      targetMoney: 38,
      basis: null,
      discounts: {},
      currencyType: 'USD',
    }),
  ).toBeNull();
});

test('M1 & M4: 初始化无合格预设允许重匹配，且自动匹配核验网关全局最低数量', () => {
  const methods = [
    { type: 'usdt.trc20', name: 'USDT / TRC20', min_money: '36.50' },
    { type: 'alipay', name: 'Alipay' },
  ];
  const estimateMoneyForMethod = () => ({ amount: 29.2, currency: 'CNY' });
  expect(
    resolvePayMethod(methods, 'usdt.trc20', 5, null, () => true, {
      preserveSelected: false,
      estimateMoneyForMethod,
    }),
  ).toBe('alipay');

  // M4: Epay 全局最低 5、Waffo 最低 1，未设单方式 min_topup 的 USDT 在预设 2 下应自动切到 Waffo
  const mixed = [
    { type: 'usdt.trc20', name: 'USDT / TRC20' },
    { type: 'waffo:0', name: 'Waffo Card', min_topup: 1 },
  ];
  expect(
    resolvePayMethod(mixed, 'usdt.trc20', 2, 2, () => true, {
      preserveSelected: false,
      gatewayMinTopUps: { epay: 5, stripe: 1, waffo: 1 },
    }),
  ).toBe('waffo:0');
});

test('推荐最小合格额度正确处理连续深折扣、无解返回 null 与 TOKENS 显示模式', () => {
  expect(
    computeMinimumEligibleCount({
      minimumQuota: 1,
      targetMoney: 36.5,
      basis: { currency: 'CNY', unitRate: 7.3 },
      discounts: {},
      currencyType: 'USD',
    }),
  ).toBe(5);

  // 如果 5 档打 8 折导致实付 29.20 < 36.50，应继续向上推算到 6
  expect(
    computeMinimumEligibleCount({
      minimumQuota: 1,
      targetMoney: 36.5,
      basis: { currency: 'CNY', unitRate: 7.3 },
      discounts: { 5: 0.8 },
      currencyType: 'USD',
    }),
  ).toBe(6);

  // M2: 5..11 连续 4 折时跳过全部不合格档位，准确返回 12
  expect(
    computeMinimumEligibleCount({
      minimumQuota: 1,
      targetMoney: 36.5,
      basis: { currency: 'CNY', unitRate: 7.3 },
      discounts: {
        5: 0.4,
        6: 0.4,
        7: 0.4,
        8: 0.4,
        9: 0.4,
        10: 0.4,
        11: 0.4,
      },
      currencyType: 'USD',
    }),
  ).toBe(12);

  // M2: 若在 maxCount 范围内无任何合格值，返回 null 而非不合格候选
  expect(
    computeMinimumEligibleCount({
      minimumQuota: 1,
      targetMoney: 36.5,
      basis: { currency: 'CNY', unitRate: 7.3 },
      discounts: { 5: 0.4, 6: 0.4, 7: 0.4, 8: 0.4, 9: 0.4, 10: 0.4, 11: 0.4 },
      currencyType: 'USD',
      maxCount: 11,
    }),
  ).toBeNull();

  // TOKENS 模式下按 quotaPerUnit 向上对齐
  expect(
    computeMinimumEligibleCount({
      minimumQuota: 500000,
      targetMoney: 36.5,
      basis: { currency: 'CNY', unitRate: 7.3 / 500000 },
      discounts: {},
      currencyType: 'TOKENS',
      quotaPerUnit: 500000,
    }),
  ).toBe(2500000);
});

test('主动选方式时保留已选通道，初始加载按硬门槛优先匹配', () => {
  const methods = [
    { type: 'usdt.trc20', name: 'USDT / TRC20', min_money: '38' },
    { type: 'alipay', name: 'Alipay' },
  ];
  const estimateMoneyForMethod = (_method, count) => ({
    amount: count * 7.3,
    currency: 'CNY',
  });
  expect(
    resolvePayMethod(methods, '', 1, 1, () => true, { estimateMoneyForMethod }),
  ).toBe('alipay');
  expect(
    resolvePayMethod(methods, 'usdt.trc20', 1, 1, () => true, {
      preserveSelected: true,
      estimateMoneyForMethod,
    }),
  ).toBe('usdt.trc20');
  expect(
    resolvePayMethod(methods, 'usdt.trc20', 1, 1, () => true, {
      estimateMoneyForMethod,
    }),
  ).toBe('alipay');
});
