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
import {
  getEpayCryptoMethod,
  getEpayCryptoMinAmount,
  getEpayCryptoReferenceMoney,
  getPayMethodMinMoney,
  getPayMethodMinTopUp,
  multiplyMoneyToCents,
  parseMoneyToCents,
  shouldWarnEpayCryptoReference,
} from '../../helpers/epayMethods';

const integer = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 });
const toCents = (value) => parseMoneyToCents(value);

export function formatInteger(value) {
  return Number.isFinite(value) ? integer.format(value) : '—';
}

export function formatPresetQuota(count, { type, symbol, rate }, digits = 0) {
  if (type === 'TOKENS') return formatInteger(count);
  const value = count * rate;
  return (
    symbol +
    value.toLocaleString('en-US', {
      minimumFractionDigits: digits,
      maximumFractionDigits: 2,
    })
  );
}

export function paymentBucket(method) {
  if (method === 'stripe') return 'stripe';
  if (method === 'waffo' || method.startsWith('waffo:')) return 'waffo';
  return 'epay';
}

export function resolveEffectiveMinTopUp(
  rawUnits,
  methodType = '',
  currencyType = 'USD',
  quotaPerUnit = 500000,
) {
  const units = Number(rawUnits);
  if (!Number.isSafeInteger(units) || units <= 0) return 0;
  if (
    currencyType === 'TOKENS' &&
    paymentBucket(methodType) !== 'waffo' &&
    Number(quotaPerUnit) > 0
  ) {
    const scaled = units * Math.round(Number(quotaPerUnit));
    return Number.isSafeInteger(scaled) && scaled > 0 ? scaled : 0;
  }
  return units;
}

export function getEffectiveMethodMinTopUp(
  method,
  currencyType = 'USD',
  quotaPerUnit = 500000,
) {
  if (!method || typeof method !== 'object') return 0;
  const serverRaw =
    typeof method.effective_min_topup === 'number'
      ? String(method.effective_min_topup)
      : typeof method.effective_min_topup === 'string'
        ? method.effective_min_topup.trim()
        : '';
  if (serverRaw && /^\d+$/.test(serverRaw)) {
    const parsed = Number(serverRaw);
    if (Number.isSafeInteger(parsed) && parsed > 0) return parsed;
  }
  return resolveEffectiveMinTopUp(
    getPayMethodMinTopUp(method),
    method.type || '',
    currencyType,
    quotaPerUnit,
  );
}

export function meetsPaymentMinimum(method, count, options = {}) {
  const {
    currencyType = 'USD',
    quotaPerUnit = 500000,
    gatewayMinTopUps = null,
  } = options;
  const gatewayMin =
    Number(gatewayMinTopUps?.[paymentBucket(method?.type || '')]) || 0;
  const effectiveMin = Math.max(
    gatewayMin,
    getEffectiveMethodMinTopUp(method, currencyType, quotaPerUnit),
  );
  return Number.isSafeInteger(count) && count > 0 && count >= effectiveMin;
}

export function meetsPaymentHardThresholds(
  method,
  count,
  estimatedMoney,
  currency,
  options = {},
) {
  if (!meetsPaymentMinimum(method, count, options)) return false;
  if (method?.type === 'stripe' && count > 10000) return false;
  const { currencyType = 'USD', quotaPerUnit = 500000 } = options;
  const step = Math.round(Number(quotaPerUnit) || 0);
  if (currencyType === 'TOKENS' && step > 0 && count % step !== 0) {
    return false;
  }
  const minMoney = getPayMethodMinMoney(method);
  if (
    minMoney > 0 &&
    currency === 'CNY' &&
    Number.isFinite(estimatedMoney) &&
    estimatedMoney > 0 &&
    toCents(estimatedMoney) < toCents(minMoney)
  ) {
    return false;
  }
  if (
    method?.type === 'stripe' &&
    currency === 'USD' &&
    Number.isFinite(estimatedMoney) &&
    estimatedMoney > 0 &&
    toCents(estimatedMoney) < 50
  ) {
    return false;
  }
  return true;
}

