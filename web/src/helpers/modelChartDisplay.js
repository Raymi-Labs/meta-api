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

import { videoTimingMetrics } from './modelHealthMetrics';
import { chartMetricValue } from './modelPresentation';
import { modelPerformance, modelUptime } from './modelPerformance';
import {
  getUptimeRate,
  getHealthMeasurement,
} from '../components/group-health/healthUtils';

export const isLatencyMetric = (metric) =>
  metric === 'avg_ttft_ms' ||
  metric === 'avg_completion_ms' ||
  videoTimingMetrics.some(({ key }) => key === metric);

export const isUsageMetric = (metric) =>
  metric === 'total_tokens' || metric === 'request_count';

// Locale compact notation can leave long numbers unabridged (for example de).
// Keep count labels bounded across languages; details retain the full count.
export function formatCompactUsage(value) {
  if (value == null || !Number.isFinite(value) || value < 0) return '—';
  const suffixes = ['', 'K', 'M', 'B', 'T'];
  let index = 0;
  while (value >= 1000 ** (index + 1) && index < suffixes.length - 1) index++;
  let rounded = Math.round((value / 1000 ** index) * 10) / 10;
  if (rounded >= 1000 && index < suffixes.length - 1) {
    index++;
    rounded = Math.round((value / 1000 ** index) * 10) / 10;
  }
  if (index === 4 && rounded >= 1000) {
    return value.toExponential(1).replace('.0e', 'e').replace('e+', 'e');
  }
  return String(rounded) + suffixes[index];
}

export function formatChartDetailValue(value, metric) {
  if (isUsageMetric(metric)) {
    return value != null && Number.isFinite(value) && value >= 0
      ? new Intl.NumberFormat(undefined, { maximumFractionDigits: 0 }).format(
          value,
        )
      : '—';
  }
  return formatChartValue(value, metric);
}

export function chartDisplayValue(point, metric) {
  const measurement = chartMeasurement(point, metric);
  const value =
    metric === 'uptime_rate'
      ? chartMetricValue({ uptime_rate: getUptimeRate(point) }, metric)
      : measurement
        ? chartMetricValue({ [metric]: measurement.value }, metric)
        : chartMetricValue(point, metric);
  return value == null ? null : isLatencyMetric(metric) ? value / 1000 : value;
}

export function chartMeasurement(point, metric) {
  const key = {
    avg_ttft_ms: 'ttft',
    avg_completion_ms: 'completion',
    cache_hit_rate: 'cache',
    avg_output_tps: 'output_tps',
  }[metric];
  // Historical reference values belong in summaries, not in time-series
  // buckets. Filling a missing bucket makes a stale or anomalous sample look
  // like a continuous measurement.
  return key ? getHealthMeasurement(point, key, false) : null;
}

// A current snapshot can replace an empty plot, but cannot become hourly history.
export function chartPerformanceReference(group, metric, now = Date.now()) {
  if (
    !['avg_ttft_ms', 'avg_output_tps', 'uptime_rate'].includes(metric) ||
    (group.series || []).some(
      (point) => chartDisplayValue(point, metric) != null,
    )
  )
    return null;
  if (metric === 'uptime_rate') {
    const uptime = modelUptime(group, now);
    return uptime.external ? uptime.value : null;
  }
  const display = modelPerformance(group, 'ttft', now);
  if (metric === 'avg_ttft_ms' && display.externalLatency) {
    return display.latency.value / 1000;
  }
  if (metric === 'avg_output_tps' && display.externalThroughput) {
    return display.throughput;
  }
  return null;
}

export function formatChartValue(value, metric, withUnit = true) {
  if (value == null || !Number.isFinite(value)) return '—';
  if (isLatencyMetric(metric)) return value.toFixed(2) + (withUnit ? ' s' : '');
  if (isUsageMetric(metric)) return formatCompactUsage(value);
  const number = new Intl.NumberFormat(undefined, {
    maximumFractionDigits: ['success_rate', 'uptime_rate'].includes(metric)
      ? 2
      : 1,
    notation: Math.abs(value) >= 10000 ? 'compact' : 'standard',
  }).format(value);
  const unit = ['success_rate', 'uptime_rate'].includes(metric)
    ? '%'
    : metric === 'avg_output_tps'
      ? ' tok/s'
      : '';
  return number + (withUnit ? unit : '');
}

export function chartDomain(values, metric) {
  if (['success_rate', 'uptime_rate'].includes(metric)) {
    const minimum = Math.min(100, ...values);
    // Show small changes near 100%, with explicit ticks and a bounded scale.
    const step = minimum >= 95 ? 1 : minimum >= 80 ? 5 : 25;
    const min = Math.max(0, Math.floor((minimum - step) / step) * step);
    return {
      min,
      max: 100,
      ticks: Array.from({ length: 5 }, (_, i) => min + ((100 - min) * i) / 4),
    };
  }
  const peak = Math.max(0, ...values);
  const rawStep = Math.max(
    (peak || 1) / 4,
    isLatencyMetric(metric) ? 0.01 : isUsageMetric(metric) ? 1 : 0,
  );
  const magnitude = 10 ** Math.floor(Math.log10(rawStep));
  const niceStep =
    [1, 2, 2.5, 5, 10].find((n) => n * magnitude >= rawStep) * magnitude;
  const step = isUsageMetric(metric) ? Math.ceil(niceStep) : niceStep;
  return { min: 0, max: step * 4, ticks: [0, 1, 2, 3, 4].map((n) => n * step) };
}

// Hourly observations must not be joined across missing buckets.
export function contiguousChartPoints(previous, current, bucketSeconds = 3600) {
  return (
    previous != null &&
    current > previous &&
    current - previous <= bucketSeconds
  );
}

// Summaries can show current/history/reference values without becoming chart points.
export function chartSummary(group, metric, now = Date.now()) {
  const actual = chartDisplayValue(group, metric);
  if (actual != null) return { value: actual, kind: 'measured' };
  const external = chartPerformanceReference(group, metric, now);
  if (external != null) {
    const summary = { value: external, kind: 'external' };
    if (metric === 'avg_ttft_ms' || metric === 'avg_output_tps') {
      const perf = modelPerformance(group, 'ttft', now);
      if (
        (metric === 'avg_ttft_ms' ? perf.latencyWindow : perf.speedWindow) ===
        1440
      )
        summary.windowMinutes = 1440;
    }
    return summary;
  }
  // Existing same-scope last-valid measurements belong only in summaries.
  const field = {
    avg_ttft_ms: 'ttft',
    avg_output_tps: 'output_tps',
    cache_hit_rate: 'cache',
    avg_completion_ms: 'completion',
  }[metric];
  if (field) {
    const measured = getHealthMeasurement(group, field, true);
    if (
      measured.referenceTs &&
      measured.value != null &&
      Number.isFinite(Number(measured.value))
    ) {
      return {
        value: isLatencyMetric(metric) ? measured.value / 1000 : measured.value,
        kind: 'history',
      };
    }
  }
  return { value: null, kind: 'missing' };
}

// An unsupported/unsampled metric should not become an empty comparison panel.
export function hasChartData(groups, metric) {
  return groups.some(
    (g) =>
      chartSummary(g, metric).value != null ||
      (g.series || []).some((p) => chartDisplayValue(p, metric) != null),
  );
}
