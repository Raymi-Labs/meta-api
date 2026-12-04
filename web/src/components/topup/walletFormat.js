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
const integer = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 });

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

export function meetsPaymentMinimum(method, count) {
  return (
    Number.isSafeInteger(count) &&
    count > 0 &&
    count >= (Number(method.min_topup) || 0)
  );
}

export function resolvePayMethod(
  methods,
  current,
  count,
  selectedPreset,
  isEnabled,
) {
  const selected = methods.find((method) => method.type === current);
  if (
    selected &&
    isEnabled(current) &&
    (selectedPreset === null || meetsPaymentMinimum(selected, count))
  ) {
    return current;
  }
  return (
    methods.find(
      (method) => isEnabled(method.type) && meetsPaymentMinimum(method, count),
    )?.type || ''
  );
}

export function quoteBasis(quote, count, discount) {
  return {
    currency: quote.currency,
    unitRate: quote.amount / (count * (discount || 1)),
  };
}

export function estimatePrice(basis, count, discount = 1) {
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
