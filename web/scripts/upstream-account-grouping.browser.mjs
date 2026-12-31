import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import puppeteer from 'puppeteer-core';
import { startBuiltPreview } from './built-preview.mjs';

// Self-contained acceptance for upstream account grouping, independent balance
// alert thresholds and the four-tier ordering. Run after `bun run build`.
// Every API response is an isolated fixture; nothing reaches a real backend.
// Screenshots go to UPSTREAM_ACCOUNT_SCREENSHOTS (defaults to a temp dir).
const previewServer = process.env.UPSTREAM_ACCOUNT_TEST_URL
  ? null
  : await startBuiltPreview();
const base = (
  process.env.UPSTREAM_ACCOUNT_TEST_URL || previewServer.base
).replace(/\/$/, '');
const shots =
  process.env.UPSTREAM_ACCOUNT_SCREENSHOTS ||
  path.join(os.tmpdir(), 'upstream-account-grouping');
await fs.mkdir(shots, { recursive: true });

const DESKTOP = { width: 1440, height: 900 };
const MOBILE = { width: 390, height: 844 };
const ROUTE = '/console/upstream-accounts';

const browser = await puppeteer.launch({
  executablePath:
    process.env.CHROME_PATH ||
    process.env.PUPPETEER_EXECUTABLE_PATH ||
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  headless: true,
  args: process.env.CI ? ['--no-sandbox'] : [],
});

const status = {
  system_name: '元衡',
  footer_html: '',
  logo: '',
  chats: '[]',
  server_address: base,
  quota_per_unit: 500000,
  price: 1,
  usd_exchange_rate: 7.3,
  quota_display_type: 'USD',
  setup: true,
};

const now = 1796400000;
const synced = {
  account_type: 'newapi',
  user_id: 1,
  enabled: true,
  status: 'ready',
  resource_display_mode: 'both',
  balance_alert_threshold_usd: null,
  access_token_masked: 'sk-****abcd',
  last_success_at: now,
  snapshot_count: 4,
  baseline_ready: true,
  wallet_used_total_usd: 12,
  has_subscription_data: false,
  subscription_remaining_quota_usd: 0,
  subscription_used_quota_usd: 0,
  subscription_earliest_expire_at: 0,
};

let accounts = [
  {
    ...synced,
    id: 1,
    name: '主力-A',
    base_url: 'https://main-a.example.com',
    group_name: '主力线路',
    wallet_balance_usd: 80,
    balance_alert_threshold_usd: 200,
    resource_display_mode: 'wallet',
    last_synced_at: now + 100,
  },
  {
    ...synced,
    id: 2,
    name: '中转-低额',
    base_url: 'https://relay-low.example.com',
    group_name: '备用中转',
    wallet_balance_usd: 12.5,
    remote_display: { quota_display_type: 'CNY', usd_exchange_rate: 7.3 },
    resource_display_mode: 'both',
    has_subscription_data: false,
    last_synced_at: now + 200,
  },
  {
    ...synced,
    id: 3,
    name: '主力-告急',
    base_url: 'https://main-critical.example.com',
    group_name: '主力线路',
    wallet_balance_usd: 4.2,
    resource_display_mode: 'wallet',
    last_synced_at: now + 300,
  },
  {
    ...synced,
    id: 4,
    name: '备用-小号',
    base_url: 'https://backup-small.example.com',
    group_name: '备用中转',
    wallet_balance_usd: 18,
    balance_alert_threshold_usd: 10,
    resource_display_mode: 'wallet',
    last_synced_at: now + 400,
  },
  {
    ...synced,
    id: 5,
    name: '大额-直连',
    base_url: 'https://direct-big.example.com',
    group_name: '',
    wallet_balance_usd: 320,
    resource_display_mode: 'both',
    has_subscription_data: true,
    subscription_remaining_quota_usd: 120,
    subscription_used_quota_usd: 30,
    subscription_earliest_expire_at: now + 45 * 86400,
    last_synced_at: now + 50,
  },
  {
    ...synced,
    id: 6,
    name: '纯订阅包月',
    base_url: 'https://monthly.example.com',
    group_name: '包月池',
    resource_display_mode: 'subscription',
    wallet_balance_usd: 0,
    has_subscription_data: true,
    subscription_remaining_quota_usd: 60,
    subscription_used_quota_usd: 40,
    subscription_earliest_expire_at: now + 30 * 86400,
    last_synced_at: now + 500,
  },
  {
    ...synced,
    id: 7,
    name: '同步异常号',
    base_url: 'https://broken.example.com',
    group_name: '备用中转',
    status: 'failed',
    error_message: '远端 502',
    wallet_balance_usd: 0,
    resource_display_mode: 'both',
    has_subscription_data: false,
    last_synced_at: now + 600,
  },
  {
    ...synced,
    id: 8,
    name: '已停用旧号',
    base_url: 'https://retired.example.com',
    group_name: '备用中转',
    enabled: false,
    status: 'disabled',
    wallet_balance_usd: 0,
    resource_display_mode: 'both',
    has_subscription_data: false,
    last_synced_at: now + 700,
  },
];

const initialAccounts = structuredClone(accounts);
let settings = { default_balance_alert_threshold_usd: 50 };
let holdSettingsGet = null;
let holdMonthlyTrend = null;
const trendRequests = [];
const accountPuts = [];
const settingsPuts = [];
const pageErrors = [];
const consoleErrors = [];

