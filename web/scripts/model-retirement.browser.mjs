import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { fileURLToPath } from 'node:url';
import { createServer, loadConfigFromFile } from 'vite';
import { stop } from 'esbuild';
import puppeteer from 'puppeteer-core';
const root = fileURLToPath(new URL('..', import.meta.url));
process.chdir(root);
const { config } = await loadConfigFromFile(
  { command: 'serve', mode: 'development' },
  path.join(root, 'vite.config.js'),
);
const cacheDir = fs.mkdtempSync(
  path.join(os.tmpdir(), 'model-retirement-vite-'),
);
const server = await createServer({
  ...config,
  cacheDir,
  configFile: false,
  root,
  server: { host: '127.0.0.1', port: 0, open: false, proxy: {} },
  plugins: config.plugins
    .flat(Infinity)
    .filter((p) => p?.name !== '@code-inspector/vite'),
});
const fixture = `.retirement-qa-${process.pid}`;
let browser;
try {
  fs.writeFileSync(
    `${fixture}.html`,
    `<meta charset=utf-8><meta name="viewport" content="width=device-width, initial-scale=1"><div id="root"></div><script type="module" src="/${fixture}.jsx"></script>`,
  );
  fs.writeFileSync(
    `${fixture}.jsx`,
    `import React from 'react';import {createRoot} from 'react-dom/client';import {MemoryRouter} from 'react-router-dom';import {initialLocaleReady} from './src/i18n/i18n';import {UserContext} from './src/context/User';import ModelsActions from './src/components/table/models/ModelsActions';import {useRetirementCount} from './src/hooks/common/useRetirementCount';import './src/index.css';import '@douyinfe/semi-ui/dist/css/semi.min.css';function App(){return <section style={{padding:24}}><span data-count hidden>{useRetirementCount()}</span><ModelsActions selectedKeys={[]} t={s=>s}/></section>};await initialLocaleReady;createRoot(document.getElementById('root')).render(<MemoryRouter><UserContext.Provider value={[{user:JSON.parse(localStorage.user)},()=>{}]}><App/></UserContext.Provider></MemoryRouter>);`,
  );
  await server.listen();
  const base = `http://127.0.0.1:${server.httpServer.address().port}`;
  browser = await puppeteer.launch({
    headless: true,
    executablePath:
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  });
  const page = await browser.newPage();
  const errors = [];
  page.on('pageerror', (e) => {
    errors.push(e.message);
    console.error(e.message);
  });
  await page.evaluateOnNewDocument(() => {
    localStorage.setItem('site-language', 'zh-CN');
    localStorage.setItem(
      'user',
      JSON.stringify({
        id: 7,
        role: location.search ? 10 : 100,
        admin_permissions: ['model.read'],
      }),
    );
    localStorage.setItem('quota_per_unit', '500000');
  });
  const items = Array.from({ length: 14 }, (_, i) => ({
    id: i + 1,
    model_name: `demo-${i}`,
    status: 'pending',
    revision: 1,
    source: 'https://ai.google.dev/gemini-api/docs/deprecations',
    official_date: '2030-01-22',
    replacement: 'demo-next',
  }));
  const writes = [];
  const batches = [];
  let failed = false;
  await page.setRequestInterception(true);
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (u.origin !== base) return r.abort();
    if (!u.pathname.startsWith('/api/')) return r.continue();
    const now = Math.floor(Date.now() / 1000);
    let data = [];
    let success = true;
    if (u.pathname.endsWith('/pending'))
      data = items.filter((r) => r.status === 'pending').length;
    else if (u.pathname.endsWith('/impact'))
      data = {
        revision: items[0].revision,
        events: [],
        channels: 2,
        groups: 4,
        usage: { users: 42, calls: 355, quota: 50000 },
      };
    else if (u.pathname.endsWith('/batch/decision')) {
      const b = JSON.parse(r.postData());
      batches.push(b);
      for (const target of b.targets) {
        const item = items.find((row) => row.id === target.id);
        item.revision++;
        item.status = 'ignored';
      }
    } else if (u.pathname.endsWith('/decision')) {
      const b = JSON.parse(r.postData());
      writes.push(b.action);
      items[0].revision++;
      items[0].status = b.action === 'retire_now' ? 'retired' : 'ignored';
      items[0].effective_at = now;
    } else if (u.pathname.endsWith('/retirements')) {
      success = !failed;
      data = {
        items,
        selection_limit: 900,
        now,
        checks: [{ source: items[0].source, checked_at: now, success: false }],
      };
    }
    return r.respond({
      contentType: 'application/json',
      body: JSON.stringify({ success, data }),
    });
  });
  page.setDefaultTimeout(10000);
  const settle = async () =>
    page.evaluate(() =>
      Promise.all(
        document
          .getAnimations()
          .filter((a) => a.effect?.getTiming().iterations !== Infinity)
          .map((a) => a.finished.catch(() => {})),
      ),
    );
  const text = async (s) =>
    page.waitForFunction((s) => document.body.innerText.includes(s), {}, s);
  const click = async (s, sel = 'button') => {
    const el = await page.waitForFunction(
      (s, sel) =>
        [...document.querySelectorAll(sel)].find(
          (b) =>
            b.getBoundingClientRect().width > 0 &&
            !b.disabled &&
            b.innerText.replace(/\s/g, '').startsWith(s),
        ),
      {},
      s,
      sel,
    );
    await settle();
    await el.asElement().click();
  };
  const checkWidth = async () =>
    assert.ok(
      await page.evaluate(() =>
        [
          ...document.querySelectorAll(
            '.retire-sheet,.retire-row,.retire-review',
          ),
        ].every((n) => n.scrollWidth <= n.clientWidth + 2),
      ),
    );
  await page.setViewport({ width: 1260, height: 840 });
  await page.goto(`${base}/${fixture}.html`);
  await page.waitForFunction(
    () => document.querySelector('[data-count]')?.textContent === '14',
  );
  const order = await page.evaluate(() =>
    [...document.querySelectorAll('button')].map(
      (n) => n.innerText.split('\n')[0],
    ),
  );
  assert.equal(order.indexOf('同步模型资料') + 2, order.indexOf('预填组管理'));
  if (process.env.QA_DIR)
    await page.screenshot({
      path: path.join(process.env.QA_DIR, 'entry.png'),
      clip: { x: 0, y: 0, width: 850, height: 90 },
    });
  await click('下架管理');
  await text('demo-0');
  await text('同步失败');
  await settle();
  await checkWidth();
  assert.equal(await page.$$eval('.retire-row', (els) => els.length), 12);
  if (process.env.QA_DIR)
    await page.screenshot({ path: path.join(process.env.QA_DIR, 'sheet.png') });
  const checked = async (count) =>
    page.waitForFunction(
      (n) =>
        (
          document.querySelector('.retire-select [role=status]')?.innerText ||
          ''
        ).trim() === (n ? `已选 ${n}` : ''),
      {},
      count,
    );
  const togglePage = () => page.click('.retire-select .semi-checkbox');
  const toggleFirst = () => page.click('.retire-row .semi-checkbox');
  await toggleFirst();
  await checked(1);
  await page.waitForSelector('.retire-select .semi-checkbox-indeterminate');
  await togglePage();
  await checked(12);
  await settle();
  if (process.env.QA_DIR)
    await page.screenshot({
      path: path.join(process.env.QA_DIR, 'selected.png'),
    });
  await page.click('.retire-sheet .semi-page-next');
  await text('demo-13');
  await checked(12);
  await togglePage();
  await checked(14);
  await togglePage();
  await checked(12);
  await click('清空选择');
  await checked(0);
  await click('全选筛选结果');
  await checked(14);
  await page.type('.retire-actions input', 'demo-13');
  await page.waitForFunction(
    () => document.querySelectorAll('.retire-row').length === 1,
  );
  await checked(0);
  await togglePage();
  await checked(1);
  await page.click('.retire-actions input', { clickCount: 3 });
  await page.keyboard.press('Backspace');
  await text('demo-0');
  await checked(0);
  await click('全选筛选结果');
  await checked(14);
  await click('批量操作');
  await text('统一生效时间');
  assert.equal(
    await page.$$eval('.retire-targets strong', (els) => els.length),
    14,
  );
  await click('立即下架');
  await text('全站将停止所有所选模型');
  await settle();
  if (process.env.QA_DIR)
    await page.screenshot({ path: path.join(process.env.QA_DIR, 'batch.png') });
  await click('取消', '.retire-decisions button');
  await page.click('.semi-modal-close');
  await page.waitForSelector('.retire-review', { hidden: true });
  assert.deepEqual(batches, []);
  await click('已计划', '.retire-sheet [role=tab]');
  await text('暂无记录');
  await click('待确认', '.retire-sheet [role=tab]');
  await text('demo-0');
  await checked(0);
  await click('审核');
  await text('demo-next');
  await text('立即下架');
  assert.ok(
    await page.$eval(
      '.retire-review input[type=datetime-local]',
      (n) => !n.value,
    ),
  );
  await page.$eval('.retire-review input[type=datetime-local]', (n) => {
    Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      'value',
    ).set.call(n, '2035-03-20T21:30');
    n.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await click('定时下架');
  await text('所有分组和渠道');
  assert.deepEqual(writes, []);
  await click('取消', '.retire-decisions button');
  await click('立即下架');
  await text('所有分组和渠道');
  assert.deepEqual(writes, []);
  await settle();
  if (process.env.QA_DIR)
    await page.screenshot({
      path: path.join(process.env.QA_DIR, 'review.png'),
    });
  await click('确认操作');
  await page.waitForFunction(
    () => document.querySelector('[data-count]')?.textContent === '13',
  );
  await text('详情');
  assert.deepEqual(writes, ['retire_now']);
  await click('详情');
  await text('恢复上架');
  await click('恢复上架');
  await text('恢复后按原权限');
  await click('确认操作');
  await page.waitForFunction(() =>
    document
      .querySelector('.retire-sheet [aria-selected=true]')
      ?.innerText.includes('已忽略'),
  );
  assert.deepEqual(writes, ['retire_now', 'restore']);
  await page.setViewport({ width: 390, height: 844 });
  failed = true;
  await page.reload();
  await click('下架管理');
  await text('加载失败');
  failed = false;
  await click('刷新');
  await text('demo-1');
  await settle();
  await checkWidth();
  if (process.env.QA_DIR)
    await page.screenshot({
      path: path.join(process.env.QA_DIR, 'mobile.png'),
    });
  await click('全选筛选结果');
  await checked(13);
  await checkWidth();
  if (process.env.QA_DIR)
    await page.screenshot({
      path: path.join(process.env.QA_DIR, 'mobile-selection.png'),
    });
  await click('刷新');
  await checked(0);
  await text('demo-1');
  await page.type('.retire-actions input', 'demo-1');
  await page.waitForFunction(
    () => document.querySelectorAll('.retire-row').length === 5,
  );
  await togglePage();
  await checked(5);
  await toggleFirst();
  await checked(4);
  await click('批量操作');
  await text('统一生效时间');
  await settle();
  await checkWidth();
  await click('忽略', '.retire-decisions button');
  await text('此操作不会改变当前模型的可用性');
  await click('确认操作');
  await page.waitForFunction(
    () => document.querySelector('[data-count]')?.textContent === '9',
  );
  assert.deepEqual(batches, [
    {
      targets: [11, 12, 13, 14].map((id) => ({ id, revision: 1 })),
      action: 'ignore',
      effective_at: 0,
    },
  ]);
  await click('手动添加');
  await page.waitForSelector('.retire-review input');
  await settle();
  await checkWidth();
  await page.goto(`${base}/${fixture}.html?reader`);
  await click('下架管理');
  await text('demo-1');
  assert.equal(
    await page.$$eval(
      '.retire-row button,.retire-actions button',
      (els) => els.length,
    ),
    1,
  );
  assert.equal(
    await page.$$eval('.retire-sheet .semi-checkbox', (els) => els.length),
    0,
  );
  assert.deepEqual(errors, []);
  console.log(
    'PASS: cross-page and filtered bulk selection, partial deselection, clear, cancel, submit, placement, pending count, search, pagination, failure recovery, retirement & restore confirmations, mobile, read-only',
  );
} finally {
  await browser?.close();
  await server.close();
  stop();
  for (const ext of ['html', 'jsx'])
    fs.rmSync(`${fixture}.${ext}`, { force: true });
  fs.rmSync(cacheDir, { recursive: true, force: true });
}
