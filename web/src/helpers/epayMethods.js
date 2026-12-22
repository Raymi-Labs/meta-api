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

/* global BigInt */

export const EPAY_USDT_TRC20 = 'usdt.trc20';
export const DEFAULT_EPAY_CRYPTO_MIN_AMOUNT = 5;
export const MAX_PAY_METHOD_MIN_TOPUP = 1000000000;

// Explicit BEpusdt v1.24.2 combinations, shared by configuration and checkout.
export const EPAY_CRYPTO_METHODS = [
  ['USDT', 'trc20', 'TRON (TRC20)', 'USDT / TRC20'],
  ['USDT', 'erc20', 'Ethereum (ERC20)'],
  ['USDT', 'bep20', 'BSC (BEP20)'],
  ['USDT', 'polygon', 'Polygon'],
  ['USDT', 'arbitrum', 'Arbitrum One'],
  ['USDT', 'solana', 'Solana'],
  ['USDC', 'erc20', 'Ethereum (ERC20)'],
  ['USDC', 'bep20', 'BSC (BEP20)'],
  ['USDC', 'polygon', 'Polygon'],
  ['USDC', 'arbitrum', 'Arbitrum One'],
  ['USDC', 'base', 'Base'],
  ['USDC', 'solana', 'Solana'],
].map(([coin, chain, network, name]) => ({
  coin,
  network,
  type: `${coin.toLowerCase()}.${chain}`,
  name: name || `${coin} / ${network}`,
  color: coin === 'USDC' ? '#2775CA' : '#26A17B',
}));

const PLAIN_INTEGER_RE = /^\d+$/;
const PLAIN_MONEY_RE = /^\d+(\.\d{1,2})?$/;
const PLAIN_CRYPTO_RE = /^\d+(\.\d{1,6})?$/;

function parseNonNegativeDecimalToBigInt(value) {
  if (value === null || value === undefined || value === '') return null;
  const raw =
    typeof value === 'number'
      ? Number.isFinite(value)
        ? String(value)
        : ''
      : String(value).trim();
  if (!raw || raw.startsWith('-')) return null;
  const match = /^(\d+)(?:\.(\d+))?(?:[eE]([+-]?\d+))?$/.exec(raw);
  if (!match) return null;
  const [, whole, frac = '', expStr] = match;
  const exp = expStr ? Number(expStr) : 0;
  let digits = whole + frac;
  let scale = frac.length - exp;
  if (scale < 0) {
    digits += '0'.repeat(-scale);
    scale = 0;
  }
  return { intVal: BigInt(digits), scale };
}

function pow10BigInt(exp) {
  let result = BigInt(1);
  const ten = BigInt(10);
  for (let i = 0; i < exp; i++) {
    result *= ten;
  }
  return result;
}

// Decimal half-away-from-zero rounding to integer cents, matching Go shopspring/decimal.Round(2).
export function multiplyMoneyToCents(unitPrice, quantity = 1, discount = 1) {
  const a = parseNonNegativeDecimalToBigInt(unitPrice);
  const b = parseNonNegativeDecimalToBigInt(quantity);
  const c = parseNonNegativeDecimalToBigInt(discount);
  if (!a || !b || !c) return 0;
  const numerator = a.intVal * b.intVal * c.intVal * BigInt(100);
  const totalScale = a.scale + b.scale + c.scale;
  if (totalScale === 0) return Number(numerator);
  const denom = pow10BigInt(totalScale);
  const half = denom / BigInt(2);
  return Number((numerator + half) / denom);
}

export function parseMoneyToCents(value) {
  return multiplyMoneyToCents(value, 1, 1);
}

function createPayMethodError(code, message, extra = {}) {
  const error = new Error(message);
  error.code = code;
  Object.assign(error, extra);
  return error;
}

const extractMethodType = (methodOrType) =>
  typeof methodOrType === 'string'
    ? methodOrType
    : typeof methodOrType?.type === 'string'
      ? methodOrType.type
      : '';

export const getEpayCryptoMethod = (methodOrType) => {
  const type = extractMethodType(methodOrType);
  return EPAY_CRYPTO_METHODS.find((method) => method.type === type);
};

export function formatThresholdValue(value, maxDecimals = 6) {
  const numeric = Number(value);
  if (!Number.isFinite(numeric) || numeric < 0) return '';
  if (numeric === 0) return '0';
  return numeric
    .toFixed(maxDecimals)
    .replace(/\.0+$/, '')
    .replace(/(\.\d*?[1-9])0+$/, '$1');
}

export function getPayMethodMinTopUp(method) {
  if (!method || typeof method !== 'object') return 0;
  const raw =
    typeof method.min_topup === 'number'
      ? String(method.min_topup)
      : typeof method.min_topup === 'string'
        ? method.min_topup.trim()
        : '';
  if (!raw || !PLAIN_INTEGER_RE.test(raw)) return 0;
  const value = Number(raw);
  return Number.isSafeInteger(value) &&
    value > 0 &&
    value <= MAX_PAY_METHOD_MIN_TOPUP
    ? value
    : 0;
}

