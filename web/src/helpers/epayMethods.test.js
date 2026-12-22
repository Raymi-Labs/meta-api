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

import { describe, expect, test } from 'bun:test';
import {
  DEFAULT_EPAY_CRYPTO_MIN_AMOUNT,
  EPAY_USDT_TRC20,
  isEpayUsdtEnabled,
  parseEpayMethods,
  setEpayUsdtEnabled,
  EPAY_CRYPTO_METHODS,
  getEpayCryptoMethod,
  getEpayCryptoMinAmount,
  getEpayCryptoReferenceMoney,
  getEpayCryptoThresholds,
  getPayMethodMinMoney,
  getPayMethodMinTopUp,
  isEpayCryptoEnabled,
  multiplyMoneyToCents,
  parseMoneyToCents,
  setEpayCryptoEnabled,
  setEpayCryptoThresholds,
  shouldWarnEpayCryptoReference,
} from './epayMethods';

describe('Epay USDT configuration', () => {
  test.each(EPAY_CRYPTO_METHODS)(
    'independent combination: $type',
    ({ type, name }) => {
      const original = [
        { type: 'alipay', name: 'Alipay' },
        { type: 'legacy.coin', name: 'Custom' },
      ];
      const enabled = setEpayCryptoEnabled(original, type, true);
      expect(isEpayCryptoEnabled(enabled, type)).toBe(true);
      expect(parseEpayMethods(enabled)[2].name).toBe(name);
      expect(setEpayCryptoEnabled(enabled, type, true)).toBe(enabled);
      expect(
        parseEpayMethods(setEpayCryptoEnabled(enabled, type, false)),
      ).toEqual(original);
    },
  );

  test('coins on the same network remain independent', () => {
    let value = setEpayCryptoEnabled('', 'usdt.erc20', true);
    value = setEpayCryptoEnabled(value, 'usdc.erc20', true);
    value = setEpayCryptoEnabled(value, 'usdt.erc20', false);
    expect(isEpayCryptoEnabled(value, 'usdc.erc20')).toBe(true);
    expect(isEpayCryptoEnabled(value, 'usdt.erc20')).toBe(false);
    expect(getEpayCryptoMethod('usdt.base')).toBeUndefined();
    expect(getEpayCryptoMethod('usdc.trc20')).toBeUndefined();
    expect(() => setEpayCryptoEnabled(value, 'usdt.base', true)).toThrow();
    expect(new Set(EPAY_CRYPTO_METHODS.map((m) => m.type)).size).toBe(12);
  });
  test('enabling preserves unrelated methods and does not duplicate USDT', () => {
    const original = [
      { type: 'alipay', name: 'Custom Alipay', min_topup: '12' },
    ];
    const enabled = setEpayUsdtEnabled(original, true);
    expect(original).toHaveLength(1);
    expect(parseEpayMethods(enabled)[0]).toEqual(original[0]);
    expect(parseEpayMethods(enabled)[1].type).toBe('usdt.trc20');
    expect(isEpayUsdtEnabled(enabled)).toBe(true);
    expect(setEpayUsdtEnabled(enabled, true)).toBe(enabled);
  });

  test('recognizes existing custom USDT settings and removes only that type', () => {
    const methods = [
      { type: 'stripe', name: 'Stripe' },
      {
        type: EPAY_USDT_TRC20,
        name: 'My wallet',
        color: 'green',
        min_topup: '25',
      },
      { type: 'custom1', name: 'Other' },
    ];
    expect(parseEpayMethods(setEpayUsdtEnabled(methods, true))).toEqual(
      methods,
    );
    expect(parseEpayMethods(setEpayUsdtEnabled(methods, false))).toEqual([
      methods[0],
      methods[2],
    ]);
    expect(isEpayUsdtEnabled('[{"type":"usdt"}]')).toBe(false);
  });

  test('empty configuration starts disabled', () => {
    expect(isEpayUsdtEnabled('')).toBe(false);
    expect(isEpayUsdtEnabled(setEpayUsdtEnabled('', true))).toBe(true);
    expect(parseEpayMethods(setEpayUsdtEnabled('', false))).toEqual([]);
  });

  test.each([
    '{',
    '{}',
    'null',
    '[null]',
    '[[]]',
    '[{"type":1}]',
    '[{"type":""}]',
    '[{"type":"   "}]',
    '[{"type":" usdt.trc20 "}]',
    '[{"type":"usdt.trc20"},{"type":"usdt.trc20"}]',
    '[{"type":"alipay","min_topup":2}]',
    '[{"type":"usdt.trc20","min_topup":"5.5"}]',
    '[{"type":"usdt.trc20","min_topup":"1000000001"}]',
    '[{"type":"usdt.trc20","min_money":"-1"}]',
    '[{"type":"usdt.trc20","min_money":"36.500"}]',
    '[{"type":"usdt.trc20","min_money":"36.505"}]',
    '[{"type":"usdt.trc20","min_money":".5"}]',
    '[{"type":"usdt.trc20","min_money":"5."}]',
    '[{"type":"usdt.trc20","min_crypto_amount":"-5"}]',
    '[{"type":"usdt.trc20","min_crypto_amount":"5.0000000"}]',
    '[{"type":"usdt.trc20","min_crypto_amount":".5"}]',
  ])('invalid configuration is never replaced silently: %s', (value) => {
    expect(isEpayUsdtEnabled(value)).toBe(false);
    expect(() => setEpayUsdtEnabled(value, true)).toThrow();
    expect(() => setEpayUsdtEnabled(value, false)).toThrow();
  });

  test('decimal cent math matches Go half-away-from-zero rounding on half-cent edges', () => {
    expect(multiplyMoneyToCents(32.035, 1)).toBe(3204);
    expect(parseMoneyToCents('32.04')).toBe(3204);
    expect(multiplyMoneyToCents('6.935', 5, 1)).toBe(3468);
    expect(multiplyMoneyToCents(11.558333333333334, 3)).toBe(3468);
    expect(multiplyMoneyToCents(7.3, 5, 0.95)).toBe(3468);
  });

  test('shouldWarnEpayCryptoReference suppresses soft warning whenever explicit min_money is set', () => {
    expect(
      shouldWarnEpayCryptoReference({
        method: { type: 'usdt.trc20', min_money: '30' },
        amount: 31,
        currency: 'CNY',
        usdExchangeRate: 7.3,
      }),
    ).toBe(false);
    expect(
      shouldWarnEpayCryptoReference({
        method: { type: 'usdt.trc20' },
        amount: 31,
        currency: 'CNY',
        usdExchangeRate: 7.3,
      }),
    ).toBe(true);
    expect(
      shouldWarnEpayCryptoReference({
        method: { type: 'usdt.trc20', min_crypto_amount: '0' },
        amount: 10,
        currency: 'CNY',
        usdExchangeRate: 7.3,
      }),
    ).toBe(false);
  });

  test('all 12 USDT/USDC combinations default to 5 minimum crypto amount and support override or disable', () => {
    for (const method of EPAY_CRYPTO_METHODS) {
      expect(getEpayCryptoMinAmount(method.type)).toBe(
        DEFAULT_EPAY_CRYPTO_MIN_AMOUNT,
      );
      expect(getEpayCryptoMinAmount({ type: method.type })).toBe(5);
      expect(
        getEpayCryptoMinAmount({ type: method.type, min_crypto_amount: '10' }),
      ).toBe(10);
      expect(
        getEpayCryptoMinAmount({ type: method.type, min_crypto_amount: '0' }),
      ).toBe(0);
      expect(getEpayCryptoReferenceMoney({ type: method.type }, 7.3)).toBe(
        36.5,
      );
    }
    expect(getEpayCryptoMinAmount({ type: 'alipay' })).toBe(0);
    expect(
      getPayMethodMinMoney({ type: 'usdt.trc20', min_money: '38.5' }),
    ).toBe(38.5);
    expect(getPayMethodMinTopUp({ type: 'usdt.trc20', min_topup: '10' })).toBe(
      10,
    );
  });

  test('batch threshold updates preserve non-crypto methods and custom fields', () => {
    const initial = [
      { type: 'alipay', name: 'Alipay', min_topup: '1' },
      { type: 'usdt.trc20', name: 'My USDT', min_topup: '5', color: '#00aa00' },
      { type: 'usdc.base', name: 'USDC / Base' },
    ];
    const updated = setEpayCryptoThresholds(initial, {
      minCryptoAmount: 8,
      minMoney: 58.4,
    });
    const parsed = parseEpayMethods(updated);
    expect(parsed[0]).toEqual(initial[0]);
    expect(parsed[1]).toEqual({
      type: 'usdt.trc20',
      name: 'My USDT',
      min_topup: '5',
      color: '#00aa00',
      min_crypto_amount: '8',
      min_money: '58.4',
    });
    expect(parsed[2]).toEqual({
      type: 'usdc.base',
      name: 'USDC / Base',
      min_crypto_amount: '8',
      min_money: '58.4',
    });
    expect(getEpayCryptoThresholds(updated)).toEqual({
      enabledCount: 2,
      configuredMinCrypto: 8,
      minCryptoAmount: 8,
      minMoney: 58.4,
      mixedMinCrypto: false,
      mixedMinMoney: false,
    });

    // Clearing minMoney removes only min_money, setting minCryptoAmount to 0 explicitly disables notice
    const cleared = setEpayCryptoThresholds(updated, {
      minCryptoAmount: 0,
      minMoney: null,
    });
    const parsedCleared = parseEpayMethods(cleared);
    expect(parsedCleared[1].min_crypto_amount).toBe('0');
    expect(parsedCleared[1].min_money).toBeUndefined();
    expect(getEpayCryptoMinAmount(parsedCleared[1])).toBe(0);
  });

  test('detects mixed per-network thresholds and applies defaults on toggle', () => {
    const mixed = [
      { type: 'usdt.trc20', name: 'USDT / TRC20', min_crypto_amount: '5' },
      {
        type: 'usdc.base',
        name: 'USDC / Base',
        min_crypto_amount: '10',
        min_money: '75',
      },
    ];
    expect(getEpayCryptoThresholds(mixed)).toMatchObject({
      enabledCount: 2,
      mixedMinCrypto: true,
      mixedMinMoney: true,
    });

    const added = setEpayCryptoEnabled([], 'usdc.solana', true, {
      minCryptoAmount: 5,
      minMoney: 38,
    });
    expect(parseEpayMethods(added)).toEqual([
      {
        name: 'USDC / Solana',
        type: 'usdc.solana',
        color: '#2775CA',
        min_crypto_amount: '5',
        min_money: '38',
      },
    ]);
  });
});
