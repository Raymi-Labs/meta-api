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
  estimatePrice,
  formatInteger,
  formatPresetQuota,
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
