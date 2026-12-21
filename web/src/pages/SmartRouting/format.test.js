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
  formatRateBasis,
  normalizeStreamStallTimeout as normalize,
  routeReasonLabel,
} from './format';

describe('route status evidence', () => {
  const t = (key) => key;
  test('uses the cross-group snapshot window and preserves zero successes', () => {
    for (const [minutes, label] of [
      [15, '最近 15 分钟'],
      [60, '最近 1 小时'],
      [1440, '最近 24 小时'],
    ]) {
      const success = minutes === 1440 ? 0 : 9;
      expect(formatRateBasis(t, { minutes, success, total: 10 })).toBe(
        `跨分组 · ${label} · 成功 ${success}/10`,
      );
    }
    expect(routeReasonLabel(t, 'insufficient_samples')).toBe('样本不足');
    expect(routeReasonLabel(t, 'low_success_rate')).toBe('成功率低');
    expect(routeReasonLabel(t, 'stale_snapshot')).toBeUndefined();
  });
  test('does not infer missing or unsupported evidence from report filters', () => {
    for (const basis of [
      null,
      undefined,
      { minutes: 5, total: 4 },
      { minutes: 60, total: 0 },
    ]) {
      expect(formatRateBasis(t, basis)).toBe('');
    }
  });
});

describe('normalizeStreamStallTimeout', () => {
  test('zero and negative values turn the timer off', () => {
    for (const raw of [0, '0', -1, '-30', -0.4, ' 0 '])
      expect(normalize(raw, 180)).toBe(0);
    expect(Object.is(normalize(-0.2, 180), 0)).toBe(true);
  });

  test('1 to 29 seconds clamp up to the 30 second floor', () => {
    for (const raw of [1, 15, 29, '1', '29', 0.6, 29.4])
      expect(normalize(raw, 180)).toBe(30);
  });

  test('30 to 600 seconds are kept', () => {
    for (const raw of [30, 120, 180, 599, 600])
      expect(normalize(raw, 0)).toBe(raw);
    expect(normalize('240', 0)).toBe(240);
    expect(normalize(' 90 ', 0)).toBe(90);
  });

  test('values above 600 clamp down to the ceiling', () => {
    for (const raw of [601, 1000, '9999', 600.6, 1e9])
      expect(normalize(raw, 180)).toBe(600);
  });

  test('fractions round before the range check', () => {
    expect(normalize(120.4, 0)).toBe(120);
    expect(normalize('120.5', 0)).toBe(121);
    expect(normalize(30.2, 0)).toBe(30);
  });

  test('empty or non-numeric input falls back to the saved value', () => {
    for (const raw of [
      '',
      '   ',
      'abc',
      '12s',
      null,
      undefined,
      NaN,
      Infinity,
      -Infinity,
      true,
      false,
      {},
      [],
    ])
      expect(normalize(raw, 240)).toBe(240);
    expect(normalize('', 0)).toBe(0);
  });
});
