#!/usr/bin/env bun
// End-to-end check for invoice third-party payment references.
// Mounts the real TopupHistoryModal and stubs only API.get / API.post, so the
// production list → 「详情」 → InvoiceDetailModal → 「同步支付单号」 path, the real
// syncInvoicePaymentRefs state handling and the real label formatters are exercised.
// Any pageerror or console error fails the run. Synthetic data only.
import assert from 'node:assert/strict';
import { mkdtemp, writeFile, rm, mkdir } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createServer, loadConfigFromFile } from 'vite';
import puppeteer from 'puppeteer-core';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const outputDir = join(root, 'output', 'playwright', 'invoice-payment-refs');
const desktopShot = join(outputDir, 'desktop-1440x900.png');
const mobileShot = join(outputDir, 'mobile-390x844.png');
await mkdir(outputDir, { recursive: true });
const fixtureDir = await mkdtemp(join(root, '.invoice-payment-refs-fixture-'));

const ALIPAY_TRADE_NO = '2026110823001422481401879745';
const ALIPAY_MERCHANT_NO = '2026110812260861645';
const WECHAT_TRADE_NO = '4500000552202611079674601573';
const STRIPE_PAYMENT_ID = 'py_3UZ8Fm23UvHgD4dF1XCKy0WM';

const baseInvoice = {
  user_id: 7,
  username: 'refs-qa-user',
  display_name: '虚构测试账户',
  title: '虚构测试有限公司',
  tax_number: '91310000QA0000000X',
  email: 'refs-qa@example.invalid',
  invoice_type: 'normal',
  title_type: 'company',
  status: 'invoiced',
  source_type: 'platform',
  need_detail_bill: true,
  need_service_confirmation: false,
  created_at: 1793060000,
  reviewed_at: 1793060600,
  total_money: 200,
  total_quota: 1000000,
  product_items: [],
};
const alipayItem = {
  id: 1,
  order_id: 101,
  order_type: 'topup',
  source_type: 'platform',
  trade_no: 'QA-ORDER-001',
  product_name: 'AI API 额度',
  payment_method: 'alipay',
  actual_payment_method: 'alipay',
  channel_trade_no: ALIPAY_TRADE_NO,
  provider_trade_no: ALIPAY_MERCHANT_NO,
  money: 100,
  amount: 500000,
  complete_time: 1793060000,
};
const stripeWechatBefore = {
  id: 2,
  order_id: 102,
  order_type: 'topup',
  source_type: 'platform',
  trade_no: 'QA-ORDER-002',
  product_name: 'AI API 额度',
  payment_method: 'stripe',
  actual_payment_method: 'wechat_pay',
  channel_trade_no: '',
  provider_trade_no: STRIPE_PAYMENT_ID,
  money: 100,
  amount: 500000,
  complete_time: 1793060001,
};
// The synced snapshot deliberately uses untrimmed / mixed-case methods to
// exercise the formatter normalisation.
const stripeWechatAfter = {
  ...stripeWechatBefore,
  payment_method: ' Stripe ',
  actual_payment_method: ' WECHAT_PAY ',
  channel_trade_no: ` ${WECHAT_TRADE_NO} `,
};
const fixtureData = {
  before: { ...baseInvoice, id: 999, items: [alipayItem, stripeWechatBefore] },
  after: { ...baseInvoice, id: 999, items: [alipayItem, stripeWechatAfter] },
  other: {
    ...baseInvoice,
    id: 1000,
    status: 'pending',
    title: '另一家虚构公司',
    total_money: 50,
    items: [
      {
        ...alipayItem,
        id: 3,
        order_id: 103,
        trade_no: 'QA-ORDER-003',
        channel_trade_no: '2026110923001422481401000003',
        provider_trade_no: '2026110912260861003',
        money: 50,
      },
    ],
  },
};

let server;
let browser;
const errors = [];

