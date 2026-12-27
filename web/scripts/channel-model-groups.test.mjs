import test from 'node:test';
import assert from 'node:assert/strict';
import {
  channelGroupCatalog,
  searchChannelModelGroups,
} from '../src/components/table/channels/channelModelGroups.js';

const data = {
  groups: ['default', '通用', 'OpenAI·优选', '空组', 'auto', '通用'],
  models: [
    {
      name: 'gpt-4o',
      groups: ['通用', 'default', 'default', 'auto'],
      vendor: 'OpenAI',
    },
    { name: 'gpt-5', groups: ['通用'], vendor: 'OpenAI' },
    { name: 'claude-3', groups: ['通用', 'OpenAI·优选'], vendor: 'Anthropic' },
    { name: 'anonymous', groups: ['default'] },
    { name: 'stale', groups: ['不存在'], vendor: 'Old' },
  ],
};

test('model associations take precedence over group name prefixes and deduplicate common groups', () => {
  const { options, byVendor, rows } = channelGroupCatalog(data, '其他');
  assert.equal(options.length, 4);
  assert.ok(options.some(({ value }) => value === '空组'));
  assert.deepEqual(
    new Set(byVendor.get('OpenAI').map((g) => g.value)),
    new Set(['default', '通用']),
  );
  assert.deepEqual(
    new Set(byVendor.get('Anthropic').map((g) => g.value)),
    new Set(['通用', 'OpenAI·优选']),
  );
  assert.equal(byVendor.has('Old'), false);
  assert.deepEqual(
    byVendor.get('其他').map((g) => g.value),
    ['default'],
  );
  assert.deepEqual(
    rows.find((r) => r.group === '通用' && r.vendor === 'OpenAI').models,
    ['gpt-4o', 'gpt-5'],
  );
});

test('search matches vendor, group and exact supporting models without combining unrelated pairs', () => {
  const { rows } = channelGroupCatalog(data, '其他');
  assert.deepEqual(searchChannelModelGroups(rows, '', ' GPT-5 '), [
    { vendor: 'OpenAI', group: '通用', models: ['gpt-5'] },
  ]);
  assert.equal(searchChannelModelGroups(rows, 'Anthropic', 'gpt-5').length, 0);
  assert.equal(searchChannelModelGroups(rows, '', '通用').length, 2);
  assert.equal(searchChannelModelGroups(rows, '', 'anthropic').length, 2);
  assert.equal(searchChannelModelGroups(rows, 'OpenAI', '').length, 2);
});

test('legacy group arrays remain selectable without fabricating mappings', () => {
  const { options, vendorOptions } = channelGroupCatalog(
    ['default', 'a·b'],
    '其他',
  );
  assert.equal(options.length, 2);
  assert.deepEqual(vendorOptions, []);
  assert.throws(() => channelGroupCatalog(null, '其他'));
});

test('group and model names can also be JavaScript property names', () => {
  const { rows } = channelGroupCatalog(
    {
      groups: ['__proto__'],
      models: [
        { name: 'constructor', vendor: '__proto__', groups: ['__proto__'] },
      ],
    },
    '其他',
  );
  assert.deepEqual(rows, [
    { vendor: '__proto__', group: '__proto__', models: ['constructor'] },
  ]);
});
