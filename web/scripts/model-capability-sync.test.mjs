import assert from 'node:assert/strict';
import { test } from 'node:test';
import { requestModelCapabilitySync } from '../src/helpers/modelCapabilitySync.js';

test('sync uses the administrator capability endpoint and reports changed models', async () => {
  const calls = [];
  const result = await requestModelCapabilitySync({
    post: async (...args) => {
      calls.push(args);
      return {
        data: {
          success: true,
          data: {
            matched: 8,
            created: 2,
            updated: 3,
            skipped: 3,
            pricing_updated: 4,
          },
        },
      };
    },
  });
  assert.deepEqual(calls, [['/api/models/sync_capabilities']]);
  assert.deepEqual(result, { created: 2, updated: 3, pricingUpdated: 4 });
});

test('business failure remains a failure with its server message', async () => {
  const response = {
    data: { success: false, message: 'Sync already running' },
  };
  await assert.rejects(
    requestModelCapabilitySync({ post: async () => response }),
    (error) => error.response === response,
  );
});

test('network failure is propagated and malformed responses cannot report success', async () => {
  const unavailable = new Error('Network unavailable');
  await assert.rejects(
    requestModelCapabilitySync({
      post: async () => {
        throw unavailable;
      },
    }),
    (error) => error === unavailable,
  );
  await assert.rejects(
    requestModelCapabilitySync({ post: async () => ({ data: {} }) }),
  );
  assert.deepEqual(
    await requestModelCapabilitySync({
      post: async () => ({
        data: {
          success: true,
          data: { created: -1, updated: '9', pricing_updated: -1 },
        },
      }),
    }),
    { created: 0, updated: 0, pricingUpdated: 0 },
  );
});

test('partial source failures remain visible alongside applied counts', async () => {
  const result = await requestModelCapabilitySync({
    post: async () => ({
      data: {
        success: true,
        data: { created: 1, updated: 2, source_failures: 3 },
      },
    }),
  });
  assert.deepEqual(result, {
    created: 1,
    updated: 2,
    sourceFailures: 3,
    pricingUpdated: 0,
  });
});

import {
  fillMissingPrices,
  modelManagementURL,
} from '../src/helpers/modelCapabilitySync.js';

test('catalog gap filters survive pagination and encode keywords', () => {
  const f = {
    searchKeyword: 'A&B+?=价',
    searchVendor: 'Cloud',
    missingPrice: true,
  };
  const u = new URL(modelManagementURL(2, 50, 'all', f), 'https://example.org');
  assert.equal(u.pathname, '/api/models/search');
  assert.deepEqual(Object.fromEntries(u.searchParams), {
    keyword: f.searchKeyword,
    vendor: 'Cloud',
    p: '2',
    page_size: '50',
    missing_official_price: 'true',
  });
  assert.equal(
    modelManagementURL(1, 10, 'all', {}),
    '/api/models/?p=1&page_size=10',
  );
  assert.equal(
    modelManagementURL(2, 20, '9', { missingPrice: true }),
    '/api/models/search?vendor=9&p=2&page_size=20&missing_official_price=true',
  );
});

test('fill only submits the selected identities and rejects misreported counts', async () => {
  const rows = [
    {
      id: 42,
      model_name: 'deepseek-web-search',
      description: 'local',
      official_pricing: {},
    },
  ];
  let n = 0;
  const result = { updated: 0, pending: 1, skipped: 0 };
  const api = {
    post: async (path, body) => {
      n++;
      assert.equal(path, '/api/models/fill_official_prices');
      assert.deepEqual(body, {
        models: [{ id: 42, model_name: 'deepseek-web-search' }],
      });
      return { data: { success: true, data: result } };
    },
  };
  await assert.rejects(fillMissingPrices(api, []));
  await assert.rejects(fillMissingPrices(api, Array(101).fill(rows[0])));
  assert.equal(n, 0);
  assert.deepEqual(await fillMissingPrices(api, rows), result);
  result.updated = 1;
  await assert.rejects(fillMissingPrices(api, rows));
});
