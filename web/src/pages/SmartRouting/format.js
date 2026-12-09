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

export const STREAM_STALL_TIMEOUT_DEFAULT = 180;
export const STREAM_STALL_TIMEOUT_MIN = 30;
export const STREAM_STALL_TIMEOUT_MAX = 600;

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
