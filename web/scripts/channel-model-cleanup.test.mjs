import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  cleanupKey,
  cleanupRows,
  cleanupTargets,
  selectExactModels,
} from '../src/components/table/channels/channelModelCleanup.js';
const channels = [
  {
    id: 1,
    name: 'alpha',
    version: 'A',
    candidates: [
      { model: 'image', success: 0 },
      { model: 'Image', success: 8 },
      { model: 'image-pro', success: null },
    ],
  },
  {
    id: 2,
    name: 'beta',
    version: 'B',
    candidates: [
      { model: 'image', success: 0 },
      { model: 'name with spaces', success: 2 },
    ],
  },
];
test('paste matches exact ids, not prefixes or case variants', () => {
  const all = cleanupRows(channels);
  const { keys, unmatched } = selectExactModels(
    all,
    'image，image\nname with spaces;wrong\tIMAGE',
  );
  assert.deepEqual(unmatched, ['wrong', 'IMAGE']);
  assert.deepEqual(cleanupTargets(channels, keys), [
    { id: 1, version: 'A', models: ['image'] },
    { id: 2, version: 'B', models: ['image', 'name with spaces'] },
  ]);
});
test('filtering and channel identity keep repeated models independent', () => {
  assert.equal(cleanupRows(channels, '#2').length, 2);
  assert.equal(cleanupRows(channels, 'IMAGE').length, 4);
  assert.equal(cleanupRows(channels, 'alpha').length, 3);
  assert.deepEqual(
    cleanupTargets(
      channels,
      new Set([cleanupKey(2, 'image'), cleanupKey(9, 'image')]),
    ),
    [{ id: 2, version: 'B', models: ['image'] }],
  );
});
