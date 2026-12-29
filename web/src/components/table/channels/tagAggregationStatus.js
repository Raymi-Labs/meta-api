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
import { normalizeChannelGroups } from './modals/channelFormUtils.js';

// Match complete group names (vip and svip can coexist). A zero response
// time is an untested channel and must not lower the measured average.
export function summarizeTagChannels(channels) {
  const times = channels
    .map((channel) => channel.response_time)
    .filter((ms) => ms > 0);
  return {
    group: normalizeChannelGroups(
      channels.map((channel) => channel.group).join(','),
    ).join(','),
    response_time: times.length
      ? Math.round(times.reduce((sum, ms) => sum + ms, 0) / times.length)
      : 0,
  };
}

const getTagAggregationProgressColor = (enabledPercent) => {
  if (enabledPercent >= 70) {
    return 'var(--semi-color-success)';
  }
  if (enabledPercent > 30) {
    return 'var(--semi-color-warning)';
  }
  return 'var(--semi-color-danger)';
};

const isEffectivelyEnabledChannel = (channel) =>
  channel?.status === 1 && channel?.effective_available !== false;

export const getTagAggregationStatus = (channels = []) => {
  const totalCount = Array.isArray(channels) ? channels.length : 0;
  const enabledCount = totalCount
    ? channels.filter(isEffectivelyEnabledChannel).length
    : 0;
  const disabledCount = Math.max(totalCount - enabledCount, 0);
  const progressPercent =
    totalCount > 0 ? Math.round((enabledCount / totalCount) * 100) : 0;

  return {
    totalCount,
    enabledCount,
    disabledCount,
    progressPercent,
    progressStroke: getTagAggregationProgressColor(progressPercent),
    isAllEnabled: totalCount > 0 && disabledCount === 0,
    isAllDisabled: totalCount > 0 && enabledCount === 0,
    isMixed: enabledCount > 0 && disabledCount > 0,
    countLabel: `${enabledCount}/${totalCount}`,
  };
};
