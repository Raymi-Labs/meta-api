import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { toBoolean } from '../src/helpers/boolean.js';

const source = readFileSync(
  new URL(
    '../src/pages/Setting/Operation/SettingsContentLog.jsx',
    import.meta.url,
  ),
  'utf8',
);
const fields = source.slice(
  source.indexOf('const DEFAULT_INPUTS ='),
  source.indexOf('function storageModeLabel'),
);
const submit = source.slice(
  source.indexOf('  const settingsReady ='),
  source.indexOf('  const onCleanHistory ='),
);

async function save(changes, { incomplete, success = true, stored = {} } = {}) {
  const events = [];
  const api = {
    async put(path, body) {
      events.push({ path, body });
      return { data: { success, message: 'invalid' } };
    },
  };
  const run = new Function(
    'changes',
    'incomplete',
    'API',
    'events',
    'toBoolean',
    'stored',
    `
    ${fields}
    const options = Object.fromEntries(Object.entries(DEFAULT_INPUTS).map(([k,v]) => [k,String(v)]));
    options['content_log_setting.include_users'] = '42';
    Object.assign(options, stored);
    if (incomplete) delete options['content_log_setting.include_users'];
    const props = { options, refresh: () => events.push('refresh') };
    const savedInputs = parseOptions(options);
    const inputs = {...savedInputs, ...changes};
    const compareObjects = (a,b) => Object.keys(a).filter(k=>a[k]!==b[k]);
    const loading = false, setLoading = () => {}, t = s => s;
    const showError = () => events.push('error'), showSuccess = () => events.push('saved');
    const showWarning = () => events.push('unchanged'), refreshStatus = () => events.push('status');
    ${submit}
    return onSubmit();
    `,
  );
  await run(changes, incomplete, api, events, toBoolean, stored);
  return events;
}

test('enable and allowlist are submitted together with all unchanged fields', async () => {
  const events = await save({ 'content_log_setting.enabled': true });
  assert.equal(events[0].path, '/api/option/');
  assert.equal(events[0].body.key, 'content_log_setting.bundle');
  const bundle = JSON.parse(events[0].body.value);
  assert.equal(Object.keys(bundle).length, 14);
  assert.equal(bundle['content_log_setting.enabled'], 'true');
  assert.equal(bundle['content_log_setting.include_users'], '42');
  assert.equal(bundle['content_log_setting.record_only_success'], 'true');
  assert.deepEqual(events.slice(1), ['saved', 'refresh', 'status']);
});

test('character limits can be disabled independently and survive a reload', async () => {
  const req = 'content_log_setting.max_request_chars';
  const res = 'content_log_setting.max_response_chars';
  const first = await save({ [req]: 0, [res]: 65536 });
  const stored = JSON.parse(first[0].body.value);
  assert.equal(stored[req], '0');
  assert.equal(stored[res], '65536');
  const next = await save({ [res]: '0' }, { stored });
  const both = JSON.parse(next[0].body.value);
  assert.equal(both[req], '0');
  assert.equal(both[res], '0');
  assert.deepEqual(await save({ [req]: 0, [res]: 0 }, { stored: both }), [
    'unchanged',
  ]);
  for (const key of [req, res]) {
    for (const invalid of ['', null, ' ', -1, 1, 1023, 1024.5, 262145]) {
      assert.deepEqual(await save({ [key]: invalid }), ['error']);
    }
  }
});

test('incomplete settings, blank numbers and rejected allowlists never enable separately', async () => {
  const enable = { 'content_log_setting.enabled': true };
  assert.deepEqual(await save(enable, { incomplete: true }), []);
  assert.deepEqual(
    await save({
      ...enable,
      'content_log_setting.max_records_per_user_per_day': '',
    }),
    ['error'],
  );
  const events = await save(
    { ...enable, 'content_log_setting.include_users': 'x'.repeat(4097) },
    { success: false },
  );
  assert.equal(events[0].body.key, 'content_log_setting.bundle');
  assert.deepEqual(events.slice(1), ['error']);
});
