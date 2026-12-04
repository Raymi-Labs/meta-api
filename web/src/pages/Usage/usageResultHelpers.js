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

const QUERY_MODES = [
  {
    key: 'single',
    label: '单一',
    title: '查询单个 Key 的完整详情',
    placeholder: '请输入单个 API Key',
    note: '适合排查某一个 Key 的额度、套餐和模型消耗。',
  },
  {
    key: 'aggregate',
    label: '聚合',
    title: '同时查询多个 Key 的总览',
    placeholder: '请输入多个 API Key，使用英文逗号分隔',
    note: '适合做整体总览，结果会同时展示聚合数据和每 Key 明细。',
  },
];

const PERIOD_OPTIONS = [
  { key: 'today', label: '今日' },
  { key: 'week', label: '本周' },
  { key: 'month', label: '本月' },
];

const PERIOD_LABELS = {
  hourly: '每小时',
  daily: '每天',
  weekly: '每周',
  monthly: '每月',
  yearly: '每年',
  custom: '自定义',
  none: '无',
};

const TOKEN_STATUS_MAP = {
  1: { text: '已启用', color: 'green' },
  2: { text: '已禁用', color: 'red' },
  3: { text: '已过期', color: 'grey' },
  4: { text: '已耗尽', color: 'orange' },
};

function parseKeys(raw) {
  return [
    ...new Set(
      String(raw || '')
        .split(/[,\n，]/)
        .map((item) => item.trim())
        .filter(Boolean)
        .map((item) => (item.startsWith('sk-') ? item.slice(3) : item)),
    ),
  ];
}

function getDistribution(source) {
  const distribution = source?.token_distribution || {};
  const input = Number(
    distribution.input_tokens ??
      source?.input_tokens ??
      source?.prompt_tokens ??
      0,
  );
  const completion = Number(
    distribution.completion_tokens ?? source?.completion_tokens ?? 0,
  );
  const cacheRead = Number(
    distribution.cache_read_tokens ?? source?.cache_read_tokens ?? 0,
  );
  const cacheCreation = Number(
    distribution.cache_creation_tokens ?? source?.cache_creation_tokens ?? 0,
  );
  const total = Number(
    distribution.total_tokens ??
      source?.total_tokens ??
      source?.period_token_count ??
      input + completion + cacheRead + cacheCreation,
  );
  const cacheCreationSupported = Boolean(
    distribution.cache_creation_supported ??
      source?.cache_creation_supported ??
      cacheCreation > 0,
  );
  return {
    input,
    completion,
    cacheRead,
    cacheCreation,
    total,
    cacheCreationSupported,
  };
}

function getPercent(used, total) {
  if (!total || total <= 0) return 0;
  return Math.min(100, Math.max(0, (Number(used || 0) / Number(total)) * 100));
}

function getIdentity(item) {
  const id = Number(item?.token_id ?? item?.id ?? 0);
  if (id > 0) return `id:${id}`;
  return (
    item?.masked_key ||
    item?.raw_key ||
    item?.normalized_key ||
    item?.name ||
    ''
  );
}

function mergeAggregateDetails(usageData, statsData) {
  const merged = new Map();
  const usageItems =
    usageData?.tokens || usageData?.items || usageData?.key_details || [];
  const statItems = statsData?.key_stats || [];

  usageItems.forEach((item) => {
    const key = getIdentity(item);
    if (key) merged.set(key, { ...item });
  });

  statItems.forEach((item) => {
    const key = getIdentity(item);
    if (!key) return;
    merged.set(key, { ...(merged.get(key) || {}), ...item });
  });

  return [...merged.values()].sort(
    (a, b) => Number(b.period_quota || 0) - Number(a.period_quota || 0),
  );
}

const SHARE_TONES = ['blue', 'teal', 'gold', 'violet'];

export {
  QUERY_MODES,
  PERIOD_OPTIONS,
  TOKEN_STATUS_MAP,
  PERIOD_LABELS,
  parseKeys,
  getDistribution,
  getPercent,
  getIdentity,
  mergeAggregateDetails,
  SHARE_TONES,
};
