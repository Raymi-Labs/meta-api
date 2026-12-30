import test from 'node:test';
import assert from 'node:assert/strict';
import {
  channelGroupCatalog,
  filterChannelGroup,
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
  const { options, byVendor, pickerByVendor, rows } = channelGroupCatalog(
    data,
    '其他',
  );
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
  assert.deepEqual(
    new Set(pickerByVendor.get('OpenAI').map((g) => g.value)),
    new Set(['default', '通用']),
  );
  assert.deepEqual(
    new Set(pickerByVendor.get('Anthropic').map((g) => g.value)),
    new Set(['通用', 'OpenAI·优选']),
  );
  assert.equal(byVendor.has('Old'), false);
  assert.equal(pickerByVendor.has('Old'), false);
  assert.deepEqual(
    byVendor.get('其他').map((g) => g.value),
    ['default'],
  );
  assert.deepEqual(
    rows.find((r) => r.group === '通用' && r.vendor === 'OpenAI').models,
    ['gpt-4o', 'gpt-5'],
  );
});

test('empty groups fall back to known vendor aliases in picker views while model rows stay model-backed', () => {
  const empty = [
    'Claude · awsb',
    'claude·beta',
    'Claude・jp',
    'Claude • alt',
    'Gemini · 测试1',
    'Glm ·  特价',
    'Kimi · 福利',
    'Qwen · 福利',
    'MiMo · 测试',
    'OpenAI ·  coding',
    'CustomVendor · 专线',
    '未知 · 测试',
    '空组',
  ];
  const catalog = channelGroupCatalog(
    {
      groups: ['Claude · 优质', ...empty],
      empty_groups: empty,
      models: [
        {
          name: 'claude-sonnet-4',
          vendor: 'Anthropic',
          groups: ['Claude · 优质'],
        },
        {
          name: 'custom-1',
          vendor: 'CustomVendor',
          groups: ['Claude · 优质'],
        },
      ],
    },
    '其他',
  );

  // Model-backed view stays strictly aligned with rows.
  assert.deepEqual(
    catalog.vendorOptions.map((o) => o.label),
    ['Anthropic · 1', 'CustomVendor · 1'],
  );
  assert.deepEqual(
    catalog.byVendor.get('Anthropic').map((g) => g.value),
    ['Claude · 优质'],
  );
  assert.equal(catalog.rows.length, 2);

  // Picker view merges empty alias groups into matching existing or canonical vendors.
  assert.deepEqual(
    new Set(catalog.pickerByVendor.get('Anthropic').map((g) => g.value)),
    new Set([
      'Claude · 优质',
      'Claude · awsb',
      'claude·beta',
      'Claude・jp',
      'Claude • alt',
    ]),
  );
  assert.deepEqual(
    catalog.pickerByVendor.get('Google').map((g) => g.value),
    ['Gemini · 测试1'],
  );
  assert.deepEqual(
    catalog.pickerByVendor.get('智谱').map((g) => g.value),
    ['Glm ·  特价'],
  );
  assert.deepEqual(
    catalog.pickerByVendor.get('Moonshot AI').map((g) => g.value),
    ['Kimi · 福利'],
  );
  assert.deepEqual(
    catalog.pickerByVendor.get('阿里巴巴').map((g) => g.value),
    ['Qwen · 福利'],
  );
  assert.deepEqual(
    catalog.pickerByVendor.get('小米 MiMo').map((g) => g.value),
    ['MiMo · 测试'],
  );
  assert.deepEqual(
    catalog.pickerByVendor.get('OpenAI').map((g) => g.value),
    ['OpenAI ·  coding'],
  );
  assert.deepEqual(
    new Set(catalog.pickerByVendor.get('CustomVendor').map((g) => g.value)),
    new Set(['Claude · 优质', 'CustomVendor · 专线']),
  );
  assert.equal(catalog.pickerByVendor.has('未知'), false);
  assert.equal(catalog.pickerByVendor.has('空组'), false);
  assert.ok(catalog.options.some(({ value }) => value === '未知 · 测试'));
  assert.ok(catalog.options.some(({ value }) => value === '空组'));
  assert.ok(
    catalog.pickerVendorOptions.some(
      ({ value, label }) => value === 'Anthropic' && label === 'Anthropic · 5',
    ),
  );
});

