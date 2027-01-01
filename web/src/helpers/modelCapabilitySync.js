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

// Keep the mutation result separate from list loading: a failed sync must never
// replace the user's current model list with an empty array.
export async function requestModelCapabilitySync(api) {
  const response = await api.post('/api/models/sync_capabilities');
  if (response?.data?.success !== true) {
    const error = new Error('Model capability sync failed');
    error.response = response;
    throw error;
  }
  const data = response.data.data || {};
  return {
    ...(Number.isSafeInteger(data.source_failures) && data.source_failures > 0
      ? { sourceFailures: data.source_failures }
      : {}),
    pricingUpdated:
      Number.isSafeInteger(data.pricing_updated) && data.pricing_updated >= 0
        ? data.pricing_updated
        : 0,
    created:
      Number.isSafeInteger(data.created) && data.created >= 0
        ? data.created
        : 0,
    updated:
      Number.isSafeInteger(data.updated) && data.updated >= 0
        ? data.updated
        : 0,
  };
}

export function modelManagementURL(page, size, vendorKey, filters = {}) {
  const vendor =
    vendorKey && vendorKey !== 'all' ? vendorKey : filters.searchVendor;
  const params = new URLSearchParams();
  if (filters.searchKeyword) params.set('keyword', filters.searchKeyword);
  if (vendor) params.set('vendor', vendor);
  const path = params.size ? 'search' : '';
  params.set('p', page);
  params.set('page_size', size);
  if (filters.missingPrice) params.set('missing_official_price', 'true');
  return `/api/models/${path}?${params}`;
}

export async function fillMissingPrices(api, rows) {
  const models = rows.map(({ id, model_name }) => ({ id, model_name }));
  if (!models.length || models.length > 100)
    throw new Error('Invalid model selection');
  const response = await api.post(
    '/api/models/fill_official_prices',
    { models },
    { skipErrorHandler: true, timeout: 75000 },
  );
  const data = response?.data?.data;
  if (
    response?.data?.success !== true ||
    !data ||
    ![data.updated, data.pending, data.skipped].every(
      (n) => Number.isSafeInteger(n) && n >= 0,
    ) ||
    data.updated + data.pending + data.skipped !== models.length
  ) {
    throw new Error('Invalid official price response');
  }
  return data;
}
