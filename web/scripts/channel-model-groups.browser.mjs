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
  role: ['root', 'batch', 'paged', 'tagged', 'tags'].includes(role) ? 100 : 10,
  admin_permissions:
    role === 'multi'
      ? [...own, 'channel.read', 'channel.test']
      : role === 'hybrid'
        ? [...own, 'channel.read']
        : role === 'read'
          ? ['channel.read_own']
          : own,
};
localStorage.clear();
localStorage.setItem('user', JSON.stringify(user));
localStorage.setItem('enable-batch-delete', String(['batch', 'hybrid', 'tagged'].includes(role)));
localStorage.setItem('enable-tag-mode', String(role === 'tagged' || role === 'tags'));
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
if (user.role === 100 || role === 'hybrid' || role === 'multi')
  items.push({
    ...sample,
    id: 102,
    name: 'ExampleOther',
    created_by: 3,
    created_by_username: 'other',
  });
if (role === 'tags') items[1].tag = 'second-tag';
if (role === 'multi') items[0].models = 'gpt-4o,model2,model3,model4,model5,model6';
window.posted = [];
window.releaseTests = [];
window.testSignals = [];
window.getTests = () => window.calls.filter((u) => u.startsWith('/api/channel/test/'));
window.saved = [];
let attempts = 0;
API.post = async (url, data) => {
  window.posted.push({ url, data });
  if (url.startsWith('/api/channel/batch/models/')) {
    const reply = (data) => ({data:{success:true,data}});
    if(url.endsWith('/preview')) return reply(items.filter(ch=>data.ids.includes(ch.id)).map(ch=>({
      id:ch.id,name:'演示渠道 '+ch.id,version:String(ch.id),protected:1,
      status: data.mode==='smart' && ch.id===102?'failed':'',
      candidates: data.mode==='smart' && ch.id===102 ? [] : [{model:'chat-lite',success:0},{model:'chat-lite-2026',success:2},{model:'image-pro',success:null},
        ...(data.mode==='manual'?Array.from({length:21},(_,i)=>({model:'extra-'+i,success:1})):[])],
    })));
    if(url.endsWith('/review')) return reply({lost:[{model:'chat-lite',group:'default'}],used:0,unknown:false,expires:3456789012,review_id:'proof',confirmation:'reviewed'});
    if(url.endsWith('/apply'))return reply({id:1});
    if(url.endsWith('/undo'))return reply(null);
    throw Error('unrecognized cleanup request');
  }
  if (url === '/api/channel/') {
    window.boundGroups = data.channel.groups;
    return { data: { success: true } };
  }
  if (role === 'root' && window.posted.length === 1)
    return { data: { success: false, message: '指派失败，请重试' } };
  return { data: { success: true, data: { affected: data.ids.length } } };
};
API.put = async (url, data) => {
  window.saved.push({ url, data });
  if (window.holdSave) await new Promise((resolve) => (window.releaseSave = resolve));
  if (window.failQuota && url === '/api/channel/tag/quota_policy')
    return { data: { success: false, message: '配额未通过校验' } };
  if (window.failSave) return { data: { success: false, message: '测试标签写入失败' } };
  return { data: { success: true, data } };
};
API.get = async (url, config) => {
  window.calls.push(url);
  const reply = (data) => ({ data: { success: true, data } });
  if (url.startsWith('/api/channel/?') || url.startsWith('/api/channel/search?')) {
    if (!config?.disableDuplicate) throw new Error('cannot share reads across permissions');
    if (window.failList) return { data: { success: false, message: '渠道查询失败' } };
    const query = new URL(url, location.href).searchParams;
    if (query.get('created_by') === '3') return reply({ items: [items[1]], total: 1 });
    if (window.holdNext) {
      window.holdNext = false;
      await new Promise((resolve) => {
        window.releaseList = resolve;
      });
      return reply({ items: [{ ...sample, name: 'LateResult' }], total: 1 });
    }
    if (role === 'paged' && query.get('created_by') === '2') {
      const lastPage = query.get('p') === '2';
      const transferred = window.posted.length > 0;
      return reply({
        items: lastPage ? (transferred ? [] : [{ ...sample, id: 201, name: 'LastPage' }]) : [sample],
        total: transferred ? 10 : 11,
      });
    }
    return reply({ items, total: items.length, category_counts: {} });
  }
  if(url === '/api/channel/batch/models/history') return reply([{id:1,created_at:1798000000,targets:[{id:101,name:'ExampleOwn',models:['chat-lite']}]}]);
  if (url === '/api/channel/usage') {
    window.usageQuery = config.params;
    return reply({
      items,
      total: 1,
      as_of: 1700000000,
      usage_summary: { total_quota: 0, total_requests: 0 },
    });
  }
  if (url === '/api/channel/owner_options')
    return reply([
      { id: 2, username: 'ops', assignable: true },
      { id: 3, username: 'other', assignable: true },
    ]);
  if (url === '/api/channel_concurrency/stats')
    return reply({ enabled: true, config: { default_max_concurrency: 25 }, channels: [] });
  if (url.startsWith('/api/channel/tag/channels?')) {
    const tag = new URL(url, location.href).searchParams.get('tag');
    if (window.delayTag && tag === 'shared')
      await new Promise((resolve) => (window.releaseTag = resolve));
    return reply(items.filter((ch) => ch.tag === tag));
  }
  if (window.holdTests && url.startsWith('/api/channel/test/')) {
    window.testSignals.push(config.signal);
    await new Promise((resolve) => window.releaseTests.push(resolve));

    return { data: { success: true, time: 1.0 } };
  }
  if (url.startsWith('/api/channel/test/101?')) {
    await new Promise((resolve) => {
      window.finishTest = resolve;
    });
    return { data: { success: true, time: 1 } };
  }
  if (url === '/api/channel/102') return reply({ ...items[1], group: '两家共用', auto_ban: 1 });
  if (url === '/api/channel/101') {
    if (window.delayDetails)
      await new Promise((resolve) => {
        window.showOldDetails = resolve;
      });
    return reply({
      ...sample,
      group: 'default,legacy',
      base_url: 'https://example.test',
      auto_ban: 1,
    });
  }
  if (url.startsWith('/api/channel/tag/quota_policy?'))
    return reply({ can_manage: true, found: false });
  if (url.startsWith('/api/channel/tag/models?')) return reply('gpt-4o');
  if (url === '/api/channel/models') return reply([{ id: 'gpt-4o' }]);
  if (url === '/api/group/') {
    if (!config?.params?.with_models) throw new Error('missing catalog flag');
    if (window.failNextCatalog || (role === 'read' && attempts++ === 0)) {
      window.failNextCatalog = false;
      return { data: { success: false } };
    }
    if (window.holdCatalog) {
      window.holdCatalog = false;
      await new Promise((resolve) => (window.releaseCatalog = resolve));
      return reply({groups:['Claude · 过期'],empty_groups:['Claude · 过期'],models:[]});
    }
    if (window.restricted)
      return reply({
        groups: ['default'],
        models: [{ vendor: 'OpenAI', name: 'gpt-4o', groups: ['default'] }],
      });
    return reply({
      groups: [
        'default',
        '两家共用',
        '无模型组',
        ...(window.extraGroups || []),
      ],
      empty_groups: ['无模型组', ...(window.extraGroups || [])].filter(g=>!window.boundGroups?.includes(g)),
      models: [
        { vendor: 'OpenAI', name: 'gpt-4o', groups: ['default', '两家共用', ...(window.boundGroups || [])] },
        { vendor: 'Anthropic', name: 'claude-sonnet', groups: ['两家共用'] },
      ],
    });
  }
  if (url === '/api/models') return reply({ 1: ['gpt-4o'] });
  return reply([]);
};
const root = createRoot(document.getElementById('root'));
const render = (user) =>
  root.render(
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
render(user);
window.restrict = () => {
  window.restricted = true;
  items.length = 1;
  render({ ...user, admin_permissions: own });
};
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
    const settle = () =>
      page.evaluate(
        () =>
          new Promise((resolve) =>
            requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
          ),
      );
    const cancel = async (label = '取消') => {
      await click(label, '.semi-modal-footer');
      await page.waitForSelector('.semi-modal', { hidden: true });
    };
    const picker = '.channel-editor-group-picker';
    // The create and edit sheets slide in from opposite edges. Wait until
    // the select can actually receive the click on either side.
    const openPicker = async (select = '.semi-select') => {
      const target = picker + ' ' + select;
      await page.waitForSelector(target, { visible: true });
      await page.$eval(target, (el) =>
        el.scrollIntoView({ block: 'center', behavior: 'instant' }),
      );
      await settle();
      await page.waitForFunction(
        (selector) => {
          const el = document.querySelector(selector);
          const sheet = el?.closest('.semi-sidesheet-inner');
          if (
            !sheet ||
            sheet.getAnimations().some((a) => a.playState === 'running')
          )
            return false;
          const { left, right, top, bottom } = el.getBoundingClientRect();
          return (
            left >= 0 &&
            right <= innerWidth &&
            el.contains(
              document.elementFromPoint((left + right) / 2, (top + bottom) / 2),
            )
          );
        },
        {},
        target,
      );
      await page.click(target);
    };
    const searchGroup = async (query, name) => {
      await page.waitForFunction(
        (name) =>
          document.activeElement?.matches('.semi-select input') &&
          [...document.querySelectorAll('.semi-select-option')].some(
            (el) => el.offsetWidth && el.textContent.trim() === name,
          ),
        {},
        name,
      );
      await settle();
      await page.keyboard.type(query);
      const match = await page.waitForFunction(
        (query, name) => {
          if (document.activeElement.value !== query) return false;
          const choices = [
            ...document.querySelectorAll('.semi-select-option'),
          ].filter((el) => el.offsetWidth);
          return (
            choices.length === 1 &&
            choices[0].textContent.trim() === name &&
            choices[0]
          );
        },
        {},
        query,
        name,
      );
      await match.evaluate((el) => el.click());
    };
    const selectAwsb = async () => {
      await openPicker();
      await click('Anthropic · 2', 'body', '.semi-select-option');
      await openPicker('.semi-select-multiple');
      await searchGroup('claude·awsb', 'Claude · awsb');
      await page.keyboard.press('Escape');
      await page.waitForFunction(() =>
        document
          .querySelector('.channel-editor-group-picker')
          .innerText.includes('Claude · awsb'),
      );
    };
    // Removal is a separate workflow from whole-channel deletion and apply_all.
    await navigate('batch');
    await page.click('thead .semi-checkbox');
    await click('批量移除模型');
    await visible('精确勾选');
    await page.waitForSelector('.cmc-model');
    await page.type('.cmc input[placeholder="搜索渠道或模型"]', 'chat-lite');
    await visible('全选筛选结果 (4)');
    await page.click('.cmc-channel .semi-checkbox');
    await visible('已选 2 / 500');
    await click('清空', '.cmc');
    await click('刷新', '.cmc');
    await visible('全选筛选结果 (48)');
    await page.click('.cmc-bar .semi-checkbox');
    await visible('已选 48 / 500');
    await page.click('.cmc .semi-page-next');
    await page.waitForFunction(
      () => document.querySelectorAll('.cmc-model').length === 8,
    );
    await click('清空', '.cmc');
    await page.type('.cmc textarea', 'chat-lite,missing');
    await click('精确勾选', '.cmc');
    await visible('已选 2 / 500');
    await visible('未匹配');
    await click('预览影响', '.cmc');
    await visible('最后一条启用线路');
    assert.equal(
      await page.$eval('.cmc-actions button:last-child', (el) => el.disabled),
      true,
    );
    await click('上一步', '.cmc');
    await click('智能清理', '.cmc', '[role=tab]');
    await visible('已跳过');
    await visible('已选 0 / 500');
    await click('仅选近7天零成功', '.cmc');
    await visible('已选 1 / 500');
    assert.ok(
      await page.$eval(
        '.cmc-modal .semi-modal-content',
        (el) => el.clientHeight < innerHeight - 20,
      ),
    );
    if (process.env.CLEANUP_QA_DIR) {
      await page.evaluate(() =>
        Promise.all(
          document
            .getAnimations()
            .filter((a) => a.effect?.getTiming().iterations !== Infinity)
            .map((a) => a.finished.catch(() => {})),
        ),
      );
      await (
        await page.$('.cmc-modal .semi-modal-content')
      ).screenshot({
        path: path.join(process.env.CLEANUP_QA_DIR, 'cleanup-smart.png'),
      });
    }
    await page.setViewport({ width: 390, height: 844 });
    await settle();
    assert.ok(
      await page.$eval('.cmc', (el) => el.scrollWidth <= el.clientWidth + 2),
    );
    await click('预览影响', '.cmc');
    await visible('最后一条启用线路');
    assert.equal(
      await page.evaluate(
        () => window.posted.filter((r) => r.url.endsWith('/apply')).length,
      ),
      0,
    );
    if (process.env.CLEANUP_QA_DIR) {
      await settle();
      await (
        await page.$('.cmc-modal .semi-modal-content')
      ).screenshot({
        path: path.join(process.env.CLEANUP_QA_DIR, 'cleanup-confirm.png'),
      });
    }
    await page.click('.cmc .semi-checkbox');
    await click('确认移除 1', '.cmc');
    await page.waitForSelector('.cmc', { hidden: true });
    const updates = await page.evaluate(() => window.posted);
    assert.deepEqual(
      updates.map((r) => r.url.split('/').pop()),
      ['preview', 'preview', 'review', 'preview', 'review', 'apply'],
    );
    assert.deepEqual(
      updates[2].data.targets.map((t) => t.models),
      [['chat-lite'], ['chat-lite']],
    );
    assert.deepEqual(updates.at(-1).data.targets, [
      { id: 101, version: '101', models: ['chat-lite'] },
    ]);
    await navigate('batch');
    await page.click('thead .semi-checkbox');
    await click('批量移除模型');
    await visible('精确勾选');
    await click('操作记录', '.cmc', '[role=tab]');
    await click('撤销', '.cmc');
    await visible('恢复本批模型绑定');
    await click('确认撤销 1', '.cmc');
    await page.waitForSelector('.cmc', { hidden: true });
    assert.deepEqual(await page.evaluate(() => window.posted.at(-1)), {
      url: '/api/channel/batch/models/undo',
      data: { id: 1 },
    });
    console.log(
      'PASS selected model removal, manual, smart, risk confirmation, mobile and undo',
    );
    // Return A's channels after B has opened, even though A was cancelled.
    await navigate('tags');
    await page.evaluate(() => (window.delayTag = true));
    await click('测试', 'tbody tr:first-child');
    await page.waitForFunction(() => window.releaseTag);
    await cancel();
    await click('测试', 'tbody tr:nth-child(2)');
    await click('指定渠道', '.semi-modal', '.semi-radio');
    await visible('ExampleOther');
    await page.evaluate(() => window.releaseTag());
    await settle();
    const activeTag = await page.$eval('.semi-modal', (el) => el.innerText);
    assert.match(activeTag, /second-tag/);
    assert.match(activeTag, /ExampleOther/);
    assert.doesNotMatch(activeTag, /ExampleOwn/);

    await navigate('tagged');
    await page.evaluate(() => (window.holdTests = true));
    await click('测试', 'tbody tr:first-child');
    await click('开始测试', '.semi-modal-footer');
    await page.waitForFunction(() => window.releaseTests.length === 1);
    await cancel();
    await page.evaluate(() => window.releaseTests[0]());
    await settle();
    assert.deepEqual(await page.evaluate(() => window.getTests()), [
      '/api/channel/test/101?model=',
    ]);

    // Stop A after the first 5 models. Start B with a model of the same name.
    const openBatch = async (n, count) => {
      await page.click(
        'tbody tr:nth-child(' +
          n +
          ') [aria-label="测试单个渠道操作项目组"] button:last-child',
      );
      await click('批量测试' + count + '个模型', '.semi-modal-footer');
    };
    await navigate('multi');
    await page.evaluate(() => (window.holdTests = true));
    await openBatch(1, 6);
    await page.waitForFunction(() => window.releaseTests.length === 5);
    await cancel('停止测试');
    await openBatch(2, 1);
    await page.waitForFunction(() => window.releaseTests.length === 6);
    await page.evaluate(() =>
      window.releaseTests.slice(0, 5).forEach((r) => r()),
    );
    await settle();
    assert.deepEqual(
      await page.evaluate(() => window.testSignals.map((s) => s.aborted)),
      [true, true, true, true, true, false],
    );
    assert.match(
      await page.$eval('.semi-modal tbody', (el) => el.innerText),
      /测试中/,
    );
    await page.evaluate(() => window.releaseTests[5]());
    await visible('批量检查完成');
    assert.match(
      await page.$eval('.semi-modal tbody', (el) => el.innerText),
      /成功/,
    );
    assert.equal(await page.evaluate(() => window.getTests().length), 6);
    await cancel();
    await openBatch(1, 6);
    await page.waitForFunction(() => window.releaseTests.length === 11);
    await page.evaluate(() => window.restrict());
    await page.waitForFunction(() =>
      window.testSignals.every((s) => s.aborted),
    );
    await page.evaluate(() => window.releaseTests.slice(6).forEach((r) => r()));
    await settle();
    assert.equal(await page.evaluate(() => window.getTests().length), 11);

    await navigate('tagged', 390);
    await click('展开');
    await visible('ExampleOther');
    await click('选择渠道 #101', 'body', '.semi-checkbox');
    await click('选择渠道 #102', 'body', '.semi-checkbox');
    await click('批量指派归属人');
    await visible('已选择 2 个渠道');
    assert.ok(
      await page.$eval(
        '.semi-modal',
        (el) => el.getBoundingClientRect().width <= innerWidth,
      ),
    );
    assert.deepEqual((await assign('other'))[0].data.ids.sort(), [101, 102]);
    await navigate('hybrid', 390);
    await visible('ExampleOther');
    const mobileOptions = await page.evaluate(() =>
      [...document.querySelectorAll('.semi-checkbox')]
        .filter((el) => el.innerText.includes('选择渠道 #'))
        .map((el) => [el.innerText.trim(), el.querySelector('input').disabled]),
    );
    assert.deepEqual(mobileOptions, [
      ['选择渠道 #101', false],
      ['选择渠道 #102', true],
    ]);

    await navigate('batch');
    await page.evaluate(() => {
      window.delayDetails = true;
    });
    await click('编辑', 'tbody tr:first-child');
    await page.waitForFunction(() => window.showOldDetails);
    await click('取消', '.channel-editor-footer');
    await page.waitForSelector('.channel-editor-footer', { hidden: true });
    await click('编辑', 'tbody tr:nth-child(2)');
    await page.waitForFunction(
      () => document.getElementById('name')?.value === 'ExampleOther',
    );
    await page.evaluate(() => window.showOldDetails());
    await page.evaluate(
      () =>
        new Promise((resolve) =>
          requestAnimationFrame(() => requestAnimationFrame(resolve)),
        ),
    );
    const editedName = await page.$eval('#name', (input) => input.value);
    const editorGroups = await page.$eval(
      '.channel-editor-group-picker',
      (el) => el.innerText,
    );
    assert.equal(editedName, 'ExampleOther');
    assert.ok(
      editorGroups.includes('两家共用') && !editorGroups.includes('legacy'),
    );

    await navigate('batch');
    await click('测试', 'tbody tr:first-child');
    await page.waitForFunction(() => window.finishTest);
    await page.evaluate(() =>
      [...document.querySelectorAll('.semi-select')]
        .find((s) => s.innerText.includes('全部归属人'))
        .click(),
    );
    await click('other', 'body', '.semi-select-option');
    await page.waitForFunction(
      () => !document.querySelector('tbody').innerText.includes('ExampleOwn'),
    );
    await page.evaluate(() => window.finishTest());
    await page.waitForFunction(() =>
      document.body.innerText.includes('测试成功'),
    );
    assert.doesNotMatch(
      await page.$eval('tbody', (el) => el.innerText),
      /ExampleOwn/,
    );

    await navigate('own');
    await click('编辑', 'tbody tr:first-child');
    await openPicker();
    await click('Anthropic · 1', 'body', '.semi-select-option');
    await page.waitForFunction(() =>
      document
        .querySelector('.channel-editor-group-section')
        .innerText.includes('legacy'),
    );
    await openPicker('.semi-select-multiple');
    await click('两家共用', 'body', '.semi-select-option');
    await page.keyboard.press('Escape');
    await page.evaluate(() => {
      window.holdSave = true;
      const button = [
        ...document.querySelectorAll('.channel-editor-footer button'),
      ].find((b) => b.innerText === '提交');
      button.click();
      button.click();
    });
    await page.waitForFunction(() => window.releaseSave);
    await settle();
    assert.equal(await page.evaluate(() => window.saved.length), 1);
    assert.ok(
      await page.$eval('.channel-editor-footer-actions', (el) =>
        [...el.querySelectorAll('button')].every((b) => b.disabled),
      ),
    );
    await page.evaluate(() => window.releaseSave());
    await page.waitForSelector('.channel-editor-footer', { hidden: true });
    const saved = await page.evaluate(() => window.saved[0].data);
    assert.deepEqual(saved.groups, ['default', 'legacy', '两家共用']);
    assert.equal(saved.group, 'default,legacy,两家共用');
    assert.equal(saved.group_touched, true);

    // Adding an empty group in another session: opening the add-channel editor
    // refreshes the shared catalog automatically and categorizes empty groups
    // by vendor alias while Model Groups stays strictly model-backed.
    await navigate('own');
    await page.evaluate(() => {
      window.holdCatalog = true;
    });
    await click('添加渠道');
    await page.waitForFunction(() => window.releaseCatalog);
    await click('取消', '.channel-editor-footer');
    await page.waitForSelector('.channel-editor-footer', { hidden: true });
    await page.evaluate(() => {
      window.extraGroups = ['Claude · awsb', 'Gemini · 测试1'];
    });
    await click('添加渠道');
    await page.waitForFunction(
      () => window.calls.filter((u) => u === '/api/group/').length === 3,
    );
    await page.evaluate(() => window.releaseCatalog());
    await settle();
    await selectAwsb();
    await openPicker();
    await click('Google · 1', 'body', '.semi-select-option');
    await openPicker('.semi-select-multiple');
    await click('Gemini · 测试1', 'body', '.semi-select-option');
    await page.keyboard.press('Escape');
    await click('取消', '.channel-editor-footer');
    await page.waitForSelector('.channel-editor-footer', { hidden: true });
    // Model Groups modal must remain strictly model-backed (no empty groups).
    await click('模型分组');
    await visible('claude-sonnet');
    const modelGroupsModalText = await page.$eval(
      '.semi-modal',
      (el) => el.innerText,
    );
    assert.doesNotMatch(modelGroupsModalText, /Claude · awsb|Gemini · 测试1/);
    await page.click('.semi-modal .semi-select');
    await click('Anthropic · 1', 'body', '.semi-select-option');
    await page.click('.semi-modal-close');
    await page.waitForSelector('.semi-modal', { hidden: true });

    // Search in the list must preserve the exact server-side group key.
    const openFilter = (text) =>
      page.evaluate(
        (text) =>
          [...document.querySelectorAll('.semi-select')]
            .find((el) => el.innerText.includes(text))
            .click(),
        text,
      );
    await openFilter('全部厂商');
    await click('Anthropic · 2', 'body', '.semi-select-option');
    await openFilter('全部分组');
    await searchGroup('CLAUDE・awsb', 'Claude · awsb');
    await page.waitForFunction(() =>
      window.calls.some(
        (u) =>
          u.startsWith('/api/channel/search?') &&
          new URL(u, location.href).searchParams.get('group') ===
            'Claude · awsb',
      ),
    );

    // A real submit remaps this misleading prefix to the first model's vendor.
    await click('添加渠道');
    await page.waitForSelector('#name');
    await page.type('#name', 'New channel');
    await page.type('#key', 'fixture');
    await click('填入相关模型');
    await selectAwsb();
    await click('提交', '.channel-editor-footer');
    await page.waitForSelector('.channel-editor-footer', { hidden: true });
    const channel = await page.evaluate(() => window.posted[0].data.channel);
    assert.equal(channel.group, 'Claude · awsb');
    assert.deepEqual(channel.groups, ['Claude · awsb']);
    assert.equal(channel.models, 'gpt-4o');
    await page.waitForFunction(() => {
      const selections = [
        ...document.querySelectorAll('.semi-select-single'),
      ].map((el) => el.innerText);
      return (
        selections.some((s) => s.includes('OpenAI · 3')) &&
        selections.some((s) => s.includes('Claude · awsb'))
      );
    });
    await click('模型分组');
    await visible('claude-sonnet');
    await page.type(
      '.semi-modal input[placeholder="搜索厂商、模型或分组"]',
      'claude·awsb',
    );
    await page.waitForFunction(() => {
      const text = document.querySelector('.semi-modal').innerText;
      return (
        text.includes('OpenAI') &&
        text.includes('gpt-4o') &&
        text.includes('Claude · awsb') &&
        !text.includes('claude-sonnet')
      );
    });
    await page.click('.semi-modal-close');
    await page.waitForSelector('.semi-modal', { hidden: true });

    // A failed refresh keeps saved and legacy groups through retry.
    await page.evaluate(() => {
      window.failNextCatalog = true;
    });
    await click('编辑', 'tbody tr:first-child');
    await visible('加载失败，请重试');
    await visible('legacy');
    const onError = await page.$eval(picker, (el) => el.innerText);
    assert.match(onError, /default/);
    assert.match(onError, /legacy/);
    await click('加载失败，请重试', picker);
    await openPicker();
    await click('OpenAI · 3', 'body', '.semi-select-option');
    await openPicker('.semi-select-multiple');
    await searchGroup('claude·awsb', 'Claude · awsb');
    await page.keyboard.press('Escape');
    await click('提交', '.channel-editor-footer');
    await page.waitForSelector('.channel-editor-footer', { hidden: true });
    assert.deepEqual(await page.evaluate(() => window.saved[0].data.groups), [
      'default',
      'legacy',
      'Claude · awsb',
    ]);

    // Tag editor also reloads the shared catalog when opened.
    await navigate('tags');
    await page.evaluate(() => {
      window.extraGroups = ['Claude · awsb'];
    });
    await click('编辑', 'tbody tr:first-child');
    await page.waitForFunction(
      () => window.calls.filter((u) => u === '/api/group/').length === 2,
    );
    await page.evaluate(() =>
      [...document.querySelectorAll('summary')]
        .find((el) => el.innerText.includes('分组设置'))
        .click(),
    );
    await selectAwsb();
    await click('保存', '.channel-editor-footer');
    await page.waitForSelector('.channel-editor-footer', { hidden: true });
    const tagEdit = await page.evaluate(() => window.saved[0].data);
    assert.equal(tagEdit.groups, 'Claude · awsb');
    assert.ok(!('models' in tagEdit));

    await navigate('tag');
    await click('保存', '.channel-editor-footer');
    await visible('没有需要保存的更改');
    assert.deepEqual(await page.evaluate(() => window.saved), []);
    await page.type(
      'input[placeholder="请输入新标签，留空则解散标签"]',
      '-updated',
    );
    await page.evaluate(() => (window.failSave = true));
    await click('保存', '.channel-editor-footer');
    await visible('测试标签写入失败');
    await page.evaluate(() => (window.failSave = false));
    await click('保存', '.channel-editor-footer');
    await visible('保存成功');
    const retryWrites = await page.evaluate(() => window.saved);
    assert.equal(retryWrites.length, 2);
    assert.equal(retryWrites[0].data.new_tag, 'shared-updated');
    assert.deepEqual(retryWrites[0], retryWrites[1]);

    const setQuota = async () => {
      await page.evaluate(() => {
        const section = [...document.querySelectorAll('details')].find((d) =>
          d
            .querySelector('summary')
            ?.innerText.includes('周期配额（标签共享池）'),
        );
        section.querySelector('summary').click();
        section.querySelector('input[role="switch"]').click();
      });
      await page.waitForSelector('input[placeholder="每次成功请求计 1 次"]', {
        visible: true,
      });
    };
    await navigate('tag');
    await setQuota();
    await click('保存', '.channel-editor-footer');
    await visible('保存成功');
    assert.deepEqual(
      await page.evaluate(() => window.saved.map((w) => w.url)),
      ['/api/channel/tag/quota_policy'],
    );

    await navigate('tags');
    await click('编辑', 'tbody tr:first-child');
    await page.waitForSelector(
      'input[placeholder="请输入新标签，留空则解散标签"]',
      { visible: true },
    );
    await page.type(
      'input[placeholder="请输入新标签，留空则解散标签"]',
      '-new',
    );
    await setQuota();
    await page.evaluate(() => (window.failQuota = true));
    await click('保存', '.channel-editor-footer');
    await visible('配额未通过校验');
    await page.waitForSelector('.channel-editor-footer', { hidden: true });
    assert.match(await body(), /shared-new 已保存/);
    assert.deepEqual(
      await page.evaluate(() => window.saved.map((w) => [w.url, w.data.tag])),
      [
        ['/api/channel/tag', 'shared'],
        ['/api/channel/tag/quota_policy', 'shared-new'],
      ],
    );

    await navigate('tag');
    await page.evaluate(() =>
      [...document.querySelectorAll('summary')]
        .find((el) => el.innerText.includes('分组设置'))
        .click(),
    );
    await openPicker('.semi-select-multiple');
    await click('无模型组', 'body', '.semi-select-option');
    await page.keyboard.press('Escape');
    await click('保存', '.channel-editor-footer');
    await page.waitForFunction(() => window.saved.length > 0);
    const tag = await page.evaluate(() => window.saved[0]);
    assert.equal(tag.url, '/api/channel/tag');
    assert.equal(tag.data.groups, '无模型组');
    assert.ok(
      !('models' in tag.data),
      'A group edit must preserve the models of every channel',
    );
    await page.type('input[placeholder="输入自定义模型名称"]', 'second-model');
    await click('填入');
    await click('保存', '.channel-editor-footer');
    await page.waitForFunction(() => window.saved.length === 2);
    assert.equal(
      await page.evaluate(() => window.saved[1].data.models),
      'gpt-4o,second-model',
    );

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
    await click('模型分组');
    await click('两家共用', '.semi-modal');
    await page.waitForFunction(() =>
      window.calls.some((u) => u.includes('/api/channel/search?')),
    );
    await page.evaluate(() =>
      [...document.querySelectorAll('.semi-select')]
        .find((s) => s.innerText.includes('两家共用'))
        .click(),
    );
    await click('全部分组', 'body', '.semi-select-option');
    await page.waitForFunction(
      () =>
        window.calls.filter((u) => u.startsWith('/api/channel/?')).length ===
          2 && !document.querySelector('button.semi-button-loading'),
    );
    await page.evaluate(() => {
      window.holdNext = true;
    });
    await click('刷新');
    await page.waitForFunction(() => window.releaseList);
    await page.evaluate(() => window.restrict());
    await page.waitForFunction(
      () =>
        !document.body.innerText.includes('ExampleOther') &&
        document.body.innerText.includes('ExampleOwn'),
    );
    await page.evaluate(() => window.releaseList());
    await click('模型分组');
    await visible('gpt-4o');
    assert.doesNotMatch(await body(), /ExampleOther|LateResult|claude-sonnet/);

    await navigate('tagged');
    await visible('启用全部');
    await page.evaluate(() =>
      [...document.querySelectorAll('.semi-select')]
        .find((s) => s.innerText === '全部')
        .click(),
    );
    await click('已启用', 'body', '.semi-select-option');
    await page.waitForFunction(
      () =>
        window.calls.some((u) => u.includes('status=enabled')) &&
        !document.body.innerText.includes('启用全部'),
    );
    await page.evaluate(() =>
      [...document.querySelectorAll('.semi-select')]
        .find((s) => s.innerText === '已启用')
        .click(),
    );
    await click('全部', 'body', '.semi-select-option');
    await visible('启用全部');
    await click('用量视图');
    await visible('筛选范围消耗');
    await click('模型分组');
    await click('两家共用', '.semi-modal');
    await page.waitForFunction(
      () =>
        window.usageQuery?.group === '两家共用' &&
        document.body.innerText.includes('筛选范围消耗'),
    );
    assert.equal(await page.evaluate(() => window.usageQuery.tag_mode), true);
    assert.doesNotMatch(
      await page.$eval('tbody tr:first-child', (row) => row.innerText),
      /编辑/,
    );

    await navigate('paged');
    await page.evaluate(() =>
      [...document.querySelectorAll('.semi-select')]
        .find((s) => s.innerText.includes('全部归属人'))
        .click(),
    );
    await click('ops', 'body', '.semi-select-option');
    await click('2', 'body', '.semi-page-item');
    await visible('LastPage');
    await click('指派', 'tbody tr:first-child');
    assert.deepEqual((await assign('other'))[0].data, {
      ids: [201],
      owner_id: 3,
    });
    await visible('ExampleOwn');
    const pages = await page.evaluate(() =>
      window.calls
        .filter((u) => u.includes('created_by=2'))
        .map((u) => new URL(u, location.href).searchParams.get('p')),
    );
    assert.deepEqual(pages, ['1', '2', '2', '1']);
    await click('模型分组');
    await click('两家共用', '.semi-modal');
    await page.waitForFunction(() =>
      window.calls.some(
        (u) => u.includes('/api/channel/search?') && u.includes('created_by=2'),
      ),
    );
    await click('重置');
    await page.waitForFunction(() =>
      document.body.innerText.includes('ExampleOther'),
    );
    const reset = await page.evaluate(() =>
      window.calls.filter((u) => u.includes('page_size')).at(-1),
    );
    assert.ok(
      reset.startsWith('/api/channel/?') &&
        !reset.includes('created_by=') &&
        !reset.includes('group='),
    );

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

    await navigate('batch');
    await page.click('thead .semi-checkbox');
    await page.waitForFunction(() =>
      [...document.querySelectorAll('button')].some(
        (b) => b.innerText.includes('批量指派') && !b.disabled,
      ),
    );
    await page.evaluate(() => {
      window.failList = true;
    });
    await click('刷新');
    await visible('渠道查询失败');
    assert.doesNotMatch(await body(), /ExampleOwn|ExampleOther/);
    assert.ok(
      await page.evaluate(
        () =>
          [...document.querySelectorAll('button')].find((b) =>
            b.innerText.includes('批量指派'),
          ).disabled,
      ),
    );
    await page.evaluate(() => {
      window.failList = false;
    });
    await click('刷新');
    await visible('ExampleOther');
    assert.deepEqual(await page.evaluate(() => window.posted), []);

    assert.deepEqual(pageErrors, []);
    // Only simulated API failures should be logged.
    assert.deepEqual(consoleErrors, [
      '测试标签写入失败',
      '标签 shared-new 已保存，周期配额（标签共享池）保存失败。 配额未通过校验',
      '指派失败，请重试',
      '渠道查询失败',
    ]);
    console.log(
      'PASS channel test cancellation, save retries, quota errors, catalog, mobile, group filters, cross-vendor edits, tag updates, permission changes, stale requests, pagination, single and batch ownership',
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
