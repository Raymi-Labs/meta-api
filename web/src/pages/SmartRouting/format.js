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

export const formatPercent = (value) =>
  value == null || Number.isNaN(value) ? '-' : `${(value * 100).toFixed(1)}%`;

// Histogram percentiles are bin upper bounds; -1 is the open overflow bin.
export const formatLatency = (value) => {
  if (value == null) return '-';
  if (value === -1) return '>120s';
  if (value >= 1000) return `≤${(value / 1000).toFixed(value % 1000 ? 1 : 0)}s`;
  return `≤${value}ms`;
};

export const statusColor = (status) =>
  ({ healthy: 'green', unhealthy: 'red', unknown: 'grey' })[status] || 'grey';

export function routingNotice(t, data) {
  if (!data) return null;
  if (data.enabled === false)
    return {
      type: 'warning',
      description: t('路由观测已关闭（ROUTE_INSIGHT_ENABLED=false）'),
    };
  if (data.memory_cache_enabled === false)
    return {
      type: 'warning',
      description: t(
        '未启用内存缓存（未配置 Redis 且 MEMORY_CACHE_ENABLED 未开启），影子决策与智能路由不会生效。',
      ),
    };
  const on = data.routing?.health_routing_enabled;
  if (
    data.enabled !== true ||
    data.memory_cache_enabled !== true ||
    typeof on !== 'boolean' ||
    (on && typeof data.snapshot_fresh !== 'boolean')
  )
    return { type: 'warning', description: t('当前状态') + ' · ' + t('未知') };
  if (!on)
    return {
      type: 'info',
      description: t('智能路由已关闭。仅记录影子决策，按原顺序选路。'),
    };
  if (!data.snapshot_fresh)
    return {
      type: 'warning',
      description: t('智能路由开关已打开。暂无有效健康快照，按原顺序选路。'),
    };
  if (data.snapshot_failing)
    return {
      active: true,
      type: 'warning',
      description: t('智能路由仍在生效。健康快照刷新失败，暂用上次有效快照。'),
    };
  return {
    active: true,
    type: 'success',
    description: t(
      '智能路由已生效。有可用替代时会避开不健康线路，影子决策继续记录对照。',
    ),
  };
}

// Use the returned bounds and resolution, even when a different filter is loading.
export function reportBucketLabel(t, seconds) {
  if (seconds === 60) return t('按分钟');
  if (seconds === 1800) return t('按半小时');
  if (seconds === 3600) return t('按小时');
  return '';
}

export function reportPeriod(data, language) {
  if (!data?.start_time || !data.end_time || data.start_time > data.end_time)
    return '';
  return new Intl.DateTimeFormat(language, {
    month: 'numeric',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  }).formatRange(data.start_time * 1000, data.end_time * 1000);
}

export const routeReasonLabel = (t, reason) =>
  ({
    low_success_rate: t('成功率低'),
    recent_failure_burst: t('近期集中失败'),
    stream_stall_pressure: t('多条流同时停滞'),
    stream_timeout_burst: t('流式超时频发'),
    slow_ttft: t('首字过慢'),
    insufficient_samples: t('样本不足'),
  })[reason];

// Only the snapshot knows which window triggered the decision. Never fall
// back to the selected group's success rate on older servers.
export function formatRateBasis(t, basis) {
  if (!basis?.total) return '';
  const period = {
    15: t('最近 15 分钟'),
    60: t('最近 1 小时'),
    1440: t('最近 24 小时'),
  }[basis.minutes];
  if (!period) return '';
  return `${t('跨分组')} · ${period} · ${t('成功')} ${basis.success}/${basis.total}`;
}

export const STREAM_STALL_TIMEOUT_DEFAULT = 180;
export const STREAM_STALL_TIMEOUT_MIN = 30;
export const STREAM_STALL_TIMEOUT_MAX = 600;

// The scanner can warn only when the 30-second check precedes its timeout.
export function streamAvoidanceHint(t, timeoutSeconds) {
  const hints = [t('本实例按渠道和模型分别判断。')];
  if (timeoutSeconds > 30) {
    hints.push(
      t(
        '若至少 3 条流在同一段 30 秒内都没有有效输出，新请求优先走其他可用渠道。',
      ),
    );
  }
  hints.push(
    t(
      '若 30 秒内发生至少 2 次流式超时，新请求将避让该线路 60 秒。超时和重试规则不变。',
    ),
  );
  return hints.join(' ');
}

// Mirrors the server: <=0 disables, otherwise clamp to 30–600 seconds.
// Empty or non-numeric input keeps `fallback` (the saved value).
export const normalizeStreamStallTimeout = (raw, fallback) => {
  const text = typeof raw === 'string' ? raw.trim() : raw;
  if (typeof text !== 'number' && (typeof text !== 'string' || text === ''))
    return fallback;
  const value = Math.round(Number(text));
  if (!Number.isFinite(value)) return fallback;
  if (value <= 0) return 0;
  return Math.min(
    STREAM_STALL_TIMEOUT_MAX,
    Math.max(STREAM_STALL_TIMEOUT_MIN, value),
  );
};
