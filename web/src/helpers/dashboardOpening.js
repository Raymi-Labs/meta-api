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

import { createContext } from 'react';
import { STORAGE_KEYS } from '../constants/dashboard.constants';
import { API } from './apiCore';
import { dashboardPresetRange, isDashboardAdmin } from './dashboardQuery';
import { getStoredUser } from './storage';

export const DashboardOpening = createContext(null);

function defaultGrain() {
  try {
    const value = localStorage.getItem(STORAGE_KEYS.DATA_EXPORT_DEFAULT_TIME);
    return ['hour', 'day', 'week'].includes(value) ? value : 'hour';
  } catch {
    return 'hour';
  }
}

export function initialDashboardQuery() {
  const grain = defaultGrain();
  const { start_timestamp, end_timestamp } = dashboardPresetRange(
    { hour: '24h', day: '7d', week: '30d' }[grain],
  );
  return {
    inputs: {
      username: '',
      token_name: '',
      model_name: '',
      channel: '',
      start_timestamp,
      end_timestamp,
      data_export_default_time: '',
    },
    grain,
  };
}

export function dashboardRequest(inputs, grain, admin) {
  const start = Math.floor(Date.parse(inputs.start_timestamp) / 1000);
  const end = Math.floor(Date.parse(inputs.end_timestamp) / 1000);
  const path = admin
    ? `/api/data/?username=${encodeURIComponent(inputs.username)}&`
    : '/api/data/self?';
  return {
    start,
    end,
    url: `${path}start_timestamp=${start}&end_timestamp=${end}&default_time=${grain}`,
  };
}

export function requestDashboardUsage(url, userId) {
  const controller = new AbortController();
  const response = API.get(url, {
    headers: { 'New-API-User': userId },
    timeout: 25000,
    disableDuplicate: true,
    signal: controller.signal,
    skipErrorHandler: true,
  });
  return { controller, response };
}

export function dashboardOwner(user) {
  return user?.id
    ? `${user.id}:${user.role}:${user.group || ''}:${isDashboardAdmin(user) ? '1' : '0'}`
    : null;
}

// A single hand-off per route entry. Loading the console shell on a public
// page must never issue an account query. The server still authenticates it.
export function createDashboardOpening(pathname) {
  if (!/^\/console\/?$/i.test(pathname)) return null;
  const user = getStoredUser();
  const owner = dashboardOwner(user);
  if (!owner) return null;
  const userId = user.id;
  const initial = initialDashboardQuery();
  const { url } = dashboardRequest(
    initial.inputs,
    initial.grain,
    isDashboardAdmin(user),
  );
  let pending;
  let claimed = false;
  const cancel = () => {
    pending?.controller.abort();
    pending = null;
  };
  const matches = (account) =>
    !claimed &&
    owner === dashboardOwner(account) &&
    owner === dashboardOwner(getStoredUser()) &&
    initial.grain === defaultGrain();
  return {
    start() {
      if (claimed || pending) return;
      pending = requestDashboardUsage(url, userId);
      // The route can still be downloading when an early request fails.
      // Keep the original rejection for the normal dashboard error handler.
      pending.response.catch(() => {});
    },
    cancel,
    initialFor(account) {
      return matches(account) ? initial : null;
    },
    take(account, requestedUrl) {
      const match = matches(account) && url === requestedUrl;
      claimed = true;
      if (!match) cancel();
      const request = pending;
      pending = null;
      return request;
    },
  };
}
