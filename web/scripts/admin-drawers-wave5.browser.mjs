import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { build, preview } from 'vite';
import { stop } from 'esbuild';
import puppeteer from 'puppeteer-core';

const root = fileURLToPath(new URL('..', import.meta.url));
process.chdir(root);
const outDir = await fs.mkdtemp(path.join(os.tmpdir(), 'wave5-drawer-dist-'));
const entry = `.wave5-drawer-${process.pid}.html`;
const captures =
  process.env.WAVE5B_QA_DIR ||
  (await fs.mkdtemp(path.join(os.tmpdir(), 'wave5-5b-qa-')));
const model = (id) => ({
  id,
  model_name: `model-${id}`,
  name_rule: 0,
  display_name: `模型 ${id}`,
  description: `模型说明 ${id}`,
  context_length: 128000,
  input_modalities: ['text', 'image'],
  output_modalities: ['text'],
  tags: '通用,文本',
  vendor_id: 11,
  endpoints: '{"openai":{"path":"/v1/chat/completions","method":"POST"}}',
  status: 1,
  sync_official: 0,
});
const redemption = (id) => ({
  id,
  name: `团队兑换码 ${id}`,
  benefit_type: 'subscription',
  plan_id: 7,
  subscription_purchase_mode: 'renew_extend',
  subscription_purchase_quantity: 3,
  expired_time: 1900000000,
  quota: 0,
  count: 1,
});
const user = {
  id: 1,
  username: 'demo-editor',
  display_name: '工作区管理员',
  email: 'editor@example.test',
  group: 'default',
  quota: 100000,
};
const labels = {
  'add-user': '添加用户',
  'edit-user': '编辑用户',
  redemption: '更新兑换码信息',
  subscription: '订阅套餐',
  model: '更新模型信息',
};
const screenshots = new Map([
  ['model-desktop-dark', 'drawers-edit-model-desktop-dark.png'],
  ['model-mobile-dark', 'drawers-edit-model-mobile-dark.png'],
  ['subscription-desktop-light', 'drawers-subscription-desktop-light.png'],
  ['edit-user-mobile-light', 'drawers-edit-user-mobile-light.png'],
  ['redemption-desktop-dark', 'drawers-redemption-desktop-dark.png'],
]);
let browser, server;
try {
  await fs.mkdir(captures, { recursive: true });
  await fs.writeFile(
    entry,
    '<!doctype html><html><head><meta charset="utf-8"><link rel="icon" href="data:,"><meta name="viewport" content="width=device-width,initial-scale=1"></head><body><div id="root"></div><script type="module" src="/scripts/fixtures/admin-drawers-wave5.jsx"></script></body></html>',
  );
  await build({
    root,
    publicDir: false,
    logLevel: 'warn',
    build: {
      outDir,
      emptyOutDir: true,
      rollupOptions: { input: path.join(root, entry) },
    },
  });
  server = await preview({
    root,
    configFile: false,
    build: { outDir },
    preview: { host: '127.0.0.1', port: 0, open: false, proxy: {} },
  });
  const origin = `http://127.0.0.1:${server.httpServer.address().port}`;
  browser = await puppeteer.launch({
    headless: true,
    executablePath:
      process.env.PUPPETEER_EXECUTABLE_PATH ||
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  });
  const page = await browser.newPage();
  page.setDefaultTimeout(7000);
  page.setDefaultNavigationTimeout(7000);
  const errors = [],
    writes = [],
    verified = [];
  page.on('pageerror', (e) => errors.push(e.message));
  page.on('console', (m) => {
    if (m.type() === 'error') errors.push(m.text());
  });
  await page.setRequestInterception(true);
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (url.origin !== origin && ['http:', 'https:'].includes(url.protocol))
      return request.abort();
    if (!url.pathname.startsWith('/api/')) return request.continue();
    const reply = (data, success = true) =>
      request.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success,
          data,
          message: success ? '' : '资料载入失败',
        }),
      });
    if (request.method() === 'PUT') {
      writes.push({ url: url.pathname, body: JSON.parse(request.postData()) });
      return reply({});
    }
    const detail = /^\/api\/(models|redemption)\/(\d+)$/.exec(url.pathname);
    if (detail) {
      const id = Number(detail[2]);
      const data = detail[1] === 'models' ? model(id) : redemption(id);
      return reply(data);
    }
    const reads = {
      '/api/status': {
        setup: true,
        user_agreement_enabled: true,
        privacy_policy_enabled: true,
        enable_drawing: false,
        enable_task: false,
        system_name: 'Meta API',
      },
      '/api/user/self': user,
      '/api/user/1': user,
      '/api/user/1/quota-notices': { items: [], total: 0 },
      '/api/group/user_groups': [{ name: 'default', registered: true }],
      '/api/subscription/admin/plans': [
        { plan: { id: 7, title: '团队月度套餐' } },
      ],
      '/api/vendors/': { items: [{ id: 11, name: '示例厂商' }] },
      '/api/prefill_group': [],
    };
    if (!Object.hasOwn(reads, url.pathname))
      errors.push(`Unexpected request ${request.method()} ${url.pathname}`);
    return reply(reads[url.pathname]);
  });
  await page.evaluateOnNewDocument(() => {
    localStorage.setItem(
      'user',
      JSON.stringify({ id: 9, role: 100, username: 'test', group: 'default' }),
    );
    localStorage.setItem(
      'status',
      JSON.stringify({
        setup: true,
        user_agreement_enabled: true,
        privacy_policy_enabled: true,
        enable_drawing: false,
        enable_task: false,
        system_name: 'Meta API',
      }),
    );
    localStorage.setItem('theme-mode', 'light');
    localStorage.setItem('site-language', 'zh-CN');
  });
  await page.goto(`${origin}/${entry}`);
  const footer = '.semi-sidesheet-footer';
  const submit = footer + ' button:first-child';
  async function open(kind) {
    await page.click('#open-' + kind);
    await page.waitForSelector('.semi-sidesheet-inner');
    await page.waitForFunction(
      () =>
        document.querySelectorAll('.admin-drawer__section-head').length > 0 ||
        document.querySelector('.semi-sidesheet-body')?.textContent.trim()
          .length > 0,
    );
  }
  async function close() {
    await page.click(footer + ' button:last-child');
    await page.waitForSelector('.semi-sidesheet-inner', { hidden: true });
  }
  const waitValue = (selector, value) =>
    page.waitForFunction(
      (selector, value) => document.querySelector(selector)?.value === value,
      {},
      selector,
      value,
    );
  for (const [device, width, height] of [
    ['desktop', 1440, 900],
    ['mobile', 390, 844],
  ]) {
    await page.setViewport({ width, height });
    for (const theme of ['light', 'dark']) {
      await page.evaluate((theme) => {
        const dark = theme === 'dark';
        document.documentElement.classList.toggle('dark', dark);
        document.body.setAttribute('theme-mode', dark ? 'dark' : 'light');
        localStorage.setItem('theme-mode', theme);
      }, theme);
      for (const kind of Object.keys(labels)) {
        if (kind === 'redemption' || kind === 'model') {
          await page.evaluate((theme) => {
            localStorage.setItem('theme-mode', theme);
          }, theme);
          const currentURL = page.url();
          await page.goto(currentURL, { waitUntil: 'networkidle0' });
        }
        await open(kind);
        await page.evaluate((theme) => {
          const dark = theme === 'dark';
          document.documentElement.classList.toggle('dark', dark);
          document.body.setAttribute('theme-mode', dark ? 'dark' : 'light');
        }, theme);
        const expected = {
          model: ['#model_name', model(1).model_name],
          redemption: ['#name', redemption(1).name],
          'edit-user': ['#username', user.username],
          subscription: ['#title', '团队月度套餐'],
          'add-user': ['#username', ''],
        };
        if (expected[kind][1]) await waitValue(...expected[kind]);
        await page.waitForFunction(
          (width, submit) => {
            const r = document
              .querySelector('.semi-sidesheet-inner')
              .getBoundingClientRect();
            return (
              r.left >= 0 &&
              r.right <= innerWidth + 0.5 &&
              r.width === Math.min(width, 600)
            );
          },
          {},
          width,
          submit,
        );
        const metrics = await page.evaluate(() => {
          const panel = document.querySelector('.semi-sidesheet-inner');
          const body = panel.querySelector('.semi-sidesheet-body');
          const footer = panel.querySelector('.semi-sidesheet-footer');
          const style = (el) => getComputedStyle(el);
          const painted = (el) => {
            while (el && style(el).backgroundColor === 'rgba(0, 0, 0, 0)')
              el = el.parentElement;
            return el && style(el).backgroundColor;
          };
          const bounds = footer.getBoundingClientRect();
          const buttons = [...footer.querySelectorAll('button')];
          return {
            widths: [document.documentElement, panel, body, footer].map(
              (el) => [el.scrollWidth, el.clientWidth],
            ),
            backgrounds: [
              panel,
              body,
              footer,
              ...body.querySelectorAll('.admin-drawer__card'),
            ].map(painted),
            footerStyle: style(footer.querySelector('.admin-drawer__footer'))
              .backgroundColor,
            footerDecoration: {
              border: style(footer.querySelector('.admin-drawer__footer'))
                .borderWidth,
              padding: style(footer.querySelector('.admin-drawer__footer'))
                .padding,
            },
            avatars: panel.querySelectorAll('.semi-avatar').length,
            horizontal: [...body.querySelectorAll('.admin-drawer__icon')].every(
              (icon) =>
                icon.parentElement.matches('.admin-drawer__section-head') &&
                icon.nextElementSibling.getBoundingClientRect().left >=
                  icon.getBoundingClientRect().right,
            ),
            buttons: buttons.length,
            unclipped: buttons.every((el) => {
              const r = el.getBoundingClientRect();
              return (
                r.width > 0 &&
                r.height > 0 &&
                r.left >= bounds.left &&
                r.right <= bounds.right &&
                r.top >= bounds.top &&
                r.bottom <= Math.min(bounds.bottom, innerHeight)
              );
            }),
          };
        });
        const key = `${kind}-${device}-${theme}`;
        assert.ok(
          metrics.widths.every(([scroll, client]) => scroll <= client),
          `${key} overflow: ${JSON.stringify(metrics)}`,
        );
        assert.equal(metrics.avatars, 0, key);
        assert.ok(
          metrics.horizontal && metrics.unclipped && metrics.buttons === 2,
          `${key}: ${JSON.stringify(metrics)}`,
        );
        assert.equal(metrics.footerStyle, 'rgba(0, 0, 0, 0)', key);
        assert.deepEqual(
          metrics.footerDecoration,
          { border: '0px', padding: '0px' },
          `${key}: duplicate footer frame or padding`,
        );
        if (theme === 'dark') {
          assert.ok(
            metrics.backgrounds.every(
              (bg) => bg && bg !== 'rgb(255, 255, 255)',
            ),
            `${key}: ${JSON.stringify(metrics.backgrounds)}`,
          );
        }
        if (screenshots.has(key))
          await page.screenshot({
            path: path.join(captures, screenshots.get(key)),
          });
        verified.push(key);
        await close();
      }
    }
  }
  assert.deepEqual(errors, []);
  const browserVersion = await browser.version();
  await browser.close();
  browser = undefined;
  await server.close();
  server = undefined;
  let sessionIsolation = 'Skipped: Playwright is not installed or configured';
  let playwrightModule;
  if (process.env.PLAYWRIGHT_MODULE) {
    playwrightModule = process.env.PLAYWRIGHT_MODULE;
  } else {
    try {
      playwrightModule = fileURLToPath(import.meta.resolve('playwright'));
    } catch {
      // This visual regression uses puppeteer-core and remains standalone.
    }
  }
  if (playwrightModule) {
    const sessionRegression = spawnSync(
      process.execPath,
      ['scripts/admin-edit-session.browser.mjs'],
      {
        cwd: root,
        encoding: 'utf8',
        timeout: 120000,
        env: {
          ...process.env,
          CHROME_PATH:
            process.env.CHROME_PATH ||
            process.env.PUPPETEER_EXECUTABLE_PATH ||
            '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
          PLAYWRIGHT_MODULE: playwrightModule,
        },
      },
    );
    assert.equal(
      sessionRegression.status,
      0,
      `model/redemption session regression failed:\n${sessionRegression.stdout}\n${sessionRegression.stderr}`,
    );
    assert.match(sessionRegression.stdout, /"passed": 20/);
    sessionIsolation =
      'Existing model/redemption full edit session suite: 20/20 passed';
  }
  const requiredArtifacts = [...screenshots.values()].sort();
  const capturedArtifacts = new Set(await fs.readdir(captures));
  assert.ok(
    requiredArtifacts.every((name) => capturedArtifacts.has(name)),
    `all five drawer screenshots were captured: ${JSON.stringify(requiredArtifacts.filter((name) => !capturedArtifacts.has(name)))}`,
  );
  const screenshotDimensions = {};
  for (const filename of requiredArtifacts) {
    const png = await fs.readFile(path.join(captures, filename));
    assert.equal(
      png.subarray(0, 8).toString('hex'),
      '89504e470d0a1a0a',
      `${filename} is PNG`,
    );
    screenshotDimensions[filename] = {
      width: png.readUInt32BE(16),
      height: png.readUInt32BE(20),
      bytes: png.length,
    };
    const mobile = filename.includes('mobile');
    assert.equal(
      screenshotDimensions[filename].width,
      mobile ? 390 : 1440,
      filename,
    );
    assert.equal(
      screenshotDimensions[filename].height,
      mobile ? 844 : 900,
      filename,
    );
  }
  console.log(
    JSON.stringify(
      {
        browser: browserVersion,
        layout: verified,
        sessionIsolation,
        writes: writes.length,
        screenshots: Object.fromEntries(
          requiredArtifacts.map((name) => [
            path.join(captures, name),
            screenshotDimensions[name],
          ]),
        ),
        errors,
      },
      null,
      2,
    ),
  );
} finally {
  try {
    await browser?.close();
  } finally {
    try {
      await server?.close();
    } finally {
      await fs.rm(entry, { force: true });
      await fs.rm(outDir, { recursive: true, force: true });
      await stop();
    }
  }
}
