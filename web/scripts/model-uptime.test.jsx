import { describe, test, expect, mock } from 'bun:test';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import {
  getUptimeRate,
  uptimeTone,
  healthTone,
  selectHealthGroups,
  getHealthLatency,
  getHealthMeasurement,
} from '../src/components/group-health/healthUtils';
import {
  chartDisplayValue,
  chartDomain,
  formatChartValue,
} from '../src/helpers/modelChartDisplay';

if (process.env.META_UPTIME_TEST === import.meta.url) {
  mock.module('@douyinfe/semi-ui', () => ({
    Button: ({ children }) => <button>{children}</button>,
    Spin: () => null,
    Tag: ({ children }) => <span>{children}</span>,
  }));
  mock.module('react-i18next', () => ({
    useTranslation: () => ({
      t: (key, args = {}) => key.replace(/{{(\w+)}}/g, (_, name) => args[name]),
    }),
  }));
  const {
    GroupHealthPanel,
    GroupHealthScopeNote,
    GroupHealthSummary,
    GroupHealthOutcomeDetails,
  } = await import('../src/components/group-health');
  const passing = {
    request_count: 0,
    success_rate: null,
    probe_count: 12,
    probe_success_count: 1,
    probe_bucket_count: 1,
    probe_success_bucket_count: 1,
    uptime_sample_count: 1,
    uptime_rate: 100,
  };
  describe('model uptime evidence', () => {
    test('excluded calls stay observable without assigning fault to a user', () => {
      const html = renderToStaticMarkup(
        <GroupHealthOutcomeDetails
          stats={{ request_count: 0, excluded_count: 3 }}
        />,
      );
      expect(html).toContain('已观测 3 次 · 计入统计 0 次');
      expect(html).toContain('已排除 3 次');
      expect(html).toContain('400 错误不计入健康统计。');
      expect(html).not.toContain('用户错误 3 次');
    });
    test('72 hours carry reference measurements without inventing sample counts', () => {
      const ts = 1800000000;
      const stats = {
        ...passing,
        avg_ttft_ms: null,
        ttft_count: 0,
        cache_hit_rate: null,
        cache_sample_count: 0,
        last_valid: {
          ttft: { value: 1140, ts: ts - 3600 },
          cache: { value: 0, ts: ts - 7200 },
        },
      };
      expect(getHealthLatency(stats, 'ttft', true)).toEqual({
        value: 1140,
        count: 0,
        referenceTs: ts - 3600,
      });
      expect(getHealthLatency(stats).value).toBeNull();
      expect(getHealthMeasurement(stats, 'cache', true).value).toBe(0);
      const html = renderToStaticMarkup(
        <GroupHealthPanel
          uptime
          stats={{
            ...stats,
            group: 'g',
            series: Array.from({ length: 72 }, (_, i) => ({
              ...stats,
              ts: ts + i * 3600,
            })),
          }}
        />,
      );
      expect(html).toContain('最近 72 个小时段可用率');
      expect((html.match(/aria-controls=/g) || []).length).toBe(72);
      expect(html).toContain('1.14 s');
      expect(html).toContain('0.00%');
      expect(html).not.toContain('沿用最近有效值');
      expect(html).not.toContain('0 个有效样本');
      const summary = renderToStaticMarkup(
        <GroupHealthSummary stats={stats} uptime compact />,
      );
      expect(summary).toContain('1.14 s');
      expect(summary).toContain('0.00%');
      expect(summary).not.toContain('沿用最近有效值');
      expect(
        renderToStaticMarkup(<GroupHealthScopeNote uptime />),
      ).not.toContain('沿用最近有效值');
      // Historical chart gaps remain unknown; summary reference values do not fill them.
      expect(chartDisplayValue(stats, 'avg_ttft_ms')).toBeNull();
      const actual = {
        ...stats,
        avg_ttft_ms: 0,
        ttft_count: 1,
        cache_hit_rate: 0,
        cache_sample_count: 1,
      };
      expect(getHealthLatency(actual, 'ttft', true)).toEqual({
        value: 0,
        count: 1,
      });
      expect(getHealthMeasurement(actual, 'cache', true)).toEqual({
        value: 0,
        count: 1,
      });
      expect(
        getHealthLatency({ ...stats, ts: ts - 7200 }, 'ttft', true).value,
      ).toBeNull();
      expect(
        getHealthLatency(
          { ...stats, last_valid: { ttft: { value: -1, ts } } },
          'ttft',
          true,
        ).value,
      ).toBeNull();
      const raw = renderToStaticMarkup(
        <GroupHealthPanel stats={{ ...stats, series: [] }} />,
      );
      expect(raw).not.toContain('1.14 s');
      expect(raw).not.toContain('沿用最近有效值');
    });
    test('probe-only rows show availability evidence without inventing traffic', () => {
      expect(healthTone(passing)).toBe('empty');
      expect(uptimeTone(passing)).toBe('healthy');
      const html = renderToStaticMarkup(
        <GroupHealthPanel
          uptime
          stats={{
            ...passing,
            group: 'public',
            series: [{ ...passing, ts: 1800000000 }],
          }}
        />,
      );
      expect(html).toContain('100.00%');
      expect(html).toContain('上游测试 1 / 12 次通过');
      expect(html).toContain('测试补充 1 个时段');
      expect(html).toContain('group-health-bar-healthy');
      expect(html).not.toContain('该时段暂无调用记录');
      expect(html).not.toContain('计入统计 1 次');
      const requestView = renderToStaticMarkup(
        <GroupHealthPanel stats={{ ...passing, series: [] }} />,
      );
      expect(requestView).not.toContain('100.00%');
      expect(requestView).not.toContain('测试补充');
    });
    test('failed tests, no evidence and limited real requests remain distinct', () => {
      expect(
        uptimeTone({ ...passing, uptime_rate: 0, probe_success_count: 0 }),
      ).toBe('degraded');
      expect(
        uptimeTone({
          request_count: 0,
          probe_bucket_count: 0,
          uptime_rate: null,
        }),
      ).toBe('empty');
      expect(
        uptimeTone({
          ...passing,
          request_count: 2,
          success_rate: 0,
          uptime_rate: 33.333,
        }),
      ).toBe('degraded');
      expect(
        uptimeTone({
          request_count: 30,
          success_rate: 0,
          probe_count: 100,
          probe_bucket_count: 0,
          uptime_rate: 0,
        }),
      ).toBe('degraded');
      expect(getUptimeRate({ request_count: 30, success_rate: 90 })).toBe(90);
      expect(getUptimeRate({ ...passing, uptime_rate: null })).toBeNull();
    });
    test('1 to 29 real samples with probe evidence use the calculated tone in summary and hours', () => {
      for (const count of [1, 29]) {
        const stats = {
          ...passing,
          request_count: count,
          success_count: count,
          success_rate: 100,
          uptime_sample_count: count + 1,
        };
        expect(healthTone(stats)).toBe('limited');
        expect(uptimeTone(stats)).toBe('healthy');
        expect(uptimeTone({ ...stats, probe_bucket_count: 0 })).toBe('limited');
        const html = renderToStaticMarkup(
          <GroupHealthPanel
            uptime
            stats={{
              ...stats,
              group: 'g',
              series: [{ ...stats, ts: 1800000000 }],
            }}
          />,
        );
        expect(html).toContain('group-health-bar-healthy');
        expect(html).toContain('100.00%');
        expect(html).toContain(`计入统计 ${count} 次`);
        expect(html).toContain('测试补充 1 个时段');
        expect(html).not.toContain('· 样本不足');
        expect(html).not.toContain('group-health-badge-limited');
      }
      expect(
        uptimeTone({
          request_count: 30,
          success_rate: 90,
          uptime_rate: 90,
          probe_bucket_count: 0,
        }),
      ).toBe('warning');
      expect(
        uptimeTone({ ...passing, request_count: 1, uptime_rate: null }),
      ).toBe('empty');
    });
    test('chart uses the same metric, units and missing-hour gaps', () => {
      expect(chartDisplayValue(passing, 'uptime_rate')).toBe(100);
      expect(
        chartDisplayValue({ uptime_rate: null }, 'uptime_rate'),
      ).toBeNull();
      expect(formatChartValue(100, 'uptime_rate')).toBe('100%');
      expect(chartDomain([100, 0], 'uptime_rate').max).toBe(100);
    });
    test('exact model retains probe failures only within authorized groups', () => {
      expect(
        selectHealthGroups({
          groups: [
            { ...passing, group: 'public' },
            { ...passing, group: 'private' },
          ],
          models: [],
          usableGroup: { public: 1 },
          exactModel: true,
        }).map((x) => x.group),
      ).toEqual(['public']);
    });
  });
} else {
  test('uptime component and metric regression in isolated process', () => {
    const child = spawnSync(
      process.execPath,
      ['test', fileURLToPath(import.meta.url)],
      {
        env: { ...process.env, META_UPTIME_TEST: import.meta.url },
        encoding: 'utf8',
      },
    );
    expect(child.status, child.stdout + child.stderr).toBe(0);
  });
}
