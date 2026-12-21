import test from 'node:test';
import assert from 'node:assert/strict';
import {
  normalizeUsageLogFilters,
  normalizeUsageLogGroupOptions,
} from '../src/helpers/usageLogQuery.js';
import {
  buildUsageLogQuery,
  createUsageLogQuerySession,
} from '../src/helpers/usageLogExport.js';

test('applied filters retain channels and timestamps after the form draft changes', () => {
  const draft = {
    dateRange: [
      new Date('2026-10-28T00:00:00Z'),
      new Date('2026-10-28T01:00:00Z'),
    ],
    channel_ids: [2, 3],
    logType: '5',
    model_name: 'model+a/b',
    username: 'name:123',
    group: 'vip',
    request_id: 'request-fixture',
  };
  const applied = normalizeUsageLogFilters(draft);
  draft.channel_ids.push(4);
  draft.model_name = 'other';
  draft.dateRange[0].setHours(12);
  const query = buildUsageLogQuery(applied, true);
  assert.equal(query.channel_ids, '2,3');
  assert.equal(query.model_keyword, 'model+a/b');
  assert.equal(
    new URLSearchParams(new URLSearchParams(query).toString()).get(
      'model_keyword',
    ),
    'model+a/b',
  );
  assert.equal(Object.hasOwn(query, 'model_name'), false);
  assert.equal(query.end_timestamp - query.start_timestamp, 3600);
  assert.equal(query.type, 5);
  assert.equal(query.username, 'name:123');
  assert.equal(query.request_id, 'request-fixture');
});
test('self queries cannot include administrator filter fields', () => {
  const query = buildUsageLogQuery(
    normalizeUsageLogFilters({
      dateRange: ['2026-10-28 00:00:00', '2026-10-28 01:00:00'],
      username: 'other',
      channel: '4',
      channel_ids: [5],
      channel_keyword: 'secret',
      group_vendor: 'vendor',
      group: 'allowed',
    }),
    false,
  );
  for (const key of [
    'username',
    'channel',
    'channel_ids',
    'channel_keyword',
    'group_vendor',
  ])
    assert.equal(Object.hasOwn(query, key), false);
  assert.equal(query.group, 'allowed');
});
test('cleared or invalid dates remain invalid instead of silently widening the query', () => {
  for (const dateRange of [null, [], ['bad', 'bad'], ['', ''], [null, null]]) {
    const result = normalizeUsageLogFilters({ dateRange });
    assert.ok(Number.isNaN(result.startTimestamp));
    assert.ok(Number.isNaN(result.endTimestamp));
  }
});
test('channel usage end minus one stays an inclusive second, with no rounding expansion', () => {
  const result = normalizeUsageLogFilters({
    dateRange: [new Date(1793145600 * 1000), new Date((1793149200 - 1) * 1000)],
  });
  assert.equal(result.startTimestamp, 1793145600);
  assert.equal(result.endTimestamp, 1793149199);
});
test('payer filter only reaches self queries', () => {
  const applied = normalizeUsageLogFilters({
    dateRange: ['2026-11-12 00:00:00', '2026-11-12 01:00:00'],
    payer: 'enterprise',
  });
  assert.equal(buildUsageLogQuery(applied, false).payer, 'enterprise');
  assert.equal(
    Object.hasOwn(buildUsageLogQuery(applied, true), 'payer'),
    false,
  );
  const cleared = normalizeUsageLogFilters({
    dateRange: ['2026-11-12 00:00:00', '2026-11-12 01:00:00'],
  });
  assert.equal(
    Object.hasOwn(buildUsageLogQuery(cleared, false), 'payer'),
    false,
  );
});

test('user and admin group names match even with duplicate descriptions', () => {
  const names = ['Claude · 福利', 'Gemini · 福利', 'GPT · 鹈鹕王'];
  const userData = Object.fromEntries(
    names.map((name) => [name, { desc: '自测 福利', ratio: 0.1 }]),
  );
  const snapshot = JSON.stringify(userData);
  const userOptions = normalizeUsageLogGroupOptions(userData);
  const adminOptions = normalizeUsageLogGroupOptions(names);
  assert.deepEqual(
    userOptions.map(({ label, value }) => ({ label, value })),
    adminOptions,
  );
  assert.equal(JSON.stringify(userData), snapshot);
  assert.equal(
    new Set(userOptions.map((option) => option.label)).size,
    names.length,
  );
  for (const option of userOptions) {
    const query = buildUsageLogQuery(
      normalizeUsageLogFilters({ group: option.value }),
      false,
    );
    assert.equal(query.group, option.label);
  }
});

test('group options tolerate empty catalogs and missing descriptions without expanding scope', () => {
  for (const data of [null, undefined, {}, []])
    assert.deepEqual(normalizeUsageLogGroupOptions(data), []);
  const result = normalizeUsageLogGroupOptions({
    auto: { desc: '自动选择' },
    仅用户可用组: null,
  });
  assert.deepEqual(
    result.map(({ label, value }) => ({ label, value })),
    [
      { label: 'auto', value: 'auto' },
      { label: '仅用户可用组', value: '仅用户可用组' },
    ],
  );
});