export function getPayMethodMinMoney(method) {
  if (!method || typeof method !== 'object') return 0;
  const raw =
    typeof method.min_money === 'number'
      ? String(method.min_money)
      : typeof method.min_money === 'string'
        ? method.min_money.trim()
        : '';
  if (!raw || !PLAIN_MONEY_RE.test(raw)) return 0;
  const cents = parseMoneyToCents(raw);
  return cents > 0 ? cents / 100 : 0;
}

export function getEpayCryptoMinAmount(methodOrType) {
  const crypto = getEpayCryptoMethod(methodOrType);
  if (!crypto) return 0;
  if (methodOrType && typeof methodOrType === 'object') {
    const raw =
      typeof methodOrType.min_crypto_amount === 'number'
        ? String(methodOrType.min_crypto_amount)
        : typeof methodOrType.min_crypto_amount === 'string'
          ? methodOrType.min_crypto_amount.trim()
          : '';
    if (raw !== '') {
      if (!PLAIN_CRYPTO_RE.test(raw)) return DEFAULT_EPAY_CRYPTO_MIN_AMOUNT;
      const value = Number(raw);
      return Number.isFinite(value) && value >= 0
        ? value
        : DEFAULT_EPAY_CRYPTO_MIN_AMOUNT;
    }
  }
  return DEFAULT_EPAY_CRYPTO_MIN_AMOUNT;
}

export function getEpayCryptoReferenceMoney(methodOrType, usdExchangeRate) {
  const minCrypto = getEpayCryptoMinAmount(methodOrType);
  const rate = Number(usdExchangeRate);
  if (minCrypto <= 0 || !Number.isFinite(rate) || rate <= 0) return 0;
  const a = parseNonNegativeDecimalToBigInt(minCrypto);
  const b = parseNonNegativeDecimalToBigInt(usdExchangeRate);
  if (!a || !b) return 0;
  const numerator = a.intVal * b.intVal * BigInt(100);
  const totalScale = a.scale + b.scale;
  if (totalScale === 0) return Number(numerator) / 100;
  const denom = pow10BigInt(totalScale);
  const cents = (numerator + denom - BigInt(1)) / denom;
  return Number(cents) / 100;
}

export function shouldWarnEpayCryptoReference({
  method,
  amount,
  currency = 'CNY',
  usdExchangeRate = 0,
}) {
  if (currency !== 'CNY') return false;
  if (getPayMethodMinMoney(method) > 0) return false;
  const minCrypto = getEpayCryptoMinAmount(method);
  if (minCrypto <= 0) return false;
  const referenceMoney = getEpayCryptoReferenceMoney(method, usdExchangeRate);
  const amountCents = parseMoneyToCents(amount);
  const refCents = parseMoneyToCents(referenceMoney);
  if (refCents <= 0 || amountCents <= 0) {
    return false;
  }
  return amountCents < refCents;
}

function validateMethodThresholds(method) {
  const methodType = method.type;
  if (typeof method.min_topup === 'string') {
    const raw = method.min_topup.trim();
    if (raw !== '') {
      const value = Number(raw);
      if (
        !PLAIN_INTEGER_RE.test(raw) ||
        !Number.isSafeInteger(value) ||
        value < 0 ||
        value > MAX_PAY_METHOD_MIN_TOPUP
      ) {
        throw createPayMethodError('invalid_min_topup', 'Invalid min_topup', {
          methodType,
        });
      }
    }
  }
  if (typeof method.min_money === 'string') {
    const raw = method.min_money.trim();
    if (raw !== '' && !PLAIN_MONEY_RE.test(raw)) {
      throw createPayMethodError('invalid_min_money', 'Invalid min_money', {
        methodType,
      });
    }
  }
  if (typeof method.min_crypto_amount === 'string') {
    const raw = method.min_crypto_amount.trim();
    if (raw !== '' && !PLAIN_CRYPTO_RE.test(raw)) {
      throw createPayMethodError(
        'invalid_min_crypto_amount',
        'Invalid min_crypto_amount',
        { methodType },
      );
    }
  }
}

export function parseEpayMethods(value) {
  let methods;
  try {
    methods = typeof value === 'string' ? JSON.parse(value || '[]') : value;
  } catch {
    throw createPayMethodError('invalid_structure', 'Invalid Epay methods');
  }
  if (
    !Array.isArray(methods) ||
    methods.some(
      (method) =>
        !method ||
        Array.isArray(method) ||
        typeof method !== 'object' ||
        typeof method.type !== 'string' ||
        Object.values(method).some((item) => typeof item !== 'string'),
    )
  ) {
    throw createPayMethodError('invalid_structure', 'Invalid Epay methods');
  }
  const seenTypes = new Set();
  methods.forEach((method, index) => {
    if (!method.type || method.type.trim() !== method.type) {
      throw createPayMethodError('empty_type', 'Invalid payment method type', {
        index: index + 1,
      });
    }
    if (seenTypes.has(method.type)) {
      throw createPayMethodError(
        'duplicate_type',
        `Duplicate payment method type: ${method.type}`,
        { methodType: method.type },
      );
    }
    seenTypes.add(method.type);
    validateMethodThresholds(method);
  });
  return methods;
}