test('empty groups merge into custom vendor display names and switch to real models once bound', () => {
  // Custom vendor name "Claude" already present: alias "Anthropic" merges into it instead of duplicating.
  const custom = channelGroupCatalog(
    {
      groups: ['Claude · 优质', 'Anthropic · 专线', 'Claude · awsb'],
      empty_groups: ['Anthropic · 专线', 'Claude · awsb'],
      models: [
        { name: 'claude-3', vendor: 'Claude', groups: ['Claude · 优质'] },
      ],
    },
    '其他',
  );
  assert.equal(custom.pickerByVendor.has('Anthropic'), false);
  assert.deepEqual(
    new Set(custom.pickerByVendor.get('Claude').map((g) => g.value)),
    new Set(['Claude · 优质', 'Anthropic · 专线', 'Claude · awsb']),
  );

  // Once Claude · awsb binds an enabled model from another vendor, real model attribution wins.
  const bound = channelGroupCatalog(
    {
      groups: ['Claude · awsb'],
      empty_groups: ['Claude · awsb'], // Visible bindings win even with conflicting hints.
      models: [{ name: 'gpt-5', vendor: 'OpenAI', groups: ['Claude · awsb'] }],
    },
    '其他',
  );
  assert.equal(bound.pickerByVendor.has('Anthropic'), false);
  assert.deepEqual(
    bound.pickerByVendor.get('OpenAI').map((g) => g.value),
    ['Claude · awsb'],
  );
});

test('missing or scoped-out models do not prove a group is empty', () => {
  const payload = {
    groups: ['Claude · 内部', 'Claude · 新建', 'auto'],
    models: [],
  };
  for (const empty_groups of [undefined, null, [], 'Claude · 内部']) {
    const catalog = channelGroupCatalog({ ...payload, empty_groups }, '其他');
    assert.deepEqual(catalog.pickerVendorOptions, []);
    assert.equal(catalog.options.length, 2);
  }
  const scoped = channelGroupCatalog(
    {
      ...payload,
      empty_groups: ['Claude · 新建', 'Claude · 未配置', 'auto'],
    },
    '其他',
  );
  assert.deepEqual(
    scoped.pickerByVendor.get('Anthropic').map((o) => o.value),
    ['Claude · 新建'],
  );
  assert.deepEqual(scoped.rows, []);
});

test('group search ignores spacing around middle dots without rewriting values or other spaces', () => {
  const names = [
    'Claude · awsb',
    'claude·awsb',
    'CLAUDE・awsb',
    'Claude  •  awsb',
  ];
  const options = names.map((value) => ({ value, label: value }));
  for (const query of [
    'claude·awsb',
    ' CLAUDE  · AWSB ',
    'Claude・awsb',
    'awsb',
  ]) {
    assert.deepEqual(
      options.filter((o) => filterChannelGroup(query, o)).map((o) => o.value),
      names,
    );
  }
  assert.equal(
    filterChannelGroup('Claude·test2', { value: 'Claude · test 2' }),
    false,
  );
  assert.equal(
    filterChannelGroup('claude·awsb', { value: null, label: '全部分组' }),
    false,
  );
  const rows = [
    { vendor: 'OpenAI', group: 'Claude · awsb', models: ['gpt-4o'] },
  ];
  assert.deepEqual(
    searchChannelModelGroups(rows, 'OpenAI', 'claude·awsb'),
    rows,
  );
  assert.deepEqual(
    searchChannelModelGroups(rows, 'Anthropic', 'claude·awsb'),
    [],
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
  const { options, vendorOptions, pickerVendorOptions } = channelGroupCatalog(
    ['default', 'Claude · awsb', 'a·b'],
    '其他',
  );
  assert.equal(options.length, 3);
  assert.deepEqual(vendorOptions, []);
  assert.deepEqual(pickerVendorOptions, []);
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
