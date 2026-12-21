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

// Shared by the list and export so every role uses the same selected filters.
export const buildUsageLogQuery = (values, admin, linkedModel = '') => {
  const params = {
    type: values.logType,
    token_name: values.token_name,
    start_timestamp: values.startTimestamp,
    end_timestamp: values.endTimestamp,
    group: values.group,
    request_id: values.request_id,
  };
  const model = (values.model_name || '').trim();
  if (model) {
    // Channel-usage links and hand-written wildcards keep their old syntax.
    if (values.model_name === linkedModel || model.includes('%')) {
      params.model_name =
        values.model_name === linkedModel ? linkedModel : model;
    } else {
      params.model_keyword = model;
    }
  }
  // 付款方只对本人日志有意义；管理员视图跨用户，不带这个条件。
  if (!admin && values.payer) params.payer = values.payer;
  if (admin) {
    for (const key of [
      'username',
      'channel',
      'channel_ids',
      'channel_keyword',
      'group_vendor',
    ]) {
      params[key] = values[key];
    }
  }
  return params;
};

// The first real page pins the predicate for this submitted form, even for a
// zero-row result. Concurrent stats/CSV await it rather than probing again.
export function createUsageLogQuerySession(
  values,
  admin,
  readPage,
  linkedModel,
) {
  const base = buildUsageLogQuery(values, admin, linkedModel);
  const username = String(base.username || '').trim();
  const resolveUser =
    admin &&
    username !== '' &&
    !/^\d+$/.test(username) &&
    !username.startsWith('name:');
  const needsResolution = resolveUser || Boolean(base.model_keyword);
  let resolved;
  async function page(number, size) {
    if (!needsResolution) return readPage(base, number, size);
    if (resolved) return readPage(await resolved, number, size);
    const first = readPage(base, number, size);
    resolved = first
      .then(({ success, message, data }) => {
        const kind = data?.model_keyword_match;
        // Old servers ignore unknown parameters. Never display an unfiltered
        // result (or export it) when the server didn't acknowledge this search.
        const match = data?.user_match;
        if (
          !success ||
          (base.model_keyword && kind !== 'exact' && kind !== 'contains') ||
          (resolveUser &&
            match !== 'contains' &&
            !(
              typeof match === 'string' &&
              /^ids:[1-9]\d*(,[1-9]\d*){0,199}$/.test(match)
            ))
        ) {
          throw new Error(message || '加载日志失败');
        }
        return {
          ...base,
          ...(base.model_keyword && { model_keyword_match: kind }),
          ...(resolveUser && { user_match: match }),
        };
      })
      .catch((error) => {
        resolved = undefined; // A retry belongs to this session, not a new draft.
        throw error;
      });
    await resolved;
    return first;
  }
  return {
    page,
    async parameters() {
      if (!needsResolution) return base;
      if (!resolved) await page(1, 1);
      return resolved;
    },
  };
}

export const readLogExportError = async (error, fallback) => {
  if (!error?.response && error?.message) return error.message;
  try {
    const data = error?.response?.data;
    const payload = data instanceof Blob ? JSON.parse(await data.text()) : data;
    return payload?.message || fallback;
  } catch {
    return fallback;
  }
};