export function isEpayCryptoEnabled(value, type) {
  try {
    return parseEpayMethods(value).some((method) => method.type === type);
  } catch {
    return false;
  }
}

export function setEpayCryptoEnabled(value, type, enabled, defaults = {}) {
  const crypto = getEpayCryptoMethod(type);
  if (!crypto) throw new Error('Unsupported Epay crypto method');
  const methods = [...parseEpayMethods(value)];
  if (!enabled) {
    return JSON.stringify(
      methods.filter((method) => method.type !== type),
      null,
      2,
    );
  }
  if (!methods.some((method) => method.type === type)) {
    const next = {
      name: crypto.name,
      type,
      color: crypto.color,
    };
    if (
      defaults.minCryptoAmount !== undefined &&
      defaults.minCryptoAmount !== null &&
      String(defaults.minCryptoAmount).trim() !== ''
    ) {
      const formatted = formatThresholdValue(defaults.minCryptoAmount, 6);
      if (formatted === '') throw new Error('Invalid min_crypto_amount');
      next.min_crypto_amount = formatted;
    }
    if (
      defaults.minMoney !== undefined &&
      defaults.minMoney !== null &&
      String(defaults.minMoney).trim() !== '' &&
      Number(defaults.minMoney) > 0
    ) {
      const formatted = formatThresholdValue(
        Math.round(Number(defaults.minMoney) * 100) / 100,
        2,
      );
      if (!formatted || Number(formatted) <= 0) {
        throw new Error('Invalid min_money');
      }
      next.min_money = formatted;
    }
    methods.push(next);
  }
  return JSON.stringify(methods, null, 2);
}

export function getEpayCryptoThresholds(value) {
  try {
    const enabledCrypto = parseEpayMethods(value).filter((method) =>
      Boolean(getEpayCryptoMethod(method)),
    );
    if (enabledCrypto.length === 0) {
      return {
        enabledCount: 0,
        configuredMinCrypto: null,
        minCryptoAmount: DEFAULT_EPAY_CRYPTO_MIN_AMOUNT,
        minMoney: null,
        mixedMinCrypto: false,
        mixedMinMoney: false,
      };
    }
    const configuredCryptoAmounts = enabledCrypto.map((method) => {
      const raw =
        typeof method.min_crypto_amount === 'string'
          ? method.min_crypto_amount.trim()
          : '';
      if (raw === '' || !PLAIN_CRYPTO_RE.test(raw)) return null;
      return Number(raw);
    });
    const cryptoAmounts = enabledCrypto.map((method) =>
      getEpayCryptoMinAmount(method),
    );
    const minMoneys = enabledCrypto.map((method) => {
      const money = getPayMethodMinMoney(method);
      return money > 0 ? money : null;
    });
    return {
      enabledCount: enabledCrypto.length,
      configuredMinCrypto: configuredCryptoAmounts[0],
      minCryptoAmount: cryptoAmounts[0],
      minMoney: minMoneys[0],
      mixedMinCrypto: new Set(cryptoAmounts).size > 1,
      mixedMinMoney: new Set(minMoneys).size > 1,
    };
  } catch {
    return {
      enabledCount: 0,
      configuredMinCrypto: null,
      minCryptoAmount: DEFAULT_EPAY_CRYPTO_MIN_AMOUNT,
      minMoney: null,
      mixedMinCrypto: false,
      mixedMinMoney: false,
    };
  }
}

export function setEpayCryptoThresholds(value, { minCryptoAmount, minMoney }) {
  const methods = parseEpayMethods(value).map((method) => {
    if (!getEpayCryptoMethod(method)) return method;
    const next = { ...method };
    if (minCryptoAmount !== undefined) {
      if (minCryptoAmount === null || String(minCryptoAmount).trim() === '') {
        delete next.min_crypto_amount;
      } else {
        const formatted = formatThresholdValue(minCryptoAmount, 6);
        if (formatted === '') throw new Error('Invalid min_crypto_amount');
        next.min_crypto_amount = formatted;
      }
    }
    if (minMoney !== undefined) {
      if (
        minMoney === null ||
        String(minMoney).trim() === '' ||
        Number(minMoney) === 0
      ) {
        delete next.min_money;
      } else {
        const numeric = Number(minMoney);
        if (!Number.isFinite(numeric) || numeric < 0) {
          throw new Error('Invalid min_money');
        }
        next.min_money = formatThresholdValue(
          Math.round(numeric * 100) / 100,
          2,
        );
      }
    }
    return next;
  });
  return JSON.stringify(methods, null, 2);
}

export const isEpayUsdtEnabled = (value) =>
  isEpayCryptoEnabled(value, EPAY_USDT_TRC20);
export const setEpayUsdtEnabled = (value, enabled) =>
  setEpayCryptoEnabled(value, EPAY_USDT_TRC20, enabled);