async function handle(request) {
  const url = new URL(request.url());
  const method = request.method();
  const p = url.pathname;
  const json = (body, statusCode = 200) =>
    request.respond({
      status: statusCode,
      contentType: 'application/json',
      body: JSON.stringify(body),
    });
  const ok = (data) => json({ success: true, message: '', data });

  if (p === '/api/status') return ok(status);
  if (p === '/api/user/self')
    return ok({
      id: 1,
      username: 'admin-fixture',
      role: 100,
      group: 'default',
      permissions: {},
      setting: '{}',
    });
  if (p === '/api/notice') return ok('');
  if (p === '/api/user/retirement_notices') return ok([]);
  if (p === '/api/models/retirements/pending') return ok(0);
  if (p === '/api/upstream_accounts/settings') {
    if (method === 'PUT') {
      const body = JSON.parse(request.postData());
      settingsPuts.push(body);
      settings = { ...settings, ...body };
      return ok(settings);
    }
    const snapshot = { ...settings };
    if (holdSettingsGet) await holdSettingsGet.promise;
    return ok(snapshot);
  }
  if (p === '/api/upstream_accounts/unconfigured') {
    return ok({ channel_scope: 'all', items: [], ignored: [] });
  }
  if (p === '/api/upstream_accounts' && method === 'GET') return ok(accounts);
  if (p === '/api/upstream_accounts/2/sync' && method === 'POST')
    return ok(accounts.find((item) => item.id === 2));
  if (p === '/api/upstream_accounts/sync_all' && method === 'POST')
    return ok(accounts);
  const trend = p.match(/^\/api\/upstream_accounts\/(\d+)\/trend$/);
  if (trend) {
    const id = Number(trend[1]);
    trendRequests.push(id);
    if (id === 6 && holdMonthlyTrend) await holdMonthlyTrend;
    const account = accounts.find((item) => item.id === id);
    return ok({
      account,
      subscriptions: account.has_subscription_data
        ? [
            {
              subscription_id: id * 10 + 1,
              plan_id: id === 5 ? 2 : 3,
              status: 'active',
              has_unlimited: false,
              remaining_quota_usd: account.subscription_remaining_quota_usd,
              used_quota_usd: account.subscription_used_quota_usd,
              total_quota_usd:
                account.subscription_remaining_quota_usd +
                account.subscription_used_quota_usd,
              start_time: now - 86400,
              end_time: account.subscription_earliest_expire_at,
            },
          ]
        : [],
    });
  }
  const single = p.match(/^\/api\/upstream_accounts\/(\d+)$/);
  if (single && method === 'PUT') {
    const id = Number(single[1]);
    const body = JSON.parse(request.postData());
    accountPuts.push({ id, body });
    accounts = accounts.map((item) =>
      item.id === id
        ? {
            ...item,
            name: body.name,
            remark: body.remark,
            enabled: body.enabled,
            resource_display_mode: body.resource_display_mode,
            group_name: body.group_name,
            balance_alert_threshold_usd: body.balance_alert_threshold_usd,
          }
        : item,
    );
    return ok(accounts.find((item) => item.id === id));
  }
  if (p === '/api/crs/overview')
    return json({ success: true, sites: [], aggregate: null, observer: null });
  if (p === '/api/cpa/overview')
    return json({ success: true, sites: [], accounts: [] });
  if (p === '/api/crs/accounts')
    return json({ success: true, data: [], total: 0 });
  if (p === '/api/ticket/unread') return ok({ count: 0 });
  if (p === '/api/admin/ticket/unread')
    return ok({
      count: 0,
      pending_count: 0,
      partner_pending_count: 0,
      desktop_feedback_pending_count: 0,
    });
  if (p === '/api/user/aff-withdrawals' || p === '/api/user/invoices')
    return ok({ items: [], total: 0 });
  return ok({});
}