try {
  await writeFile(
    join(fixtureDir, 'index.html'),
    '<!doctype html><html><head><meta charset="utf-8" /><meta name="viewport" content="width=device-width, initial-scale=1" /></head><body><div id="root"></div><script type="module" src="./fixture.jsx"></script></body></html>',
  );
  await writeFile(
    join(fixtureDir, 'fixture.jsx'),
    `
import React from 'react';
import { createRoot } from 'react-dom/client';
import TopupHistoryModal from '../src/components/topup/modals/TopupHistoryModal.jsx';
import { UserContext } from '../src/context/User/index.jsx';
import { API } from '../src/helpers/apiCore.js';
import i18n from '../src/i18n/i18n.js';
import '../src/index.css';

const params = new URLSearchParams(location.search);
const role = Number(params.get('role') || 100);
const language = params.get('lang') || 'zh-CN';
const data = ${JSON.stringify(fixtureData)};
const clone = (value) => JSON.parse(JSON.stringify(value));
const state = { synced: false };
window.__calls = [];
window.__syncMode = 'success';
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const current999 = () => clone(state.synced ? data.after : data.before);
const ok = (payload) => ({ data: { success: true, data: payload } });

API.get = async (url, config) => {
  window.__calls.push({ method: 'get', url, skipErrorHandler: Boolean(config?.skipErrorHandler) });
  if (/^\\/api\\/user\\/invoices(\\/self)?\\/999$/.test(url)) return ok(current999());
  if (/^\\/api\\/user\\/invoices(\\/self)?\\/1000$/.test(url)) return ok(clone(data.other));
  if (/^\\/api\\/user\\/invoices(\\/self)?\\?/.test(url)) return ok({ items: [current999(), clone(data.other)], total: 2 });
  return ok({ items: [], total: 0 });
};

API.post = async (url, body, config) => {
  window.__calls.push({ method: 'post', url, body, skipErrorHandler: Boolean(config?.skipErrorHandler) });
  const match = url.match(/^\\/api\\/user\\/invoices\\/(\\d+)\\/sync-payment-refs$/);
  if (!match) return { data: { success: false, message: 'unexpected request' } };
  const mode = window.__syncMode;
  if (mode === 'error') {
    await sleep(50);
    const error = new Error('Request failed with status code 502');
    error.response = { status: 502, data: { success: false, message: '上游支付查询超时' } };
    throw error;
  }
  await sleep(mode === 'slow' ? 600 : 200);
  state.synced = true;
  if (mode === 'warnings') {
    return ok({ invoice: current999(), synced: 2, warnings: ['Stripe 渠道暂未返回 1 笔订单的支付机构单号'] });
  }
  if (mode === 'slow') return ok({ invoice: current999(), synced: 3, warnings: [] });
  return ok({ invoice: current999(), synced: 1, warnings: [] });
};

await i18n.changeLanguage(language);
const t = (key, options) => i18n.t(key, options);
const user = { id: 1, role, username: 'refs-qa-' + role };
createRoot(document.getElementById('root')).render(
  <UserContext.Provider value={[{ user }, () => {}]}>
    <TopupHistoryModal visible={true} onCancel={() => {}} initialTab="invoices" t={t} />
  </UserContext.Provider>,
);
`,
  );

  const loaded = await loadConfigFromFile(
    { command: 'serve', mode: 'test' },
    join(root, 'vite.config.js'),
  );
  server = await createServer({
    ...loaded.config,
    configFile: false,
    root,
    plugins: loaded.config.plugins
      .flat()
      .filter((plugin) => plugin.name !== '@code-inspector/vite'),
    server: { host: '127.0.0.1', port: 0, strictPort: false },
    logLevel: 'error',
  });
  await server.listen();
  const base = `http://127.0.0.1:${server.httpServer.address().port}`;
  const chrome =
    process.env.CHROME_PATH ||
    [
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
      '/usr/bin/chromium',
      '/usr/bin/google-chrome',
    ].find(existsSync);
  assert.ok(chrome, 'Set CHROME_PATH to an installed Chromium browser');
  browser = await puppeteer.launch({ executablePath: chrome, headless: true });

  const open = async ({ width, height, role = 100, lang = 'zh-CN', label }) => {
    const page = await browser.newPage();
    page.setDefaultTimeout(30000);
    await page.setViewport({
      width,
      height,
      deviceScaleFactor: 1,
      isMobile: width < 768,
      hasTouch: width < 768,
    });
    page.on('pageerror', (error) =>
      errors.push(`[${label}] pageerror: ${error.message}`),
    );
    page.on('console', (message) => {
      if (message.type() === 'error') {
        const text = message.text();
        // Ignore pre-existing framework warnings from Semi UI dependencies
        if (
          !text.includes('findDOMNode is deprecated') &&
          !text.includes('ReactDOM.render is no longer supported')
        ) {
          errors.push(`[${label}] console.error: ${text}`);
        }
      }
    });
    await page.evaluateOnNewDocument(
      ({ role, lang }) => {
        localStorage.setItem(
          'user',
          JSON.stringify({ id: 1, role, username: `refs-qa-${role}` }),
        );
        localStorage.setItem('site-language', lang);
        localStorage.setItem('i18nextLng', lang);
        localStorage.setItem('quota_per_unit', '500000');
        localStorage.setItem('quota_display_type', 'USD');
        localStorage.setItem('display_in_currency', 'true');
        localStorage.setItem(
          'status',
          JSON.stringify({
            quota_per_unit: 500000,
            quota_display_type: 'USD',
            display_in_currency: true,
            usd_exchange_rate: 7.2,
            price: 7.2,
            invoice_service_fee_rate: 0,
          }),
        );
      },
      { role, lang },
    );
    await page.setRequestInterception(true);
    page.on('request', (request) => {
      if (new URL(request.url()).origin === base) request.continue();
      // External assets are irrelevant here; answer locally instead of failing
      // so the console stays clean and no network leaves the machine.
      else request.respond({ status: 204, body: '' });
    });
    await page.goto(
      `${base}/${basename(fixtureDir)}/index.html?role=${role}&lang=${lang}`,
    );
    await page.waitForFunction(() =>
      document.querySelector('.wallet-bills-dialog [data-row-key="999"]'),
    );
    return page;
  };

  const detailModalSelector = '.invoice-detail-modal';
  const calls = (page) => page.evaluate(() => window.__calls);
  const clickRowDetail = async (page, id, detailLabel) => {
    await page.evaluate(
      ({ id, detailLabel }) => {
        const row = document.querySelector(
          `.wallet-bills-dialog [data-row-key="${id}"]`,
        );
        if (row.matches('details:not([open])'))
          row.querySelector('summary').click();
        const button = [...row.querySelectorAll('button')].find(
          (item) => item.textContent.trim() === detailLabel,
        );
        if (!button) throw new Error(`detail button missing for ${id}`);
        button.click();
      },
      { id, detailLabel },
    );
    await page.waitForFunction(
      (selector) => document.querySelector(`${selector} .semi-modal-content`),
      {},
      detailModalSelector,
    );
  };
  const detailText = (page) =>
    page.$eval(detailModalSelector, (node) => node.textContent);
  const readRefs = (page) =>
    page.$$eval(`${detailModalSelector} .invoice-trade-refs`, (blocks) =>
      blocks.map((block) =>
        [...block.querySelectorAll('.invoice-trade-ref')].map((ref) =>
          ref.textContent.replace(/\s+$/u, ''),
        ),
      ),
    );
  const waitRefs = (page, expected) =>
    page.waitForFunction(
      (selector, expected) => {
        const blocks = [
          ...document.querySelectorAll(`${selector} .invoice-trade-refs`),
        ].map((block) =>
          [...block.querySelectorAll('.invoice-trade-ref')].map((ref) =>
            ref.textContent.replace(/\s+$/u, ''),
          ),
        );
        return JSON.stringify(blocks) === JSON.stringify(expected);
      },
      {},
      detailModalSelector,
      expected,
    );
  const readTablePaymentLabels = (page) =>
    page.$$eval(
      `${detailModalSelector} .semi-table-tbody tr.semi-table-row`,
      (rows) =>
        rows.map((row) =>
          row.querySelectorAll('td.semi-table-row-cell')[5].textContent.trim(),
        ),
    );
  const footerButton = (page, label) =>
    page.evaluateHandle(
      ({ selector, label }) =>
        [
          ...document.querySelectorAll(`${selector} .semi-modal-footer button`),
        ].find((button) => button.textContent.trim() === label) || null,
      { selector: detailModalSelector, label },
    );
  const waitToast = (page, text) =>
    page.waitForFunction(
      (text) =>
        [...document.querySelectorAll('.semi-toast-content')].some((node) =>
          node.textContent.includes(text),
        ),
      {},
      text,
    );
  const countToast = (page, text) =>
    page.$$eval(
      '.semi-toast-content',
      (nodes, text) =>
        nodes.filter((node) => node.textContent.includes(text)).length,
      text,
    );
  const assertInViewport = async (page, selector, label) => {
    const box = await page.$eval(selector, (node) => {
      const rect = node.getBoundingClientRect();
      return {
        top: rect.top,
        bottom: rect.bottom,
        left: rect.left,
        right: rect.right,
        width: window.innerWidth,
        height: window.innerHeight,
      };
    });
    assert.ok(
      box.top >= 0 &&
        box.left >= 0 &&
        box.bottom <= box.height &&
        box.right <= box.width,
      `${label}: ${selector} is fully visible ${JSON.stringify(box)}`,
    );
  };
  const assertNoNaN = async (page, label) => {
    const text = await page.evaluate(() => document.body.innerText);
    assert.ok(!/NaN/.test(text), `${label}: page renders no NaN amounts`);
  };

  const beforeRefs = [
    [
      `支付宝交易号：${ALIPAY_TRADE_NO}`,
      `商户单号：${ALIPAY_MERCHANT_NO}`,
      '平台订单号：QA-ORDER-001',
    ],
    [`Stripe 单号：${STRIPE_PAYMENT_ID}`, '平台订单号：QA-ORDER-002'],
  ];
  const afterRefs = [
    beforeRefs[0],
    [
      `微信支付交易单号：${WECHAT_TRADE_NO}`,
      `Stripe 单号：${STRIPE_PAYMENT_ID}`,
      '平台订单号：QA-ORDER-002',
    ],
  ];

  // ---- Desktop admin: real list → 详情 → detail modal → 同步支付单号 ----
  const desktop = await open({ width: 1440, height: 900, label: 'desktop' });
  await assertNoNaN(desktop, 'desktop list');
  await clickRowDetail(desktop, 999, '详情');
  await waitRefs(desktop, beforeRefs);
  assert.deepEqual(await readRefs(desktop), beforeRefs);
  assert.deepEqual(await readTablePaymentLabels(desktop), [
    '支付宝',
    '微信支付（Stripe）',
  ]);
  const desktopCalls = await calls(desktop);
  const detailGet = desktopCalls.find(
    (call) => call.method === 'get' && call.url === '/api/user/invoices/999',
  );
  assert.ok(detailGet, 'admin detail is loaded from the admin endpoint');
  assert.equal(detailGet.skipErrorHandler, true);
  assert.ok(
    (await detailText(desktop)).includes('#999'),
    'detail modal shows the clicked invoice',
  );
  const syncButton = await footerButton(desktop, '同步支付单号');
  assert.ok(
    await syncButton.evaluate((node) => Boolean(node)),
    'admin sync button visible',
  );

  const listCallsBefore = (await calls(desktop)).filter(
    (call) =>
      call.method === 'get' && call.url.startsWith('/api/user/invoices?'),
  ).length;
  // Rapid double click must only submit once (re-entrancy lock).
  await syncButton.evaluate((button) => {
    button.click();
    button.click();
  });
  await waitRefs(desktop, afterRefs);
  await waitToast(desktop, '已成功同步 1 条支付单号');
  await desktop.waitForFunction(
    (count) =>
      window.__calls.filter(
        (call) =>
          call.method === 'get' && call.url.startsWith('/api/user/invoices?'),
      ).length > count,
    {},
    listCallsBefore,
  );
  const syncPosts = (await calls(desktop)).filter(
    (call) => call.method === 'post',
  );
  assert.equal(syncPosts.length, 1, 'double click submits exactly once');
  assert.equal(syncPosts[0].url, '/api/user/invoices/999/sync-payment-refs');
  assert.equal(syncPosts[0].skipErrorHandler, true);
  assert.deepEqual(await readRefs(desktop), afterRefs);
  assert.deepEqual(await readTablePaymentLabels(desktop), [
    '支付宝',
    '微信支付（Stripe）',
  ]);
  await assertNoNaN(desktop, 'desktop detail');

  await desktop.$eval(`${detailModalSelector} .semi-table-tbody`, (node) =>
    node.scrollIntoView({ block: 'center' }),
  );
  await desktop.evaluate(
    () => new Promise((resolve) => requestAnimationFrame(() => resolve())),
  );
  await assertInViewport(
    desktop,
    `${detailModalSelector} .semi-table-tbody tr[data-row-key="2"] .invoice-trade-refs`,
    'desktop',
  );
  const paymentCellSelector = `${detailModalSelector} .semi-table-tbody tr[data-row-key="2"] td:nth-child(6) .semi-tag`;
  await assertInViewport(desktop, paymentCellSelector, 'desktop');
  await desktop.screenshot({ path: desktopShot });

  // Warnings and synced count are both reported.
  await desktop.evaluate(() => {
    window.__syncMode = 'warnings';
  });
  await (
    await footerButton(desktop, '同步支付单号')
  ).evaluate((button) => button.click());
  await waitToast(desktop, '已成功同步 2 条支付单号');
  await waitToast(desktop, 'Stripe 渠道暂未返回 1 笔订单的支付机构单号');

  // Server error message is shown exactly once (interceptor bypassed).
  await desktop.evaluate(() => {
    window.__syncMode = 'error';
  });
  await (
    await footerButton(desktop, '同步支付单号')
  ).evaluate((button) => button.click());
  await waitToast(desktop, '上游支付查询超时');
  assert.equal(await countToast(desktop, '上游支付查询超时'), 1);
  assert.equal(await countToast(desktop, '同步支付单号失败'), 0);
  const errorPost = (await calls(desktop))
    .filter((call) => call.method === 'post')
    .at(-1);
  assert.equal(errorPost.skipErrorHandler, true);

  // A slow sync for #999 must not overwrite a newly opened #1000.
  await desktop.evaluate(() => {
    window.__syncMode = 'slow';
  });
  await (
    await footerButton(desktop, '同步支付单号')
  ).evaluate((button) => button.click());
  await (
    await footerButton(desktop, '关闭')
  ).evaluate((button) => button.click());
  await clickRowDetail(desktop, 1000, '详情');
  await desktop.waitForFunction(
    (selector) =>
      document.querySelector(selector)?.textContent.includes('#1000'),
    {},
    detailModalSelector,
  );
  // The stale request still completes (toast + list refresh) but must not
  // write its #999 snapshot into the #1000 detail.
  await waitToast(desktop, '已成功同步 3 条支付单号');
  await new Promise((resolve) => setTimeout(resolve, 300));
  const raceText = await detailText(desktop);
  assert.ok(raceText.includes('#1000'), 'detail still shows #1000');
  assert.ok(!raceText.includes('#999'), 'stale #999 result was discarded');
  assert.ok(!raceText.includes(WECHAT_TRADE_NO));
  await desktop.close();

  // ---- Mobile admin: card layout keeps refs and channel on one screen ----
  const mobile = await open({ width: 390, height: 844, label: 'mobile' });
  await assertNoNaN(mobile, 'mobile list');
  await clickRowDetail(mobile, 999, '详情');
  await waitRefs(mobile, beforeRefs);
  const mobileSync = await footerButton(mobile, '同步支付单号');
  assert.ok(
    await mobileSync.evaluate((node) => Boolean(node)),
    'mobile sync button visible',
  );
  await mobileSync.evaluate((button) => button.click());
  await waitRefs(mobile, afterRefs);
  await waitToast(mobile, '已成功同步 1 条支付单号');
  const cardLabels = await mobile.$$eval(
    `${detailModalSelector} .invoice-detail-item-card`,
    (cards) =>
      cards.map((card) =>
        [...card.querySelectorAll('.semi-tag')].map((tag) =>
          tag.textContent.trim(),
        ),
      ),
  );
  assert.deepEqual(
    cardLabels.map((labels) => labels[1]),
    ['支付宝', '微信支付（Stripe）'],
  );
  await assertNoNaN(mobile, 'mobile detail');
  const wechatCard = `${detailModalSelector} .invoice-detail-item-card:nth-child(2)`;
  await mobile.$eval(wechatCard, (node) =>
    node.scrollIntoView({ block: 'center' }),
  );
  await mobile.evaluate(
    () => new Promise((resolve) => requestAnimationFrame(() => resolve())),
  );
  await assertInViewport(mobile, wechatCard, 'mobile');
  const overflow = await mobile.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth,
  );
  assert.ok(
    overflow <= 0,
    `mobile has no horizontal page overflow (${overflow})`,
  );
  await mobile.screenshot({ path: mobileShot });
  await mobile.close();

  // ---- Regular user: 详情 is reachable, self endpoint, no sync button ----
  const userPage = await open({
    width: 1440,
    height: 900,
    role: 1,
    label: 'user',
  });
  await clickRowDetail(userPage, 999, '详情');
  await waitRefs(userPage, beforeRefs);
  assert.ok(
    (await calls(userPage)).some(
      (call) =>
        call.method === 'get' && call.url === '/api/user/invoices/self/999',
    ),
    'user detail uses the self endpoint',
  );
  assert.equal(
    await (
      await footerButton(userPage, '同步支付单号')
    ).evaluate((node) => Boolean(node)),
    false,
    'regular users cannot sync payment references',
  );
  await userPage.close();

  // ---- English: localized labels use Western punctuation ----
  const english = await open({
    width: 1440,
    height: 900,
    lang: 'en',
    label: 'en',
  });
  await clickRowDetail(english, 999, 'Details');
  await waitRefs(english, [
    [
      `Alipay transaction no.: ${ALIPAY_TRADE_NO}`,
      `Merchant order no.: ${ALIPAY_MERCHANT_NO}`,
      'Platform order no.: QA-ORDER-001',
    ],
    [
      `Stripe payment ID: ${STRIPE_PAYMENT_ID}`,
      'Platform order no.: QA-ORDER-002',
    ],
  ]);
  assert.deepEqual(await readTablePaymentLabels(english), [
    'Alipay',
    'WeChat Pay (Stripe)',
  ]);
  assert.ok(
    await (
      await footerButton(english, 'Sync payment references')
    ).evaluate((node) => Boolean(node)),
    'English sync button label',
  );
  await english.close();

  assert.equal(errors.length, 0, `browser errors:\n${errors.join('\n')}`);
  console.log(
    JSON.stringify(
      {
        result: 'PASS',
        screenshots: { desktop: desktopShot, mobile: mobileShot },
        consoleErrors: errors.length,
      },
      null,
      2,
    ),
  );
} finally {
  await browser?.close();
  await server?.close();
  await rm(fixtureDir, { recursive: true, force: true });
}