test('plain names use keyword search; empty input and legacy wildcards/links stay distinct', () => {
  for (const admin of [true, false]) {
    for (const [input, field, value, linked] of [
      [' SOL ', 'model_keyword', 'SOL'],
      ['%sol%', 'model_name', '%sol%'],
      ['gpt_4!', 'model_keyword', 'gpt_4!'],
      ['old-name', 'model_name', 'old-name', 'old-name'],
      ['edited', 'model_keyword', 'edited', 'old-name'],
    ]) {
      const params = buildUsageLogQuery({ model_name: input }, admin, linked);
      assert.equal(params[field], value);
      assert.equal(
        Object.hasOwn(
          params,
          field === 'model_name' ? 'model_keyword' : 'model_name',
        ),
        false,
      );
    }
    const cleared = buildUsageLogQuery(
      { model_name: '  ', group: 'vip' },
      admin,
    );
    assert.equal(cleared.group, 'vip');
    assert.equal('model_name' in cleared || 'model_keyword' in cleared, false);
  }
});

test('a submission shares the first real page lookup and pins it for stats, export and later pages', async () => {
  const calls = [];
  let finish;
  const first = new Promise((resolve) => {
    finish = resolve;
  });
  const session = createUsageLogQuerySession(
    { model_name: 'sol' },
    true,
    async (params, page, size) => {
      calls.push([params, page, size]);
      return calls.length === 1
        ? first
        : { success: true, data: { items: [] } };
    },
  );
  const page1 = session.page(1, 10),
    stats = session.parameters(),
    csv = session.parameters();
  assert.equal(calls.length, 1);
  finish({ success: true, data: { items: [], model_keyword_match: 'exact' } });
  await page1;
  assert.equal((await stats).model_keyword_match, 'exact');
  assert.equal((await csv).model_keyword_match, 'exact');
  await session.page(2, 10);
  assert.equal(calls.length, 2);
  assert.equal(calls[1][0].model_keyword_match, 'exact');
  assert.equal(calls[1][0].model_keyword, 'sol');
});

test('an old server or failed first page cannot show/export unfiltered rows; retry resolves again', async () => {
  let attempts = 0;
  const session = createUsageLogQuerySession(
    { model_name: 'terra' },
    false,
    async () => {
      attempts++;
      return attempts === 1
        ? { success: true, data: { items: [{ model_name: 'unrelated' }] } }
        : {
            success: true,
            data: { items: [], model_keyword_match: 'contains' },
          };
    },
  );
  await assert.rejects(session.page(1, 10));
  assert.equal((await session.parameters()).model_keyword_match, 'contains');
  assert.equal(attempts, 2);
  const legacy = createUsageLogQuerySession(
    { model_name: '%abc%' },
    true,
    () => {
      throw Error('no probe for legacy');
    },
  );
  assert.equal((await legacy.parameters()).model_name, '%abc%');
});

test('one admin page pins user and model filters together, even with no rows', async () => {
  for (const match of ['ids:17,26', 'contains']) {
    const calls = [];
    let finish;
    const initial = new Promise((resolve) => {
      finish = resolve;
    });
    const session = createUsageLogQuerySession(
      { username: 'A+B@example.test', model_name: 'sol' },
      true,
      async (query, page) => {
        calls.push([query, page]);
        return page === 1 ? initial : { success: true, data: { items: [] } };
      },
    );
    const first = session.page(1, 10);
    const stats = session.parameters();
    const csv = session.parameters();
    const next = session.page(2, 10);
    assert.equal(calls.length, 1);
    assert.equal(calls[0][0].user_match, undefined);
    finish({
      success: true,
      data: { items: [], user_match: match, model_keyword_match: 'exact' },
    });
    await Promise.all([first, next]);
    assert.equal(calls.length, 2);
    const params = await stats;
    assert.equal(params.user_match, match);
    assert.equal(params.model_keyword_match, 'exact');
    assert.deepEqual(calls[1][0], params);
    assert.deepEqual(await csv, params);
    const encoded = new URLSearchParams(params);
    assert.equal(encoded.get('username'), 'A+B@example.test');
    assert.equal(encoded.get('user_match'), match);
  }
});

test('missing or invalid admin user confirmation fails closed and remains retryable', async () => {
  const matches = [undefined, 'ids:', 'ids:0', 'ids:1,,2', 'ids:11'];
  const session = createUsageLogQuerySession(
    { username: 'Alice' },
    true,
    async () => ({
      success: true,
      data: { items: [], user_match: matches.shift() },
    }),
  );
  await assert.rejects(session.page(1, 10));
  for (let i = 0; i < 3; i++) await assert.rejects(session.parameters());
  assert.equal((await session.parameters()).user_match, 'ids:11');
  assert.equal(matches.length, 0);
});

test('direct user filters and self requests never depend on identity resolution', async () => {
  for (const [admin, username] of [
    [true, ' 00123 '],
    [true, ' name:123 '],
    [true, ' '],
    [false, 'someone'],
  ]) {
    const session = createUsageLogQuerySession(
      { username, user_match: 'ids:100' },
      admin,
      () => assert.fail('unexpected probe'),
    );
    const params = await session.parameters();
    assert.equal(params.username, admin ? username : undefined);
    assert.equal(Object.hasOwn(params, 'user_match'), false);
  }
});