export function evaluatePaymentThresholds({
  method,
  count,
  minTopUp = 1,
  estimatedMoney = 0,
  currency = '',
  usdExchangeRate = 0,
  currencyType = 'USD',
  quotaPerUnit = 500000,
}) {
  const numericCount = count === '' ? NaN : Number(count);
  const methodMinTopUp = getEffectiveMethodMinTopUp(
    method,
    currencyType,
    quotaPerUnit,
  );
  const minimumQuota = Math.max(Number(minTopUp) || 0, methodMinTopUp);
  const minMoney = getPayMethodMinMoney(method);
  const crypto = getEpayCryptoMethod(method);
  const minCryptoAmount = crypto ? getEpayCryptoMinAmount(method) : 0;
  const cryptoCoin = crypto?.coin || '';
  const referenceMoney =
    minCryptoAmount > 0 && minMoney <= 0
      ? getEpayCryptoReferenceMoney(method, usdExchangeRate)
      : 0;
  const hasMoney = Number.isFinite(estimatedMoney) && estimatedMoney > 0;
  const step = Math.round(Number(quotaPerUnit) || 0);
  const invalidTokensStep =
    currencyType === 'TOKENS' &&
    step > 0 &&
    Number.isSafeInteger(numericCount) &&
    numericCount > 0 &&
    numericCount % step !== 0;
  const belowQuota =
    !Number.isSafeInteger(numericCount) || numericCount < minimumQuota;
  const belowMinMoney =
    minMoney > 0 &&
    currency === 'CNY' &&
    hasMoney &&
    toCents(estimatedMoney) < toCents(minMoney);
  const belowStripeUsdMin =
    method?.type === 'stripe' &&
    currency === 'USD' &&
    hasMoney &&
    toCents(estimatedMoney) < 50;
  const overStripeMax =
    method?.type === 'stripe' &&
    Number.isFinite(numericCount) &&
    numericCount > 10000;
  const hardBlocked =
    belowQuota ||
    invalidTokensStep ||
    belowMinMoney ||
    belowStripeUsdMin ||
    overStripeMax;
  const softCryptoWarning =
    !hardBlocked &&
    shouldWarnEpayCryptoReference({
      method,
      amount: estimatedMoney,
      currency,
      usdExchangeRate,
    });
  const targetMoney =
    belowMinMoney ||
    ((belowQuota || invalidTokensStep) && minMoney > 0 && currency === 'CNY')
      ? minMoney
      : belowStripeUsdMin
        ? 0.5
        : softCryptoWarning
          ? referenceMoney
          : 0;

  return {
    minimumQuota,
    methodMinTopUp,
    minMoney,
    minCryptoAmount,
    cryptoCoin,
    referenceMoney,
    invalidTokensStep,
    tokensStep: step,
    belowQuota,
    belowMinMoney,
    belowStripeUsdMin,
    overStripeMax,
    hardBlocked,
    softCryptoWarning,
    targetMoney,
  };
}

export function estimatePriceCents(basis, count, discount = 1, options = {}) {
  const numericCount = Number(count);
  if (!Number.isFinite(numericCount) || numericCount <= 0) return 0;
  if (basis?.exactUnitPrice) {
    const { currencyType = 'USD', quotaPerUnit = 500000 } = options;
    if (currencyType === 'TOKENS' && Number(quotaPerUnit) > 0) {
      const units = numericCount / Number(quotaPerUnit);
      return multiplyMoneyToCents(basis.exactUnitPrice, units, discount);
    }
    return multiplyMoneyToCents(basis.exactUnitPrice, numericCount, discount);
  }
  if (basis?.unitRate > 0) {
    return parseMoneyToCents(basis.unitRate * numericCount * discount);
  }
  return 0;
}

