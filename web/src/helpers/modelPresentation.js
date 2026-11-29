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

export const MODEL_MODALITY_LABELS = {
  text: '文本',
  image: '图像',
  audio: '音频',
  video: '视频',
  file: '文件',
};

export function formatModelContextExact(value) {
  return Number.isSafeInteger(Number(value)) && Number(value) > 0
    ? Number(value).toLocaleString() + ' tokens'
    : undefined;
}

export function formatModelContext(value) {
  if (!formatModelContextExact(value)) return '—';
  const tokens = Number(value);
  // Keep the compact limit conservative; the tooltip retains the exact value.
  if (tokens >= 1000000) return `${Math.floor(tokens / 100000) / 10}M`;
  if (tokens >= 1000) return `${Math.floor(tokens / 1000)}K`;
  return `${tokens} tokens`;
}

export function formatModelContextFallback(model) {
  // For non-text models (image/audio/video), context_length being 0 or missing is expected
  const inputModalities = model?.input_modalities || [];
  const hasText = inputModalities.includes('text');
  const hasNonText = inputModalities.some(m => ['image', 'audio', 'video', 'file'].includes(m));

  if (!hasText && hasNonText) {
    return '不适用'; // Non-text models don't have text context
  }
  return '未配置'; // Text models should have context_length
}

export function formatModelThroughput(value) {
  return value != null && Number.isFinite(Number(value)) && Number(value) >= 0
    ? `${Number(value).toFixed(1)} tok/s`
    : '—';
}

// Resolve names against the entire visible catalog, before filtering or pagination.
export function getModelCatalogTitles(models) {
  const visibleText = (s) => s.normalize('NFC').trim().replace(/\s+/gu, ' ');
  const titles = new Map(
    models.map(({ model_name: id, display_name: alias }) => [
      id,
      alias?.trim() ? alias : id,
    ]),
  );
  const owners = new Map();
  for (const [id, title] of titles) {
    const key = visibleText(title);
    if (!owners.has(key)) owners.set(key, []);
    owners.get(key).push(id);
  }
  const fallbackIds = new Set();
  for (const ids of owners.values()) {
    if (ids.length > 1) {
      for (const id of ids) fallbackIds.add(id);
    }
  }
  // An ID used as a fallback can displace another alias. Set iteration also
  // visits those new conflicts, but no model can fall back more than once.
  for (const id of fallbackIds) {
    titles.set(id, id);
    for (const other of owners.get(visibleText(id)) || [])
      fallbackIds.add(other);
  }
  return titles;
}

// Round the original converted amount, not an already rounded price string.
export function formatModelCardPrice(amount, symbol = '$') {
  if (amount == null || !Number.isFinite(amount) || amount < 0) return null;
  const value = new Intl.NumberFormat('en-US', {
    useGrouping: false,
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  }).format(amount);
  return amount > 0 && value === '0.00'
    ? `<${symbol}0.01`
    : `${symbol}${value}`;
}

// Nested controls and text selection retain their own interactions.
export function shouldNavigateModelCard(event, selection = '') {
  return (
    !event.defaultPrevented &&
    event.button === 0 &&
    !selection &&
    !event.target.closest(
      'a,button,input,label,select,textarea,[role="checkbox"],.semi-checkbox',
    )
  );
}

export function selectComparisonGroups(available, selected, limit = 4) {
  return [...new Set(selected)]
    .filter((name) => available.includes(name))
    .slice(0, limit);
}

export function chartMetricValue(point, metric) {
  const value = point?.[metric];
  if (
    metric === 'request_count' &&
    !(Number(value) > 0) &&
    !point?.observed_count &&
    !point?.model_usage_reference
  )
    return null;
  return value != null && Number.isFinite(Number(value)) && Number(value) >= 0
    ? Number(value)
    : null;
}
