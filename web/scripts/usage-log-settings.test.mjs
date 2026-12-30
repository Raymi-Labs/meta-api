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

async function save(changes, { incomplete, success = true } = {}) {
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
    `
    ${fields}
    const options = Object.fromEntries(Object.entries(DEFAULT_INPUTS).map(([k,v]) => [k,String(v)]));
    options['content_log_setting.include_users'] = '42';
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
  await run(changes, incomplete, api, events, toBoolean);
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