export function computeMinimumEligibleCount({
  minimumQuota = 1,
  targetMoney = 0,
  basis = null,
  discounts = {},
  currencyType = 'USD',
  quotaPerUnit = 500000,
  maxCount = 999999999,
  currentCount = 0,
}) {
  const step =
    currencyType === 'TOKENS' && Number(quotaPerUnit) > 0
      ? Math.round(Number(quotaPerUnit))
      : 1;
  const alignStep = (value) => Math.max(step, Math.ceil(value / step) * step);
  const effectiveMinQuota = Math.max(1, Math.ceil(Number(minimumQuota) || 1));
  const baseFloor = Math.max(
    effectiveMinQuota,
    step > 1 && Number(currentCount) > effectiveMinQuota
      ? Number(currentCount)
      : 0,
  );
  let candidate = step > 1 ? alignStep(baseFloor) : baseFloor;

  const targetCents = targetMoney > 0 ? toCents(targetMoney) : 0;
  const needsMoneyCheck = targetCents > 0;
  const hasBasis =
    Boolean(basis?.exactUnitPrice && Number(basis.exactUnitPrice) > 0) ||
    Boolean(basis?.unitRate > 0);
  if (needsMoneyCheck && !hasBasis) {
    return null;
  }

  const effectiveUnitRate = basis?.exactUnitPrice
    ? Number(basis.exactUnitPrice) /
      (currencyType === 'TOKENS' && Number(quotaPerUnit) > 0
        ? Number(quotaPerUnit)
        : 1)
    : Number(basis?.unitRate || 0);

  const isSatisfied = (value) => {
    if (
      !Number.isSafeInteger(value) ||
      value < effectiveMinQuota ||
      value > maxCount
    ) {
      return false;
    }
    if (step > 1 && value % step !== 0) return false;
    if (!needsMoneyCheck) return true;
    const discount = discounts?.[value] || 1;
    const estimatedCents = estimatePriceCents(basis, value, discount, {
      currencyType,
      quotaPerUnit,
    });
    return estimatedCents > 0 && estimatedCents >= targetCents;
  };

  if (needsMoneyCheck) {
    // Half-away-from-zero rounding can satisfy targetCents from (targetCents - 0.5) / 100.
    const roundingFloorMoney = Math.max(0, (targetCents - 0.5) / 100);
    const rawCount = Math.max(
      1,
      Math.floor(roundingFloorMoney / effectiveUnitRate),
    );
    const floorStep =
      step > 1 ? Math.max(step, Math.floor(rawCount / step) * step) : rawCount;
    candidate = Math.max(
      step > 1 ? alignStep(effectiveMinQuota) : effectiveMinQuota,
      floorStep,
    );
    const maxAttempts = Math.min(200, Object.keys(discounts || {}).length + 12);

    for (let attempt = 0; attempt < maxAttempts; attempt++) {
      if (candidate > maxCount) return null;
      if (isSatisfied(candidate)) return candidate;
      const discount = discounts?.[candidate] || 1;
      if (discount < 1) {
        candidate += step;
      } else {
        const nextCount = Math.ceil(
          roundingFloorMoney / effectiveUnitRate - 1e-9,
        );
        const aligned = step > 1 ? alignStep(nextCount) : nextCount;
        candidate = aligned > candidate ? aligned : candidate + step;
      }
    }
  }

  return isSatisfied(candidate) ? candidate : null;
}

export function resolvePayMethod(
  methods,
  current,
  count,
  selectedPreset,
  isEnabled,
  options = {},
) {
  const {
    preserveSelected = selectedPreset === null,
    estimateMoneyForMethod = null,
    currencyType = 'USD',
    quotaPerUnit = 500000,
    gatewayMinTopUps = null,
  } = options;
  const unitOptions = { currencyType, quotaPerUnit, gatewayMinTopUps };
  const meets = (method) => {
    if (!estimateMoneyForMethod) {
      return meetsPaymentMinimum(method, count, unitOptions);
    }
    const quote = estimateMoneyForMethod(method, count);
    return meetsPaymentHardThresholds(
      method,
      count,
      quote?.amount,
      quote?.currency,
      unitOptions,
    );
  };
  const selected = methods.find((method) => method.type === current);
  if (selected && isEnabled(current) && (preserveSelected || meets(selected))) {
    return current;
  }
  const matching = methods.find(
    (method) => isEnabled(method.type) && meets(method),
  );
  if (matching) return matching.type;
  if (selected && isEnabled(current)) return current;
  return methods.find((method) => isEnabled(method.type))?.type || '';
}

export function quoteBasis(quote, count, discount, options = {}) {
  const {
    exactUnitPrice = '',
    currencyType = 'USD',
    quotaPerUnit = 500000,
  } = options;
  const parsedExact =
    exactUnitPrice && Number(exactUnitPrice) > 0 ? String(exactUnitPrice) : '';
  return {
    currency: quote.currency,
    exactUnitPrice: parsedExact || undefined,
    unitRate: parsedExact
      ? Number(parsedExact) /
        (currencyType === 'TOKENS' && Number(quotaPerUnit) > 0
          ? Number(quotaPerUnit)
          : 1)
      : quote.amount / (count * (discount || 1)),
  };
}

export function estimatePrice(basis, count, discount = 1, options = {}) {
  if (basis?.exactUnitPrice) {
    const cents = estimatePriceCents(basis, count, discount, options);
    return cents > 0 ? cents / 100 : null;
  }
  return basis?.unitRate > 0 ? basis.unitRate * count * discount : null;
}

export function recommendedPreset(presets) {
  return (
    presets.find(({ value }) => value === 100)?.value ??
    (presets.length >= 3 ? presets[Math.floor(presets.length / 2)].value : null)
  );
}

export function presetGrid(presetCount) {
  const total = presetCount + 1;
  const columns = total % 4 !== 0 && total % 3 === 0 ? 3 : 4;
  return {
    columns,
    span: columns - (presetCount % columns),
    mobileSpan: 2 - (presetCount % 2),
  };
}