async function open(viewport, { seedPrefs, language = 'zh-CN' } = {}) {
  const page = await browser.newPage();
  await page.setViewport(viewport);
  page.setDefaultTimeout(15000);
  page.on('pageerror', (error) => pageErrors.push(error.message));
  page.on('console', (message) => {
    if (message.type() === 'error') consoleErrors.push(message.text());
  });
  await page.evaluateOnNewDocument(
    (status, seedPrefs, language) => {
      localStorage.setItem('site-language', language);
      localStorage.setItem('i18nextLng', language);
      localStorage.setItem('status', JSON.stringify(status));
      localStorage.setItem(
        'user',
        JSON.stringify({
          id: 1,
          username: 'admin',
          role: 100,
          group: 'default',
        }),
      );
      localStorage.setItem('newapi:user-onboarding:regular:v1:user:1', 'done');
      localStorage.setItem('newapi:user-onboarding:admin:v1:user:1', 'done');
      localStorage.setItem('theme-mode', 'light');
      if (seedPrefs !== undefined && !sessionStorage.getItem('prefs-seeded')) {
        sessionStorage.setItem('prefs-seeded', '1');
        if (seedPrefs === null)
          localStorage.removeItem('upstreamAccountsViewPrefs');
        else localStorage.setItem('upstreamAccountsViewPrefs', seedPrefs);
      }
    },
    status,
    seedPrefs,
    language,
  );
  await page.setRequestInterception(true);
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (url.origin !== base) return request.respond({ status: 204, body: '' });
    if (!url.pathname.startsWith('/api/')) return request.continue();
    return handle(request);
  });
  await page.goto(`${base}${ROUTE}`, { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('[data-upstream-account-card]');
  return page;
}

const settle = (page) =>
  page.evaluate(
    () =>
      new Promise((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(resolve)),
      ),
  );

const cardNames = (page) =>
  page.$$eval('[data-upstream-account-card]', (cards) =>
    cards.map((card) => card.getAttribute('data-upstream-account-name')),
  );

const bannerText = (page) =>
  page
    .$eval('[data-testid="upstream-account-alert-banner"]', (el) =>
      el.innerText.replace(/\s+/g, ' ').trim(),
    )
    .catch(() => '');

async function clickButton(page, text, scope = 'body') {
  const handle = await page.waitForFunction(
    (text, scope) =>
      [...document.querySelectorAll(`${scope} button`)].find(
        (button) =>
          button.getClientRects().length &&
          !button.disabled &&
          button.textContent.replace(/\s+/g, '').trim() === text,
      ),
    {},
    text.replace(/\s+/g, ''),
    scope,
  );
  await handle.asElement().click();
}

async function clickRadio(page, text) {
  const handle = await page.waitForFunction(
    (text) =>
      [...document.querySelectorAll('.semi-radio')].find(
        (radio) =>
          radio.getClientRects().length &&
          radio.textContent.replace(/\s+/g, '').trim() === text,
      ),
    {},
    text,
  );
  await handle.asElement().click();
  await page.waitForFunction(
    (text) =>
      [...document.querySelectorAll('.semi-radio-checked')].some(
        (radio) => radio.textContent.replace(/\s+/g, '').trim() === text,
      ),
    {},
    text,
  );
  await settle(page);
}

async function waitForCards(page, count) {
  await page.waitForFunction(
    (count) =>
      document.querySelectorAll('[data-upstream-account-card]').length ===
      count,
    {},
    count,
  );
  await settle(page);
}

async function assertNoHorizontalOverflow(page, label) {
  const metrics = await page.evaluate(() => ({
    doc: [
      document.documentElement.scrollWidth,
      document.documentElement.clientWidth,
    ],
    body: [document.body.scrollWidth, document.body.clientWidth],
  }));
  assert.ok(
    metrics.doc[0] <= metrics.doc[1],
    `${label}: documentElement overflow ${metrics.doc.join(' > ')}`,
  );
  assert.ok(
    metrics.body[0] <= metrics.body[1],
    `${label}: body overflow ${metrics.body.join(' > ')}`,
  );
}

// 顶栏为固定定位，滚动时预留顶栏高度，保证目标区域完整可见。
// closestSelector 用于滚动到目标的外层容器（例如整张账户卡片）。
async function scrollIntoView(page, selector, closestSelector = '') {
  await page.$eval(
    selector,
    (el, closestSelector) => {
      const target = (closestSelector && el.closest(closestSelector)) || el;
      const header = document.querySelector('header');
      const offset = (header?.getBoundingClientRect().height || 64) + 12;
      target.style.scrollMarginTop = `${offset}px`;
      target.scrollIntoView({ block: 'start', inline: 'nearest' });
    },
    closestSelector,
  );
  await settle(page);
}

// 「全部同步」「新建」全页只允许出现一处：桌面端并入顶部页签栏，移动端位于列表上方。
// 同时统计主内容区内以文本直接渲染「上游账户」的可见元素，页签自身计 1 个。
async function walletActionsLayout(page) {
  return page.evaluate(() => {
    const visible = (el) => !!el && el.getClientRects().length > 0;
    const box = (el) => {
      if (!visible(el)) return null;
      const r = el.getBoundingClientRect();
      return {
        top: Math.round(r.top),
        bottom: Math.round(r.bottom),
        left: Math.round(r.left),
        right: Math.round(r.right),
        cy: Math.round((r.top + r.height / 2) * 10) / 10,
      };
    };
    const tabsRoot = document.querySelector('.semi-tabs');
    const tabsBar = tabsRoot?.querySelector('.semi-tabs-bar');
    const tabs = [...(tabsBar?.querySelectorAll('.semi-tabs-tab') || [])];
    const walletTab = tabs.find((el) => el.textContent.trim() === '上游账户');
    const actions = [
      ...document.querySelectorAll('[data-testid="upstream-account-actions"]'),
    ].filter(visible);
    const buttons = [...document.querySelectorAll('button')].filter(visible);
    const byText = (text) =>
      buttons.filter((b) => b.textContent.replace(/\s+/g, '') === text);
    const syncButtons = byText('全部同步');
    const createButtons = byText('新建');
    const titleNodes = [...(tabsRoot?.querySelectorAll('*') || [])].filter(
      (el) =>
        visible(el) &&
        [...el.childNodes].some(
          (node) =>
            node.nodeType === Node.TEXT_NODE &&
            node.textContent.trim() === '上游账户',
        ),
    );
    const walletCard = document
      .querySelector('[data-testid="upstream-account-toolbar"]')
      ?.closest('.semi-card');
    return {
      viewport: window.innerWidth,
      actionsCount: actions.length,
      syncCount: syncButtons.length,
      createCount: createButtons.length,
      inTabBar: actions.length === 1 && !!tabsBar?.contains(actions[0]),
      tabBarExtra: [
        ...(tabsBar?.querySelectorAll('.semi-tabs-bar-extra') || []),
      ].filter(visible).length,
      titleCount: titleNodes.length,
      cardHeaders: [
        ...(tabsRoot?.querySelectorAll('.semi-card-header') || []),
      ].filter(visible).length,
      tab: box(walletTab),
      tabs: tabs.map(box),
      tabsBar: tabsBar
        ? {
            ...box(tabsBar),
            scrollWidth: tabsBar.scrollWidth,
            clientWidth: tabsBar.clientWidth,
          }
        : null,
      sync: box(syncButtons[0]),
      create: box(createButtons[0]),
      card: box(walletCard),
      toolbar: box(
        document.querySelector('[data-testid="upstream-account-toolbar"]'),
      ),
    };
  });
}

function assertSingleWalletActions(layout, label) {
  const dump = JSON.stringify(layout);
  assert.equal(layout.actionsCount, 1, `${label}: one action group ${dump}`);
  assert.equal(layout.syncCount, 1, `${label}: one 全部同步 button ${dump}`);
  assert.equal(layout.createCount, 1, `${label}: one 新建 button ${dump}`);
  assert.equal(
    layout.titleCount,
    1,
    `${label}: 「上游账户」 only appears as the tab ${dump}`,
  );
  assert.equal(layout.cardHeaders, 0, `${label}: no card header row ${dump}`);
}

async function clickTab(page, text) {
  const handle = await page.waitForFunction(
    (text) =>
      [...document.querySelectorAll('.semi-tabs-bar .semi-tabs-tab')].find(
        (tab) => tab.textContent.trim() === text,
      ),
    {},
    text,
  );
  await handle.asElement().click();
  await page.waitForFunction(
    (text) =>
      document
        .querySelector('.semi-tabs-bar .semi-tabs-tab-active')
        ?.textContent.trim() === text,
    {},
    text,
  );
  await settle(page);
}

// 桌面端关键布局截图回到页面顶部，完整呈现页头卡片、页签栏操作与工具栏
async function scrollToPageTop(page) {
  await page.evaluate(() => {
    for (const el of [
      document.scrollingElement,
      ...document.querySelectorAll('*'),
    ])
      if (el && el.scrollTop > 0) el.scrollTop = 0;
  });
  await settle(page);
}

async function shoot(page, name) {
  const file = path.join(shots, `${name}.png`);
  await page.screenshot({ path: file });
  const { size } = await fs.stat(file);
  assert.ok(size > 10_000, `${name}.png looks empty (${size} bytes)`);
  return { file, size };
}

async function waitForSideSheet(page, title) {
  await page.waitForFunction(
    (title) =>
      [...document.querySelectorAll('.semi-sidesheet')].some(
        (sheet) =>
          sheet.getClientRects().length &&
          sheet
            .querySelector('.semi-sidesheet-title')
            ?.textContent.includes(title),
      ),
    {},
    title,
  );
  // 等待抽屉动画结束，避免点击落在过渡中的元素上
  await new Promise((resolve) => setTimeout(resolve, 350));
}

async function closeSideSheets(page) {
  await page.evaluate(() => {
    const close = [...document.querySelectorAll('.semi-sidesheet-close')].find(
      (el) => el.getClientRects().length,
    );
    close?.click();
  });
  await page.waitForFunction(
    () =>
      ![...document.querySelectorAll('.semi-sidesheet-inner')].some(
        (el) => el.getClientRects().length,
      ),
  );
  await new Promise((resolve) => setTimeout(resolve, 300));
}

async function chooseOption(page, triggerSelector, matcher, search) {
  await page.click(triggerSelector);
  if (search !== undefined) await page.keyboard.type(search);
  await page.waitForSelector('.semi-select-option');
  const clicked = await page.evaluate((matcher) => {
    const option = [...document.querySelectorAll('.semi-select-option')].find(
      (el) => el.getClientRects().length && el.textContent.includes(matcher),
    );
    if (!option) return false;
    option.click();
    return true;
  }, matcher);
  assert.ok(clicked, `option ${matcher}`);
  await settle(page);
}

async function optionLabels(page, triggerSelector) {
  await page.click(triggerSelector);
  await page.waitForSelector('.semi-select-option');
  const labels = await page.$$eval('.semi-select-option', (options) =>
    options
      .filter((el) => el.getClientRects().length)
      .map((el) => el.textContent.trim()),
  );
  await page.keyboard.press('Escape');
  await settle(page);
  return labels;
}

async function openEdit(page, id, name) {
  await page.click(
    `[data-upstream-account-card="${id}"] button[aria-label="编辑账户"]`,
  );
  await waitForSideSheet(page, '编辑账户');
  await page.waitForFunction(
    (name) =>
      [...document.querySelectorAll('.semi-sidesheet input')].some(
        (input) => input.value === name,
      ),
    {},
    name,
  );
}

const THRESHOLD_INPUT =
  '[data-testid="upstream-account-threshold-field"] input';
const GROUP_SELECT =
  '[data-testid="upstream-account-group-field"] .semi-select';

async function setThreshold(page, value) {
  await page.click(THRESHOLD_INPUT, { clickCount: 3 });
  await page.keyboard.down('Meta');
  await page.keyboard.press('KeyA');
  await page.keyboard.up('Meta');
  await page.keyboard.press('Backspace');
  if (value !== '') await page.keyboard.type(value);
  await page.waitForFunction(
    (selector, value) => document.querySelector(selector)?.value === value,
    {},
    THRESHOLD_INPUT,
    value,
  );
  await settle(page);
}

async function saveEdit(page, expectedPuts) {
  await clickButton(page, '保存账户', '.semi-sidesheet');
  await page.waitForFunction(
    () =>
      ![...document.querySelectorAll('.semi-sidesheet-inner')].some(
        (el) => el.getClientRects().length,
      ),
  );
  assert.equal(accountPuts.length, expectedPuts, 'account PUT count');
  await new Promise((resolve) => setTimeout(resolve, 300));
  return accountPuts.at(-1);
}

const expectedFlat = [
  '主力-告急',
  '中转-低额',
  '主力-A',
  '备用-小号',
  '大额-直连',
  '同步异常号',
  '纯订阅包月',
  '已停用旧号',
];

const screenshots = [];

try {
  // ── 桌面端：默认平铺视图与四层排序 ──
  // 非法偏好必须被白名单拦截，回落为平铺 + 余额升序
  const desktop = await open(DESKTOP, {
    seedPrefs: JSON.stringify({ viewMode: 'table', sortBy: '__proto__' }),
  });
  await waitForCards(desktop, 8);
  assert.deepEqual(await cardNames(desktop), expectedFlat, 'default order');
  assert.ok(
    (await bannerText(desktop)).includes('3 个账户低于余额警戒线'),
    `banner: ${await bannerText(desktop)}`,
  );
  assert.equal(
    await desktop.$eval(
      '[data-testid="upstream-account-sort"]',
      (el) => el.textContent,
    ),
    '余额 ↑ 少',
  );
  assert.ok(
    await desktop.evaluate(() =>
      [...document.querySelectorAll('.semi-radio-checked')].some((el) =>
        el.textContent.includes('平铺'),
      ),
    ),
    'flat view selected by default',
  );
  // 默认「同时显示钱包和订阅」但未配置订阅数据的账户不得展示空白订阅占位块；有订阅数据时正常展示
  for (const id of [2, 7, 8]) {
    const text = await desktop.$eval(
      `[data-upstream-account-card="${id}"]`,
      (el) => el.innerText,
    );
    assert.ok(
      !text.includes('订阅剩余'),
      `card ${id} hides empty subscription`,
    );
    assert.ok(
      !text.includes('未获取到订阅数据'),
      `card ${id} hides empty text`,
    );
    assert.ok(!text.includes('未获取'), `card ${id} hides unfetched badge`);
  }
  const cnyCard = await desktop.$eval(
    '[data-upstream-account-card="2"]',
    (el) => el.innerText,
  );
  for (const value of ['¥91.25', '¥87.60', '¥365.00']) {
    assert.ok(cnyCard.includes(value), cnyCard);
  }
  assert.ok(!cnyCard.includes('$12.500'), cnyCard);
  const bothWithSubText = await desktop.$eval(
    '[data-upstream-account-card="5"]',
    (el) => el.innerText,
  );
  assert.ok(bothWithSubText.includes('钱包余额'), 'card 5 shows wallet');
  assert.ok(bothWithSubText.includes('订阅剩余'), 'card 5 shows subscription');
  assert.ok(bothWithSubText.includes('$120.000'), 'card 5 subscription amount');

  // 纯订阅与已停用账户不得被误判为低余额
  for (const id of [6, 7, 8]) {
    const text = await desktop.$eval(
      `[data-upstream-account-card="${id}"]`,
      (el) => el.innerText,
    );
    assert.ok(!text.includes('低于警戒线'), `card ${id} not below threshold`);
    assert.ok(!text.includes('告急'), `card ${id} not critical`);
  }
  const mainAText = await desktop.$eval(
    '[data-upstream-account-card="1"]',
    (el) => el.innerText,
  );
  assert.ok(mainAText.includes('警戒线 $200.000'), 'independent threshold');
  assert.ok(mainAText.includes('低于警戒线'), 'main-A below threshold');
  // 风险色调使用主题内可用的 Semi 令牌：告急为危险色、低于警戒线为警告色、正常为成功色
  for (const [id, tone, value] of [
    [3, 'danger', '$4.200'],
    [2, 'warning', '¥91.25'],
    [1, 'warning', '$80.000'],
    [4, 'success', '$18.000'],
  ]) {
    assert.equal(
      await desktop.$eval(
        `[data-upstream-account-card="${id}"] .text-semi-color-${tone}`,
        (el) => el.textContent,
      ),
      value,
      `card ${id} ${tone} tone`,
    );
  }
  const criticalColor = await desktop.$eval(
    '[data-upstream-account-card="3"] .text-semi-color-danger',
    (el) => getComputedStyle(el).color,
  );
  assert.notEqual(
    criticalColor,
    await desktop.$eval(
      '[data-upstream-account-card="5"] .text-2xl',
      (el) => getComputedStyle(el).color,
    ),
    'critical balance is visibly coloured',
  );
  await assertNoHorizontalOverflow(desktop, 'desktop flat');

  // ── 桌面端：全部同步 / 新建 位于页签栏右侧，与「上游账户」页签同行居中 ──
  const desktopLayout = await walletActionsLayout(desktop);
  const desktopDump = JSON.stringify(desktopLayout);
  assertSingleWalletActions(desktopLayout, 'desktop');
  assert.ok(desktopLayout.inTabBar, `actions live in tab bar ${desktopDump}`);
  assert.equal(desktopLayout.tabBarExtra, 1, desktopDump);
  for (const key of ['sync', 'create']) {
    const button = desktopLayout[key];
    assert.ok(
      Math.abs(button.cy - desktopLayout.tab.cy) <= 3,
      `${key} vertically centred with the tab ${desktopDump}`,
    );
    assert.ok(
      button.left > desktopLayout.tabs.at(-1).right,
      `${key} sits right of every tab ${desktopDump}`,
    );
    assert.ok(
      button.top >= desktopLayout.tabsBar.top &&
        button.bottom <= desktopLayout.tabsBar.bottom &&
        button.right <= desktopLayout.tabsBar.right,
      `${key} inside the tab bar ${desktopDump}`,
    );
  }
  assert.ok(
    desktopLayout.sync.right <= desktopLayout.create.left,
    `全部同步 before 新建 ${desktopDump}`,
  );
  assert.ok(
    desktopLayout.toolbar.top - desktopLayout.tabsBar.bottom <= 48,
    `compact gap between tab bar and toolbar ${desktopDump}`,
  );
  await scrollToPageTop(desktop);
  screenshots.push(await shoot(desktop, 'upstream-accounts-desktop-flat'));

  // 新建：页签栏按钮打开新建抽屉
  await clickButton(
    desktop,
    '新建',
    '[data-testid="upstream-account-actions"]',
  );
  await waitForSideSheet(desktop, '新建账户');
  await closeSideSheets(desktop);

  // 切到 OpenRouter 时按钮隐藏，切回上游账户重新出现
  await clickTab(desktop, 'OpenRouter');
  const openRouterLayout = await walletActionsLayout(desktop);
  assert.equal(
    openRouterLayout.actionsCount,
    0,
    `actions hidden on OpenRouter ${JSON.stringify(openRouterLayout)}`,
  );
  assert.equal(openRouterLayout.syncCount, 0, 'no 全部同步 on OpenRouter');
  assert.equal(openRouterLayout.tabBarExtra, 0, 'no tab bar extra content');
  await assertNoHorizontalOverflow(desktop, 'desktop openrouter tab');
  await clickTab(desktop, '上游账户');
  await waitForCards(desktop, 8);
  const backLayout = await walletActionsLayout(desktop);
  assertSingleWalletActions(backLayout, 'desktop back to wallet');
  assert.ok(backLayout.inTabBar, 'actions back in tab bar');

  // 仅看预警 ⇄ 查看全部
  await clickButton(desktop, '仅看预警');
  await waitForCards(desktop, 3);
  assert.deepEqual(await cardNames(desktop), expectedFlat.slice(0, 3));
  await clickButton(desktop, '查看全部');
  await waitForCards(desktop, 8);

  // ── 详情抽屉：不崩溃，展示分组与有效警戒线 ──
  await clickButton(desktop, '详情', '[data-upstream-account-card="1"]');
  await waitForSideSheet(desktop, '主力-A');
  await desktop.waitForSelector('[data-testid="upstream-account-detail"]');
  const detailA = await desktop.$eval(
    '[data-testid="upstream-account-detail"]',
    (el) => el.innerText,
  );
  assert.equal(
    await desktop.$eval('[data-testid="upstream-account-detail-group"]', (el) =>
      el.textContent.trim(),
    ),
    '主力线路',
  );
  assert.ok(detailA.includes('自定义警戒线 $200.000'), detailA);
  assert.ok(detailA.includes('$80.000'), 'wallet value');
  assert.equal(
    await desktop.$eval(
      '[data-testid="upstream-account-detail"] .text-semi-color-warning',
      (el) => el.textContent,
    ),
    '$80.000',
    'warning tone on wallet summary',
  );
  await closeSideSheets(desktop);

  await clickButton(desktop, '详情', '[data-upstream-account-card="7"]');
  await waitForSideSheet(desktop, '同步异常号');
  const detailFailed = await desktop.$eval(
    '[data-testid="upstream-account-detail"]',
    (el) => el.innerText,
  );
  assert.ok(detailFailed.includes('--'), 'failed wallet shows --');
  assert.ok(detailFailed.includes('继承全局 $50.000'), detailFailed);
  assert.ok(
    !detailFailed.includes('订阅明细') &&
      !detailFailed.includes('未获取到订阅数据') &&
      !detailFailed.includes('订阅剩余'),
    `failed both without subscription hides subscription detail: ${detailFailed}`,
  );
  await closeSideSheets(desktop);

  // 让纯订阅账户的明细晚于新打开的账户返回。
  let releaseMonthlyTrend;
  holdMonthlyTrend = new Promise((resolve) => (releaseMonthlyTrend = resolve));
  await clickButton(desktop, '详情', '[data-upstream-account-card="6"]');
  await waitForSideSheet(desktop, '纯订阅包月');
  assert.deepEqual(trendRequests, [6]);
  await closeSideSheets(desktop);

  await clickButton(desktop, '详情', '[data-upstream-account-card="2"]');
  await waitForSideSheet(desktop, '中转-低额');
  const detailBothNoSub = await desktop.$eval(
    '[data-testid="upstream-account-detail"]',
    (el) => el.innerText,
  );
  for (const value of ['¥91.25', '¥87.60', '继承全局 ¥365.00']) {
    assert.ok(detailBothNoSub.includes(value), detailBothNoSub);
  }
  assert.ok(
    !detailBothNoSub.includes('订阅明细') &&
      !detailBothNoSub.includes('未获取到订阅数据') &&
      !detailBothNoSub.includes('订阅剩余'),
    `normal both without subscription hides subscription detail: ${detailBothNoSub}`,
  );
  assert.equal(
    await desktop.$('.semi-sidesheet .semi-spin-wrapper'),
    null,
    'wallet summary never waits for the previous account',
  );
  await closeSideSheets(desktop);

  await clickButton(desktop, '详情', '[data-upstream-account-card="5"]');
  await waitForSideSheet(desktop, '大额-直连');
  assert.equal(
    await desktop.$eval('[data-testid="upstream-account-detail-group"]', (el) =>
      el.textContent.trim(),
    ),
    '未分组',
  );
  await desktop.waitForFunction(() =>
    document
      .querySelector('[data-testid="upstream-account-detail"]')
      ?.innerText.includes('订阅 #51'),
  );
  const monthlyResponse = desktop.waitForResponse((response) =>
    response.url().includes('/api/upstream_accounts/6/trend'),
  );
  releaseMonthlyTrend();
  await (await monthlyResponse).text();
  await settle(desktop);
  const detailBothWithSub = await desktop.$eval(
    '[data-testid="upstream-account-detail"]',
    (el) => el.innerText,
  );
  assert.ok(detailBothWithSub.includes('订阅剩余'), detailBothWithSub);
  assert.ok(detailBothWithSub.includes('$120.000'), detailBothWithSub);
  assert.ok(detailBothWithSub.includes('订阅明细'), detailBothWithSub);
  assert.ok(detailBothWithSub.includes('订阅 #51'), detailBothWithSub);
  assert.ok(!detailBothWithSub.includes('订阅 #61'), detailBothWithSub);
  assert.deepEqual(trendRequests, [6, 5]);
  await closeSideSheets(desktop);

  // ── 按分组视图：跨组预警置顶区 + 其余分组不重复 ──
  await clickRadio(desktop, '按分组');
  await desktop.waitForSelector('[data-upstream-section]');
  await settle(desktop);
  const sections = await desktop.$$eval('[data-upstream-section]', (nodes) =>
    nodes.map((node) => ({
      type: node.getAttribute('data-upstream-section'),
      name: node.getAttribute('data-upstream-section-name'),
      title: node.querySelector('h6')?.textContent.trim(),
      count: node
        .querySelector('[data-upstream-section-count]')
        ?.textContent.trim(),
      cards: [...node.querySelectorAll('[data-upstream-account-card]')].map(
        (card) => ({
          name: card.getAttribute('data-upstream-account-name'),
          group:
            card
              .querySelector('[data-upstream-account-group]')
              ?.getAttribute('data-upstream-account-group') || '',
        }),
      ),
    })),
  );
  assert.equal(sections[0].type, 'alert');
  assert.equal(sections[0].title, '低于警戒线');
  assert.equal(sections[0].count, '3');
  assert.deepEqual(sections[0].cards, [
    { name: '主力-告急', group: '主力线路' },
    { name: '中转-低额', group: '备用中转' },
    { name: '主力-A', group: '主力线路' },
  ]);
  const groupSections = sections.filter((section) => section.type === 'group');
  assert.deepEqual(
    groupSections.map((section) => section.name),
    ['包月池', '备用中转'].sort((a, b) => a.localeCompare(b, 'zh-CN')),
  );
  assert.deepEqual(
    groupSections
      .find((section) => section.name === '备用中转')
      .cards.map((card) => card.name),
    ['备用-小号', '同步异常号', '已停用旧号'],
  );
  assert.equal(sections.at(-1).type, 'ungrouped');
  assert.equal(sections.at(-1).title, '未分组');
  assert.deepEqual(
    sections.at(-1).cards.map((card) => card.name),
    ['大额-直连'],
  );
  for (const section of sections)
    assert.equal(
      Number(section.count),
      section.cards.length,
      `${section.title} count badge`,
    );
  const allNames = sections.flatMap((section) =>
    section.cards.map((card) => card.name),
  );
  assert.equal(allNames.length, 8, 'no account duplicated or lost');
  assert.equal(new Set(allNames).size, 8);
  assert.deepEqual(
    JSON.parse(
      await desktop.evaluate(() =>
        localStorage.getItem('upstreamAccountsViewPrefs'),
      ),
    ),
    { viewMode: 'grouped', sortBy: 'balance_asc' },
  );
  await assertNoHorizontalOverflow(desktop, 'desktop grouped');
  assertSingleWalletActions(
    await walletActionsLayout(desktop),
    'desktop grouped',
  );
  await scrollToPageTop(desktop);
  screenshots.push(await shoot(desktop, 'upstream-accounts-desktop-grouped'));

  // ── 编辑抽屉 1：选择已有分组 + 清空独立警戒线 → 发送 null ──
  await openEdit(desktop, 4, '备用-小号');
  assert.equal(await desktop.$eval(THRESHOLD_INPUT, (el) => el.value), '10');
  const groupLabels = await optionLabels(desktop, GROUP_SELECT);
  for (const name of ['主力线路', '备用中转', '包月池'])
    assert.ok(groupLabels.includes(name), `group option ${name}`);
  await chooseOption(desktop, GROUP_SELECT, '主力线路');
  await desktop.waitForFunction(
    (selector) =>
      document.querySelector(selector)?.textContent.includes('主力线路'),
    {},
    GROUP_SELECT,
  );
  await setThreshold(desktop, '');
  await desktop.waitForFunction(() =>
    document
      .querySelector('[data-testid="upstream-account-threshold-field"]')
      ?.innerText.includes('当前生效：继承全局 $50.00'),
  );
  await scrollIntoView(
    desktop,
    '[data-testid="upstream-account-group-field"]',
    '.rounded-2xl',
  );
  screenshots.push(await shoot(desktop, 'upstream-accounts-desktop-edit'));
  let put = await saveEdit(desktop, 1);
  assert.equal(put.id, 4);
  assert.equal(put.body.group_name, '主力线路');
  assert.ok('balance_alert_threshold_usd' in put.body);
  assert.equal(put.body.balance_alert_threshold_usd, null);
  // 继承全局 $50 后 $18 也进入预警区
  await desktop.waitForFunction(() =>
    document
      .querySelector('[data-testid="upstream-account-alert-banner"]')
      ?.innerText.includes('4 个账户低于余额警戒线'),
  );

  // ── 编辑抽屉 2：输入新分组 + 设为 0 → 发送 0（关闭预警）──
  await openEdit(desktop, 5, '大额-直连');
  await chooseOption(desktop, GROUP_SELECT, '新建分组X', '新建分组X');
  // 受控 Select 在下拉收起动画结束后才触发 onChange，等待选中值落定
  await desktop.waitForFunction(
    (selector) =>
      document
        .querySelector(`${selector} .semi-select-selection-text`)
        ?.textContent.includes('新建分组X'),
    {},
    GROUP_SELECT,
  );
  await setThreshold(desktop, '0');
  await desktop.waitForFunction(() =>
    document
      .querySelector('[data-testid="upstream-account-threshold-field"]')
      ?.innerText.includes('当前生效：已关闭预警'),
  );
  put = await saveEdit(desktop, 2);
  assert.equal(put.id, 5);
  assert.equal(put.body.group_name, '新建分组X');
  assert.equal(put.body.balance_alert_threshold_usd, 0);
  await desktop.waitForSelector(
    '[data-upstream-section-name="新建分组X"] [data-upstream-account-card="5"]',
  );

  // ── 编辑抽屉 3：清空分组 → 发送 ""；设独立警戒线 $5 ──
  await openEdit(desktop, 2, '中转-低额');
  await desktop.hover(GROUP_SELECT);
  await desktop.waitForSelector(
    '[data-testid="upstream-account-group-field"] .semi-select-clear',
  );
  await desktop.click(
    '[data-testid="upstream-account-group-field"] .semi-select-clear',
  );
  await settle(desktop);
  await setThreshold(desktop, '36.5'); // ¥36.50 at 7.3 per USD

  put = await saveEdit(desktop, 3);
  assert.equal(put.id, 2);
  assert.equal(put.body.group_name, '');
  assert.equal(put.body.balance_alert_threshold_usd, 5);
  assert.ok(!('remote_display' in put.body));
  await desktop.waitForSelector(
    '[data-upstream-section="ungrouped"] [data-upstream-account-card="2"]',
  );

  // ── 全局警戒线：空值不保存；保存 $10 发 PUT 并关闭弹层 ──
  const trigger = '[data-testid="global-alert-threshold-trigger"]';
  const popoverInput = '[data-testid="global-alert-threshold-popover"] input';
  await desktop.click(trigger);
  await desktop.waitForSelector(popoverInput, { visible: true });
  assert.equal(await desktop.$eval(popoverInput, (el) => el.value), '50');
  await desktop.click(popoverInput, { clickCount: 3 });
  await desktop.keyboard.press('Backspace');
  await clickButton(
    desktop,
    '保存',
    '[data-testid="global-alert-threshold-popover"]',
  );
  await desktop.waitForFunction(() =>
    document
      .querySelector('[data-testid="global-alert-threshold-popover"]')
      ?.innerText.includes('请输入不小于 0 的有效金额'),
  );
  assert.equal(settingsPuts.length, 0, 'blank threshold is not saved');
  await desktop.type(popoverInput, '10');
  await clickButton(
    desktop,
    '保存',
    '[data-testid="global-alert-threshold-popover"]',
  );
  await desktop.waitForSelector(popoverInput, { hidden: true });
  assert.deepEqual(settingsPuts, [{ default_balance_alert_threshold_usd: 10 }]);
  await desktop.waitForFunction(
    (selector) =>
      document.querySelector(selector)?.textContent.includes('$10.000'),
    {},
    trigger,
  );
  // 主力-A（独立 $200）与 主力-告急（$4.2 < $10）仍在预警区
  await desktop.waitForFunction(() =>
    document
      .querySelector('[data-testid="upstream-account-alert-banner"]')
      ?.innerText.includes('2 个账户低于余额警戒线'),
  );
  assert.deepEqual(
    await desktop.$$eval(
      '[data-upstream-section="alert"] [data-upstream-account-card]',
      (cards) =>
        cards.map((card) => card.getAttribute('data-upstream-account-name')),
    ),
    ['主力-告急', '主力-A'],
  );

  // ── 空筛选结果 → 重置筛选恢复 ──
  await clickRadio(desktop, '平铺');
  await desktop.type(
    'input[aria-label="搜索名称、域名、分组、备注"]',
    'no-such-account-zzz',
  );
  await waitForCards(desktop, 0);
  assert.ok(
    (await desktop.evaluate(() => document.body.innerText)).includes(
      '没有匹配的账户',
    ),
  );
  await clickButton(desktop, '重置筛选');
  await waitForCards(desktop, 8);
  assert.equal(
    await desktop.$eval(
      'input[aria-label="搜索名称、域名、分组、备注"]',
      (el) => el.value,
    ),
    '',
  );
  // 仅看预警后再搜不到结果，同样可以一键恢复
  await clickButton(desktop, '仅看预警');
  await waitForCards(desktop, 2);
  await desktop.type('input[aria-label="搜索名称、域名、分组、备注"]', '大额');
  await waitForCards(desktop, 0);
  assert.ok(
    (await bannerText(desktop)).includes('查看全部'),
    'onlyAlerts toggle stays reachable',
  );
  await clickButton(desktop, '重置筛选');
  await waitForCards(desktop, 8);
  await assertNoHorizontalOverflow(desktop, 'desktop after edits');

  // 同步后按最新快照增减订阅，零余额仍是有效订阅。关闭详情时无需请求明细。
  const lowBalanceAccount = accounts.find((item) => item.id === 2);
  lowBalanceAccount.remote_display = {
    quota_display_type: 'CNY',
    usd_exchange_rate: 7,
  };
  lowBalanceAccount.has_subscription_data = true;
  lowBalanceAccount.subscription_used_quota_usd = 30;
  await desktop.click(
    '[data-upstream-account-card="2"] button[aria-label="同步账户"]',
  );
  await desktop.waitForFunction(() =>
    document
      .querySelector('[data-upstream-account-card="2"]')
      ?.innerText.includes('订阅剩余'),
  );
  assert.ok(
    await desktop.$eval('[data-upstream-account-card="2"]', (el) =>
      el.innerText.includes('¥87.50'),
    ),
  );
  lowBalanceAccount.remote_display = { quota_display_type: 'USD' };
  lowBalanceAccount.has_subscription_data = false;
  lowBalanceAccount.subscription_used_quota_usd = 0;
  await clickButton(desktop, '全部同步');
  await desktop.waitForFunction(() => {
    const card = document.querySelector('[data-upstream-account-card="2"]');
    return (
      card &&
      !card.innerText.includes('订阅剩余') &&
      card.innerText.includes('$12.500')
    );
  });
  await settle(desktop);
  assert.deepEqual(trendRequests, [6, 5], 'save and sync skip detail requests');
  await desktop.close();

  // ── 迟到的初始设置读取不得覆盖刚保存的新值 ──
  let releaseSettings;
  holdSettingsGet = {
    promise: new Promise((resolve) => (releaseSettings = resolve)),
  };
  const race = await open(DESKTOP);
  await waitForCards(race, 8);
  await race.click(trigger);
  await race.waitForSelector(popoverInput, { visible: true });
  await race.click(popoverInput, { clickCount: 3 });
  await race.keyboard.press('Backspace');
  await race.type(popoverInput, '25');
  const settingsPutsBefore = settingsPuts.length;
  // PUT 不经过 hold，允许其先返回
  const pendingHold = holdSettingsGet;
  holdSettingsGet = null;
  await clickButton(
    race,
    '保存',
    '[data-testid="global-alert-threshold-popover"]',
  );
  await race.waitForSelector(popoverInput, { hidden: true });
  assert.equal(settingsPuts.length, settingsPutsBefore + 1);
  await race.waitForFunction(
    (selector) =>
      document.querySelector(selector)?.textContent.includes('$25.000'),
    {},
    trigger,
  );
  releaseSettings();
  await pendingHold.promise;
  await new Promise((resolve) => setTimeout(resolve, 500));
  assert.ok(
    (await race.$eval(trigger, (el) => el.textContent)).includes('$25.000'),
    'stale settings response must not override the saved value',
  );
  await race.close();

  // 恢复初始夹具与全局值，移动端截图与桌面默认场景保持一致
  settings = { default_balance_alert_threshold_usd: 50 };
  accounts = structuredClone(initialAccounts);

  // ── 移动端 390×844：平铺与按分组 ──
  const mobile = await open(MOBILE, {
    seedPrefs: JSON.stringify({ viewMode: 'flat', sortBy: 'balance_asc' }),
  });
  await waitForCards(mobile, 8);
  await mobile.waitForFunction(() =>
    document
      .querySelector('[data-testid="upstream-account-alert-banner"]')
      ?.innerText.includes('低于余额警戒线'),
  );
  await assertNoHorizontalOverflow(mobile, 'mobile flat');

  // ── 移动端：按钮不挤进页签栏，单独一行右对齐于列表上方 ──
  const mobileLayout = await walletActionsLayout(mobile);
  const mobileDump = JSON.stringify(mobileLayout);
  assertSingleWalletActions(mobileLayout, 'mobile');
  assert.ok(!mobileLayout.inTabBar, `actions not in tab bar ${mobileDump}`);
  assert.equal(mobileLayout.tabBarExtra, 0, mobileDump);
  assert.ok(
    mobileLayout.tabsBar.scrollWidth <= mobileLayout.tabsBar.clientWidth,
    `tab bar does not overflow ${mobileDump}`,
  );
  for (const tab of mobileLayout.tabs)
    assert.ok(
      tab && tab.left >= 0 && tab.right <= mobileLayout.viewport,
      `every tab fully visible ${mobileDump}`,
    );
  for (const key of ['sync', 'create']) {
    const button = mobileLayout[key];
    assert.ok(
      button.left >= 0 && button.right <= mobileLayout.viewport,
      `${key} fully on screen ${mobileDump}`,
    );
    assert.ok(
      button.top >= mobileLayout.tabsBar.bottom &&
        button.bottom <= mobileLayout.card.top,
      `${key} between tab bar and card ${mobileDump}`,
    );
  }
  assert.ok(
    Math.abs(mobileLayout.create.right - mobileLayout.card.right) <= 2,
    `actions right-aligned with the card ${mobileDump}`,
  );
  assert.ok(
    Math.abs(mobileLayout.sync.cy - mobileLayout.create.cy) <= 1,
    `actions on one row ${mobileDump}`,
  );
  await scrollIntoView(mobile, '.semi-tabs-bar');
  screenshots.push(await shoot(mobile, 'upstream-accounts-mobile-flat'));
  await clickButton(mobile, '新建', '[data-testid="upstream-account-actions"]');
  await waitForSideSheet(mobile, '新建账户');
  await closeSideSheets(mobile);
  await clickRadio(mobile, '按分组');
  await mobile.waitForSelector('[data-upstream-section="alert"]');
  await settle(mobile);
  await assertNoHorizontalOverflow(mobile, 'mobile grouped');
  await scrollIntoView(mobile, '[data-upstream-section="alert"]');
  screenshots.push(await shoot(mobile, 'upstream-accounts-mobile-grouped'));
  await mobile.close();

  // ── 英文 390px：工具栏与分区标题无中文残留、无横向溢出 ──
  const english = await open(MOBILE, {
    seedPrefs: JSON.stringify({ viewMode: 'grouped', sortBy: 'name_asc' }),
    language: 'en',
  });
  await waitForCards(english, 8);
  await english.waitForSelector('[data-upstream-section="alert"]');
  const toolbarText = await english.$eval(
    '[data-testid="upstream-account-toolbar"]',
    (el) => el.innerText,
  );
  assert.ok(
    toolbarText.includes('3 accounts below alert threshold'),
    toolbarText,
  );
  assert.ok(!/[\u4e00-\u9fff]/.test(toolbarText), `toolbar: ${toolbarText}`);
  const sectionTitles = await english.$$eval(
    '[data-upstream-section="alert"], [data-upstream-section="ungrouped"]',
    (nodes) => nodes.map((node) => node.querySelector('h6').textContent.trim()),
  );
  assert.deepEqual(sectionTitles, ['Below threshold', 'Ungrouped']);
  const alertCardText = await english.$eval(
    '[data-upstream-section="alert"] [data-upstream-account-card="2"]',
    (el) => el.innerText,
  );
  assert.ok(alertCardText.includes('Below threshold'), alertCardText);
  await assertNoHorizontalOverflow(english, 'mobile english grouped');
  await english.close();

  assert.deepEqual(pageErrors, [], 'page errors');
  assert.deepEqual(consoleErrors, [], 'console errors');
  for (const shot of screenshots) console.log(`${shot.file} ${shot.size}B`);
  console.log(
    `Upstream account grouping browser checks passed: tab-bar actions (desktop) / single action row (mobile), no duplicate card title, create sheet, actions hidden on other tabs, default four-tier order, alert banner, only-alerts toggle, detail sheet, grouped sections, edit group/threshold null/0/5, group clear, global threshold PUT + validation, stale settings guard, empty-filter reset, desktop/mobile overflow. pageerror=${pageErrors.length} console.error=${consoleErrors.length}`,
  );
} finally {
  await browser.close();
  await previewServer?.close();
}
