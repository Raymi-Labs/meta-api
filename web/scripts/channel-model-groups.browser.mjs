import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import puppeteer from 'puppeteer-core';
import { createServer, loadConfigFromFile } from 'vite';
import { stop as stopEsbuild } from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
// The production Tailwind config resolves its source globs from web/.
process.chdir(root);
const fixture = await fs.mkdtemp(path.join(root, '.channel-groups-qa-'));
let server, browser;
const pageErrors = [],
  consoleErrors = [];
try {
  await fs.writeFile(
    path.join(fixture, 'index.html'),
    '<html><head><meta name="viewport" content="width=device-width, initial-scale=1"></head><body><div id="root"></div><script type="module" src="./entry.jsx"></script></body></html>',
  );
  await fs.writeFile(
    path.join(fixture, 'entry.jsx'),
    `import React from 'react';
import { createRoot } from 'react-dom/client';
import i18n from 'i18next';
import { API } from '/src/helpers';

import { MemoryRouter } from 'react-router-dom';
import { UserContext } from '/src/context/User';
import ChannelsPage from '/src/components/table/channels';
import EditTagModal from '/src/components/table/channels/modals/EditTagModal';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';
i18n.init({ lng: 'zh', resources: { zh: { translation: {} } } });
const role = new URLSearchParams(location.search).get('role');
const own = ['channel.read_own', 'channel.manage_own', 'channel.test_own'];
const user = {
  id: 2,
  role: ['root', 'batch'].includes(role) ? 100 : 10,
  admin_permissions:
    role === 'hybrid' ? [...own, 'channel.read'] : role === 'read' ? ['channel.read_own'] : own,
};
localStorage.clear();
localStorage.setItem('user', JSON.stringify(user));
localStorage.setItem('enable-batch-delete', String(role === 'batch'));
localStorage.setItem('channel_models', JSON.stringify({ 1: ['gpt-4o'] }));
window.calls = [];
const sample = {
  id: 101,
  name: 'ExampleOwn',
  type: 1,
  group: 'default',
  models: 'gpt-4o',
  status: 1,
  tag: 'shared',
  created_by: 2,
  created_by_username: 'ops',
  base_url: 'https://example.test',
  created_time: 1,
  model_mapping: '',
  status_code_mapping: '',
  other_info: '{}',
  settings: '{}',
  setting: '{}',
  channel_info: {},
  priority: 1,
  weight: 2,
  used_quota: 0,
  balance: 0,
  response_time: 1,
};
const items = role === 'read' ? [] : [sample];
if (user.role === 100 || role === 'hybrid')
  items.push({
    ...sample,
    id: 102,
    name: 'ExampleOther',
    created_by: 3,
    created_by_username: 'other',
  });
window.posted = [];
window.saved = [];
let attempts = 0;
API.post = async (url, data) => {
  window.posted.push({ url, data });
  if (role === 'root' && window.posted.length === 1)
    return { data: { success: false, message: '指派失败，请重试' } };
  return { data: { success: true, data: { affected: data.ids.length } } };
};
API.put = async (url, data) => {
  window.saved.push({ url, data });
  return { data: { success: true, data } };
};
API.get = async (url, config) => {
  window.calls.push(url);
  const reply = (data) => ({ data: { success: true, data } });
  if (url.startsWith('/api/channel/?') || url.startsWith('/api/channel/search?'))
    return reply({ items, total: items.length, category_counts: {} });
  if (url === '/api/channel/owner_options')
    return reply([
      { id: 2, username: 'ops', assignable: true },
      { id: 3, username: 'other', assignable: true },
    ]);
  if (url === '/api/channel_concurrency/stats')
    return reply({ enabled: true, config: { default_max_concurrency: 25 }, channels: [] });
  if (url === '/api/channel/101')
    return reply({
      ...sample,
      group: 'default,legacy',
      base_url: 'https://example.test',
      auto_ban: 1,
    });
  if (url.startsWith('/api/channel/tag/models?')) return reply('gpt-4o');
  if (url === '/api/channel/models') return reply([{ id: 'gpt-4o' }]);
  if (url === '/api/group/') {
    if (!config?.params?.with_models) throw new Error('missing catalog flag');
    if (role === 'read' && attempts++ === 0) return { data: { success: false } };
    return reply({
      groups: ['default', '两家共用', '无模型组'],
      models: [
        { vendor: 'OpenAI', name: 'gpt-4o', groups: ['default', '两家共用'] },
        { vendor: 'Anthropic', name: 'claude-sonnet', groups: ['两家共用'] },
      ],
    });
  }
  if (url === '/api/models') return reply({ 1: ['gpt-4o'] });
  return reply([]);
};
createRoot(document.getElementById('root')).render(
  <MemoryRouter>
    <UserContext.Provider value={[{ user }, () => {}]}>
      {role === 'tag' ? (
        <EditTagModal visible tag="shared" handleClose={() => {}} refresh={() => {}} />
      ) : (
        <ChannelsPage />
      )}
    </UserContext.Provider>
  </MemoryRouter>,
);
`,
  );
  const { config } = await loadConfigFromFile(
    { command: 'serve', mode: 'development' },
    path.join(root, 'vite.config.js'),
  );
  server = await createServer({
    ...config,
    configFile: false,
    root,
    server: {
      host: '127.0.0.1',
      port: 0,
      open: false,
      proxy: {},
      hmr: false,
      watch: null,
    },
    plugins: config.plugins
      .flat(Infinity)
      .filter((plugin) => plugin?.name !== '@code-inspector/vite'),
  });
  await server.listen();
  browser = await puppeteer.launch({
    headless: true,
    executablePath:
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  });
  const page = await browser.newPage();
  page.setDefaultTimeout(7000);
  page.on('pageerror', (error) => pageErrors.push(error.message));
  page.on('console', (message) => {
    if (message.type() !== 'error') return;
    if (!/^Warning:/.test(message.text())) consoleErrors.push(message.text());
  });
  const url = `http://127.0.0.1:${server.httpServer.address().port}/${path.basename(fixture)}/`;

  const navigate = async (role, width = 1700) => {
    await page.setViewport({ width, height: 880 });
    await page.goto(url + '?role=' + role, {
      waitUntil: 'networkidle0',
      timeout: 45000,
    });
    if (width < 768)
      await page.evaluate(() =>
        [...document.querySelectorAll('button')]
          .find((b) => b.innerText.includes('显示操作项'))
          ?.click(),
      );
    await visible(role === 'tag' ? '编辑标签' : '模型分组');
  };
  const click = async (label, scope = 'body', selector = 'button') => {
    const button = await page.waitForFunction(
      (label, scope, selector) =>
        [...document.querySelectorAll(scope + ' ' + selector)].find(
          (el) =>
            el.offsetWidth && !el.disabled && el.innerText.trim() === label,
        ),
      {},
      label,
      scope,
      selector,
    );
    await button.evaluate((el) => el.click());
  };
  const visible = (text) =>
    page.waitForFunction((s) => document.body.innerText.includes(s), {}, text);
  const body = () => page.evaluate(() => document.body.innerText);
  const assign = async (name) => {
    await page.waitForSelector('.semi-modal .semi-select');
    assert.ok(
      await page.$eval(
        '.semi-modal-footer button:last-child',
        (b) => b.disabled,
      ),
    );
    await page.click('.semi-modal .semi-select');
    await click(name, 'body', '.semi-select-option');
    await page.waitForFunction(
      () =>
        !document.querySelector('.semi-modal-footer button:last-child')
          .disabled,
    );
    await page.click('.semi-modal-footer button:last-child');
    await page.waitForFunction(() => window.posted.length > 0);
    return page.evaluate(() => window.posted);
  };
  try {
    await navigate('own');
    await click('编辑', 'tbody tr:first-child');
    const picker = '.channel-editor-group-section';
    await page.waitForSelector(picker + ' .semi-select');
    await page.$eval(picker, (el) =>
      el.scrollIntoView({ block: 'center', behavior: 'instant' }),
    );
    await page.click(picker + ' .semi-select');
    await click('Anthropic · 1', 'body', '.semi-select-option');
    await page.waitForFunction(() =>
      document
        .querySelector('.channel-editor-group-section')
        .innerText.includes('legacy'),
    );
    await page.$eval(picker, (el) =>
      el.scrollIntoView({ block: 'center', behavior: 'instant' }),
    );
    await page.click(picker + ' .semi-select-multiple');
    await click('两家共用', 'body', '.semi-select-option');
    await page.keyboard.press('Escape');
    await click('提交', '.channel-editor-footer');
    await page.waitForFunction(() => window.saved.length > 0);
    const saved = await page.evaluate(() => window.saved[0].data);
    assert.deepEqual(saved.groups, ['default', 'legacy', '两家共用']);
    assert.equal(saved.group, 'default,legacy,两家共用');
    assert.equal(saved.group_touched, true);

    await navigate('tag');
    const tagPicker = '.channel-editor-group-picker .semi-select-multiple';
    await page.evaluate(() =>
      [...document.querySelectorAll('summary')]
        .find((el) => el.innerText.includes('分组设置'))
        .click(),
    );
    await page.waitForSelector(tagPicker, { visible: true });
    await page.$eval(tagPicker, (el) =>
      el.scrollIntoView({ block: 'center', behavior: 'instant' }),
    );
    await page.click(tagPicker);
    await click('无模型组', 'body', '.semi-select-option');
    await page.keyboard.press('Escape');
    await click('保存', '.channel-editor-footer');
    await page.waitForFunction(() => window.saved.length > 0);
    const tag = await page.evaluate(() => window.saved[0]);
    assert.equal(tag.url, '/api/channel/tag');
    assert.equal(tag.data.groups, '无模型组');

    await navigate('read', 390);
    assert.doesNotMatch(await body(), /ExampleOwn|批量指派归属人|添加渠道/);
    await click('模型分组');
    await click('重试', '.semi-modal');
    await visible('claude-sonnet');
    assert.ok(
      await page.$eval(
        '.semi-modal',
        (el) => el.getBoundingClientRect().width <= innerWidth,
      ),
    );
    await page.type(
      '.semi-modal input[placeholder="搜索厂商、模型或分组"]',
      'claude',
    );
    await page.waitForFunction(
      () => !document.querySelector('.semi-modal').innerText.includes('gpt-4o'),
    );
    await click('两家共用', '.semi-modal');
    await page.waitForFunction(() =>
      window.calls.some(
        (url) =>
          url.includes('/api/channel/search?') &&
          new URL(url, location.href).searchParams.get('group') === '两家共用',
      ),
    );
    assert.doesNotMatch(await body(), /ExampleOwn/);

    await navigate('hybrid');
    assert.match(await body(), /ExampleOther/);
    assert.doesNotMatch(await body(), /指派/);
    await navigate('root');
    await click('指派', 'tbody tr:first-child');
    await visible('#101 · ExampleOwn');
    assert.deepEqual(await assign('other'), [
      { url: '/api/channel/batch/owner', data: { ids: [101], owner_id: 3 } },
    ]);

    await visible('指派失败，请重试');
    await page.click('.semi-modal-footer button:last-child');
    await page.waitForFunction(
      () =>
        window.posted.length === 2 && !document.querySelector('.semi-modal'),
    );
    const attempts = await page.evaluate(() => window.posted);
    assert.deepEqual(attempts[1], attempts[0]);

    await navigate('batch');
    await page.click('thead .semi-checkbox');
    await page.waitForFunction(() =>
      [...document.querySelectorAll('button')].some(
        (b) => b.innerText.includes('批量指派') && !b.disabled,
      ),
    );
    await click('指派', 'tbody tr:first-child');
    assert.deepEqual((await assign('other'))[0].data.ids, [101]);

    await navigate('batch');
    await page.click('thead .semi-checkbox');
    await click('批量指派归属人');
    await visible('已选择 2 个渠道');
    const [batch] = await assign('未指派（仅全站管理员可见）');
    assert.deepEqual(batch.data.ids.sort(), [101, 102]);
    assert.equal(batch.data.owner_id, 0);

    assert.deepEqual(pageErrors, []);
    // showError logs the simulated assignment failure once.
    assert.deepEqual(consoleErrors, ['指派失败，请重试']);
    console.log(
      'PASS channel catalog, mobile, retry, group filters, cross-vendor edits, tag updates, single and batch ownership',
    );
  } catch (error) {
    console.error(
      (await body()).slice(-800),
      pageErrors.slice(0, 2),
      consoleErrors.slice(0, 2),
    );
    throw error;
  }
} finally {
  await browser?.close();
  await server?.close();
  stopEsbuild();
  await fs.rm(fixture, { recursive: true, force: true });
}
