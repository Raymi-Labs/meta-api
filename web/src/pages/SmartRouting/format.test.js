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
  reportBucketLabel,
  reportPeriod,
  routeReasonLabel,
  routingNotice,
  streamAvoidanceHint,
} from './format';

describe('smart routing overview', () => {
  const t = (key) => key;
  const live = {
    enabled: true,
    memory_cache_enabled: true,
    snapshot_fresh: true,
    snapshot_failing: false,
    routing: { health_routing_enabled: true },
  };
  const notice = (patch) => routingNotice(t, { ...live, ...patch });

  test('confirms live routing only with a switch, cache and usable snapshot', () => {
    expect(routingNotice(t, null)).toBeNull();
    expect(notice({}).type).toBe('success');
    expect(
      notice({ routing: { health_routing_enabled: false } }).description,
    ).toContain('仅记录影子决策');
    expect(notice({ enabled: false }).description).toContain('路由观测已关闭');
    expect(notice({ memory_cache_enabled: false }).description).toContain(
      '未启用内存缓存',
    );
    for (const patch of [
      { routing: null },
      { snapshot_fresh: undefined },
      { memory_cache_enabled: undefined },
    ]) {
      expect(notice(patch).description).toContain('未知');
    }
  });

  test('a failed refresh can still leave the previous snapshot usable', () => {
    expect(notice({ snapshot_failing: true }).description).toContain(
      '暂用上次有效快照',
    );
    for (const failed of [true, false]) {
      expect(
        notice({ snapshot_fresh: false, snapshot_failing: failed }).description,
      ).toContain('按原顺序选路');
    }
  });

  test('explains stream avoidance only while routing is active', () => {
    expect(notice({}).active).toBe(true);
    expect(notice({ snapshot_failing: true }).active).toBe(true);
    for (const patch of [
      { enabled: false },
      { memory_cache_enabled: false },
      { routing: { health_routing_enabled: false } },
      { snapshot_fresh: false },
      { snapshot_fresh: false, snapshot_failing: true },
    ]) {
      expect(notice(patch).active).toBeFalsy();
    }
  });

  test('prints the rolling hour across midnight without rounding to the hour', () => {
    const start = new Date(2026, 11, 21, 23, 17).getTime() / 1000;
    const end = new Date(2026, 11, 22, 0, 17).getTime() / 1000;
    const range = reportPeriod({ start_time: start, end_time: end }, 'zh-CN');
    expect(range).toContain('23:17');
    expect(range).toContain('00:17');
    expect(reportPeriod({ start_time: end, end_time: start }, 'zh-CN')).toBe(
      '',
    );
    expect(reportPeriod({ hours: 1 }, 'zh-CN')).toBe('');
  });

  test('shows the reported resolution for rolling and historical windows', () => {
    expect(reportBucketLabel(t, 60)).toBe('按分钟');
    expect(reportBucketLabel(t, 1800)).toBe('按半小时');
    expect(reportBucketLabel(t, 3600)).toBe('按小时');
    expect(reportBucketLabel(t, undefined)).toBe('');
    expect(reportBucketLabel(t, 300)).toBe('');
  });
});

describe('route status evidence', () => {
  const t = (key) => key;
  test('distinguishes ongoing stalls from confirmed stream timeouts', () => {
    expect(routeReasonLabel(t, 'stream_stall_pressure')).toBe('多条流同时停滞');
    expect(routeReasonLabel(t, 'stream_timeout_burst')).toBe('流式超时频发');
    expect(routeReasonLabel(t, 'recent_failure_burst')).toBe('近期集中失败');
  });
  test('only explains early avoidance when it can precede the timeout', () => {
    for (const timeout of [0, 30, 31, 180]) {
      const hint = streamAvoidanceHint(t, timeout);
      expect(hint.includes('至少 3 条流')).toBe(timeout > 30);
      expect(hint).toContain('至少 2 次流式超时');
      expect(hint).toContain('60 秒');
    }
  });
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
