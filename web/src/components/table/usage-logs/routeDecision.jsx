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

import React from 'react';
import { Typography } from '@douyinfe/semi-ui';

const { Text } = Typography;

function buildChannelText(record) {
  const channelId = record?.channel ?? '-';
  const channelName = record?.channel_name ? ` (${record.channel_name})` : '';
  return `#${channelId}${channelName}`;
}

function pushIfPresent(lines, label, value) {
  if (value === undefined || value === null || value === '') {
    return;
  }
  lines.push({ label, value });
}

function formatAffinityMissText(miss, t) {
  if (!miss || !miss.reason) {
    return '';
  }
  const reasonMap = {
    no_rule_matched: t('未匹配亲和规则'),
    key_missing: t('未提取到会话标识'),
    cache_miss: t('首次会话未命中缓存'),
    channel_excluded: t('原亲和渠道已在排除列表'),
    channel_disabled: t('原亲和渠道已停用或不存在'),
    channel_unauthorized: t('原亲和渠道无权使用'),
    channel_unavailable: t('原亲和渠道处于冷却或临时不可用'),
    model_mismatch: t('原亲和渠道未启用当前模型'),
    model_circuit_open: t('原亲和渠道当前模型熔断'),
    route_health_unhealthy: t('原亲和渠道健康度异常已避让'),
    request_mismatch: t('原亲和渠道不满足本次请求能力或档位'),
    capacity_degraded: t('原亲和渠道满载已降级换渠'),
    reconciled_replaced: t('准入前已改选其他渠道'),
  };
  const label = reasonMap[miss.reason] || String(miss.reason);
  const details = [];
  if (miss.bound_channel_id) {
    details.push(`#${miss.bound_channel_id}`);
  }
  if (miss.rule_name) {
    details.push(miss.rule_name);
  }
  if (miss.key_source) {
    const keyTarget = miss.key_path || miss.key_key;
    details.push(
      keyTarget ? `${miss.key_source}:${keyTarget}` : miss.key_source,
    );
  }
  return details.length > 0 ? `${label}（${details.join(' · ')}）` : label;
}

export function renderRouteDecisionContent(record, other, t) {
  const adminInfo = other?.admin_info || {};
  const affinity = adminInfo?.channel_affinity || null;
  const affinityMiss = !affinity
    ? adminInfo?.channel_affinity_miss || null
    : null;
  const channelChain = Array.isArray(adminInfo?.use_channel)
    ? adminInfo.use_channel.filter(Boolean)
    : [];
  const requestConversion = Array.isArray(other?.request_conversion)
    ? other.request_conversion.filter(Boolean)
    : [];

  const lines = [];

  pushIfPresent(lines, t('最终命中渠道'), buildChannelText(record));
  if (channelChain.length > 0) {
    pushIfPresent(lines, t('渠道链路'), channelChain.join(' -> '));
  }
  pushIfPresent(
    lines,
    t('使用分组'),
    affinity?.using_group || record?.group || '',
  );
  if (affinity?.rule_name) {
    pushIfPresent(lines, t('亲和性规则'), affinity.rule_name);
  }
  if (
    affinity?.selected_group &&
    affinity.selected_group !== affinity?.using_group
  ) {
    pushIfPresent(lines, t('亲和性选组'), affinity.selected_group);
  }
  if (affinityMiss) {
    pushIfPresent(
      lines,
      t('亲和未命中原因'),
      formatAffinityMissText(affinityMiss, t),
    );
  }
  if (adminInfo?.is_multi_key) {
    pushIfPresent(
      lines,
      t('多 Key 命中'),
      t('第 {{index}} 个 Key', {
        index: Number(adminInfo.multi_key_index || 0) + 1,
      }),
    );
  }
  if (other?.is_model_mapped && other?.upstream_model_name) {
    pushIfPresent(
      lines,
      t('模型映射'),
      `${record?.model_name || '-'} -> ${other.upstream_model_name}`,
    );
  }
  if (requestConversion.length > 0) {
    pushIfPresent(lines, t('请求格式转换'), requestConversion.join(' -> '));
  }
  pushIfPresent(lines, t('请求路径'), other?.request_path);
  if (record?.type === 5) {
    pushIfPresent(lines, t('错误类型'), other?.error_type);
    pushIfPresent(lines, t('错误代码'), other?.error_code);
    pushIfPresent(lines, t('状态码'), other?.status_code);
    pushIfPresent(lines, t('拦截原因'), other?.reject_reason);
  }

  if (lines.length === 0) {
    return null;
  }

  return (
    <div
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: 8,
        maxWidth: 720,
      }}
    >
      {lines.map((item) => (
        <div
          key={`${item.label}-${item.value}`}
          style={{
            display: 'flex',
            alignItems: 'flex-start',
            gap: 10,
            lineHeight: 1.6,
          }}
        >
          <Text
            strong
            style={{
              minWidth: 96,
              color: 'var(--semi-color-text-1)',
              flexShrink: 0,
            }}
          >
            {item.label}
          </Text>
          <Text
            style={{
              whiteSpace: 'normal',
              wordBreak: 'break-word',
              color: 'var(--semi-color-text-0)',
            }}
          >
            {String(item.value)}
          </Text>
        </div>
      ))}
    </div>
  );
}
