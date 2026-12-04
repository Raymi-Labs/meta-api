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

const normalizeChannelLimitValues = (channelLimits) => {
  const seen = new Set();
  return (channelLimits || []).reduce((values, channelId) => {
    const normalized = String(channelId || '').trim();
    if (!normalized || seen.has(normalized)) {
      return values;
    }
    seen.add(normalized);
    values.push(normalized);
    return values;
  }, []);
};

const sortChannelOptions = (optionList) => {
  return [...optionList].sort((a, b) => {
    const aAvailable = a?.available !== false;
    const bAvailable = b?.available !== false;
    if (aAvailable !== bAvailable) {
      return aAvailable ? -1 : 1;
    }
    if (a.channelName === b.channelName) {
      return String(b.value).localeCompare(String(a.value), 'zh-CN', {
        numeric: true,
      });
    }
    return String(a.channelName || '').localeCompare(
      String(b.channelName || ''),
      'zh-CN',
    );
  });
};

function hasAccessLimits(values) {
  return Boolean(
    values.model_limits?.length ||
      values.routing_enabled ||
      values.cross_group_retry ||
      (values.payer !== 'enterprise' && values.channel_limits?.length) ||
      String(values.allow_ips || '').trim() ||
      Number(values.max_concurrency) > 0 ||
      Number(values.window_request_limit) > 0 ||
      Number(values.window_seconds) > 0,
  );
}
function hasQuotaSettings(values) {
  return (
    !values.unlimited_quota ||
    values.expired_time !== -1 ||
    values.package_enabled ||
    Number(values.enterprise_limit_amount) > 0
  );
}
export {
  normalizeChannelLimitValues,
  sortChannelOptions,
  hasAccessLimits,
  hasQuotaSettings,
};
