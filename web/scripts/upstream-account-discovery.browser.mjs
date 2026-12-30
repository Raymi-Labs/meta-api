import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import puppeteer from 'puppeteer-core';
import { startBuiltPreview } from './built-preview.mjs';

const previewServer = process.env.UPSTREAM_ACCOUNT_TEST_URL
  ? null
  : await startBuiltPreview();
const base = (
  process.env.UPSTREAM_ACCOUNT_TEST_URL || previewServer.base
).replace(/\/$/, '');
const shots =
  process.env.UPSTREAM_ACCOUNT_SCREENSHOTS ||
  path.join(os.tmpdir(), 'upstream-account-discovery');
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
const initialAccounts = [
  {
    id: 1,
    name: '主站-NewAPI',
    account_type: 'newapi',
    base_url: 'https://main-newapi.example.com/v1',
    user_id: 1,
    enabled: true,
    status: 'ready',
    resource_display_mode: 'wallet',
    group_name: '主力线路',
    wallet_balance_usd: 120.5,
    wallet_used_total_usd: 45,
    balance_alert_threshold_usd: null,
    access_token_masked: 'sk-****1111',
    last_synced_at: now + 100,
    last_success_at: now + 100,
    snapshot_count: 4,
    baseline_ready: true,
    has_subscription_data: false,
  },
  {
    id: 2,
    name: '次站-Sub2API',
    account_type: 'sub2api',
    base_url: 'https://sub-relay.example.com/api/v1',
    user_id: 0,
    enabled: true,
    status: 'ready',
    resource_display_mode: 'wallet',
    group_name: '备用中转',
    wallet_balance_usd: 25,
    wallet_used_total_usd: 12,
    balance_alert_threshold_usd: null,
    access_token_masked: 'sk-****2222',
    last_synced_at: now + 200,
    last_success_at: now + 200,
    snapshot_count: 3,
    baseline_ready: true,
    has_subscription_data: false,
  },
];

const initialCandidates = [
  {
    host: 'alpha-relay.example.com',
    base_url: 'https://alpha-relay.example.com',
    suggested_name: 'alpha-relay.example.com',
    suggested_account_type: 'newapi',
    channel_count: 4,
    enabled_channel_count: 3,
    auto_disabled_channel_count: 1,
    disabled_channel_count: 0,
    has_active_channel: true,
    channel_urls: [
      'https://alpha-relay.example.com',
      'https://alpha-relay.example.com/v1',
    ],
    channels: [
      {
        id: 101,
        name: 'Alpha-Claude主力',
        type: 14,
        type_name: 'Anthropic',
        status: 1,
        group: 'vip',
        tag: '主力标签',
        base_url: 'https://alpha-relay.example.com',
      },
      {
        id: 102,
        name: 'Alpha-OpenAI',
        type: 1,
        type_name: 'OpenAI',
        status: 1,
        group: 'vip',
        tag: '主力标签',
        base_url: 'https://alpha-relay.example.com/v1',
      },
      {
        id: 103,
        name: 'Alpha-Gemini',
        type: 24,
        type_name: 'Gemini',
        status: 1,
        group: 'default',
        tag: '',
        base_url: 'https://alpha-relay.example.com/v1beta',
      },
      {
        id: 104,
        name: 'Alpha-AutoOff',
        type: 1,
        type_name: 'OpenAI',
        status: 3,
        group: 'default',
        tag: '',
        base_url: 'https://alpha-relay.example.com/v1',
      },
    ],
  },
  {
    host: 'beta-proxy.example.com:8443',
    base_url: 'https://beta-proxy.example.com:8443',
    suggested_name: 'beta-proxy.example.com:8443',
    suggested_account_type: 'newapi',
    channel_count: 1,
    enabled_channel_count: 1,
    auto_disabled_channel_count: 0,
    disabled_channel_count: 0,
    has_active_channel: true,
    channel_urls: ['https://beta-proxy.example.com:8443/v1'],
    channels: [
      {
        id: 201,
        name: 'Beta-中转',
        type: 1,
        type_name: 'OpenAI',
        status: 1,
        group: 'default',
        tag: '测试池',
        base_url: 'https://beta-proxy.example.com:8443/v1',
      },
    ],
  },
  {
    host: 'retired-only.example.com',
    base_url: 'https://retired-only.example.com',
    suggested_name: 'retired-only.example.com',
    suggested_account_type: 'newapi',
    channel_count: 1,
    enabled_channel_count: 0,
    auto_disabled_channel_count: 0,
    disabled_channel_count: 1,
    has_active_channel: false,
    channel_urls: ['https://retired-only.example.com/v1'],
    channels: [
      {
        id: 301,
        name: '已停用旧渠道',
        type: 1,
        type_name: 'OpenAI',
        status: 2,
        group: 'default',
        tag: '',
        base_url: 'https://retired-only.example.com/v1',
      },
    ],
  },
];

let accounts = structuredClone(initialAccounts);
const aliases = new Map();
let rejectNextAlias = false;
let ignoredSet = new Set();
let currentUser = {
  id: 1,
  username: 'admin-fixture',
  role: 100,
  is_root: true,
  group: 'default',
  permissions: {},
  setting: '{}',
};
let nextAccountId = 100;
let discoveryGate;
let failNextDiscovery = false;
let failNextSync = false;
let accountReads = 0;
let discoveryReads = 0;
let otherMonitorHost = '';
const syncCalls = [];
const ignoreCalls = [];
const restoreCalls = [];
const createdPayloads = [];
const pageErrors = [];
const consoleErrors = [];

const normalizeHostFromUrl = (raw) => {
  try {
    const parsed = new URL(/^https?:\/\//i.test(raw) ? raw : `https://${raw}`);
    return parsed.host.toLowerCase();
  } catch {
    return String(raw || '').toLowerCase();
  }
};

const buildDiscoveryResponse = () => {
  const configuredHosts = new Set(
    accounts.map((acc) => normalizeHostFromUrl(acc.base_url)),
  );
  const items = [];
  const ignored = [];
  for (const item of initialCandidates) {
    const hostKey = normalizeHostFromUrl(item.host);
    if (configuredHosts.has(hostKey) || hostKey === otherMonitorHost) continue;
    if (configuredHosts.has(aliases.get(hostKey))) continue;
    if (ignoredSet.has(hostKey)) {
      ignored.push(item);
    } else {
      items.push(item);
    }
  }
  return {
    configured_sites: Object.fromEntries(
      accounts.map((account) => [
        normalizeHostFromUrl(account.base_url),
        [account.name],
      ]),
    ),
    site_aliases: Object.fromEntries(aliases),
    channel_scope: currentUser.admin_permissions?.includes('channel.read_own')
      ? 'own'
      : 'all',
    items,
    ignored,
  };
};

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
  if (p === '/api/user/self') return ok(currentUser);
  if (p === '/api/notice') return ok('');
  if (p === '/api/user/retirement_notices') return ok([]);
  if (p === '/api/models/retirements/pending') return ok(0);
  if (p === '/api/upstream_accounts/settings') {
    return ok({ default_balance_alert_threshold_usd: 50 });
  }
  if (p === '/api/upstream_accounts/unconfigured' && method === 'GET') {
    discoveryReads++;
    if (failNextDiscovery) {
      failNextDiscovery = false;
      return json({ success: false, message: 'fixture discovery error' });
    }
    const snapshot = buildDiscoveryResponse();
    if (discoveryGate) {
      const gate = discoveryGate;
      discoveryGate = null;
      gate.started.resolve();
      await gate.release.promise;
    }
    return ok(snapshot);
  }
  if (
    p.startsWith('/api/upstream_accounts/site_aliases') &&
    method === 'POST'
  ) {
    const { host, target_host: target } = JSON.parse(request.postData());
    if (rejectNextAlias) {
      rejectNextAlias = false;
      return json({ success: false, message: 'alias conflict' });
    }
    if (p.endsWith('/remove')) {
      assert.equal(aliases.get(host), target);
      aliases.delete(host);
    } else {
      aliases.set(normalizeHostFromUrl(host), target);
    }
    return ok(null);
  }
  if (p === '/api/upstream_accounts/unconfigured/ignore' && method === 'POST') {
    const body = JSON.parse(request.postData());
    const hostKey = normalizeHostFromUrl(body.host);
    ignoreCalls.push(hostKey);
    ignoredSet.add(hostKey);
    return ok({ host: hostKey, ignored: ignoredSet.has(hostKey) });
  }
  if (
    p === '/api/upstream_accounts/unconfigured/restore' &&
    method === 'POST'
  ) {
    const body = JSON.parse(request.postData());
    const hostKey = normalizeHostFromUrl(body.host);
    restoreCalls.push(hostKey);
    ignoredSet.delete(hostKey);
    return ok({ host: hostKey, ignored: ignoredSet.has(hostKey) });
  }
  if (p === '/api/upstream_accounts' && method === 'GET') {
    accountReads++;
    return ok(accounts);
  }
  if (p === '/api/upstream_accounts' && method === 'POST') {
    const body = JSON.parse(request.postData());
    createdPayloads.push(body);
    const created = {
      id: nextAccountId++,
      name: body.name,
      remark: body.remark || '',
      account_type: body.account_type || 'newapi',
      base_url: body.base_url,
      user_id: body.user_id || 0,
      enabled: body.enabled !== false,
      status: 'ready',
      resource_display_mode: body.resource_display_mode || 'both',
      group_name: body.group_name || '',
      balance_alert_threshold_usd: body.balance_alert_threshold_usd ?? null,
      wallet_balance_usd: 88,
      wallet_used_total_usd: 0,
      access_token_masked: 'sk-****new',
      last_synced_at: now + 500,
      last_success_at: now + 500,
      snapshot_count: 1,
      baseline_ready: false,
      has_subscription_data: false,
    };
    accounts = [...accounts, created];
    ignoredSet.delete(normalizeHostFromUrl(created.base_url));
    return ok(created);
  }
  const syncMatch = p.match(/^\/api\/upstream_accounts\/(\d+)\/sync$/);
  if (syncMatch && method === 'POST') {
    const id = Number(syncMatch[1]);
    syncCalls.push(id);
    if (failNextSync) {
      failNextSync = false;
      return json({ success: false, message: 'fixture initial sync failure' });
    }
    return ok(accounts.find((a) => a.id === id) || { id, status: 'ready' });
  }
  if (p === '/api/crs/overview') {
    return json({
      success: true,
      sites: [
        {
          id: 11,
          name: 'CRS-主站点',
          scheme: 'https',
          host: 'crs-panel.example.com',
          status: 1,
          account_count: 5,
          rate_limited_count: 0,
          low_quota_count: 0,
          last_synced_at: now,
          dashboard: { overview: { totalAccounts: 5, normalAccounts: 5 } },
        },
      ],
      aggregate: { overview: { totalAccounts: 5, normalAccounts: 5 } },
      observer: { total_sites: 1, synced_sites: 1, total_accounts: 5 },
    });
  }
  if (p === '/api/crs/accounts') {
    return json({ success: true, data: [], total: 0 });
  }
  if (p === '/api/cpa/overview') {
    return json({
      success: true,
      sites: [
        {
          id: 21,
          name: 'CPA-主服务',
          scheme: 'https',
          host: 'cpa-panel.example.com:9000',
          status: 1,
          account_count: 4,
          available_count: 4,
          last_synced_at: now,
          management_key_masked: 'mk-****99',
        },
      ],
      accounts: [],
    });
  }
  if (p === '/api/ticket/unread') return ok({ count: 0 });
  if (p === '/api/admin/ticket/unread') {
    return ok({
      count: 0,
      pending_count: 0,
      partner_pending_count: 0,
      desktop_feedback_pending_count: 0,
    });
  }
  return ok({});
}

const settle = (page, ms = 180) =>
  new Promise((resolve) => setTimeout(resolve, ms));

async function open(viewport, { language = 'zh-CN', user = currentUser } = {}) {
  currentUser = user;
  const page = await browser.newPage();
  await page.setViewport(viewport);
  page.setDefaultTimeout(15000);
  page.on('pageerror', (error) => pageErrors.push(error.message));
  page.on('console', (message) => {
    if (message.type() === 'error') consoleErrors.push(message.text());
  });
  await page.evaluateOnNewDocument(
    (s, u, lang) => {
      localStorage.setItem('site-language', lang);
      localStorage.setItem('i18nextLng', lang);
      localStorage.setItem('status', JSON.stringify(s));
      localStorage.setItem('user', JSON.stringify(u));
      localStorage.setItem('newapi:user-onboarding:regular:v1:user:1', 'done');
      localStorage.setItem('newapi:user-onboarding:admin:v1:user:1', 'done');
      localStorage.setItem('theme-mode', 'light');
      localStorage.removeItem('upstreamAccountsViewPrefs');
    },
    status,
    user,
    language,
  );
  await page.setRequestInterception(true);
  page.on('request', (request) => {
    const reqUrl = new URL(request.url());
    if (reqUrl.pathname.startsWith('/api/')) {
      handle(request).catch((error) => {
        pageErrors.push(String(error));
        request.abort();
      });
    } else {
      request.continue();
    }
  });
  await page.goto(`${base}${ROUTE}`, { waitUntil: 'networkidle0' });
  await settle(page, 250);
  return page;
}

async function assertNoHorizontalOverflow(page, label) {
  const { scrollWidth, clientWidth } = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }));
  assert.ok(
    scrollWidth <= clientWidth + 1,
    `${label}: horizontal overflow ${scrollWidth} > ${clientWidth}`,
  );
}

try {
  // 1. Desktop full workflow
  const desktop = await open(DESKTOP);
  await desktop.waitForSelector('[data-upstream-account-card="1"]');
  await desktop.waitForSelector('[data-upstream-section="unconfigured"]');

  // Verify clickable card name links (API suffixes stripped + safe rel/target)
  const cardLinks = await desktop.$$eval(
    '[data-upstream-account-card] [data-upstream-account-link]',
    (nodes) =>
      nodes.map((a) => ({
        text: a.textContent.trim(),
        href: a.getAttribute('href'),
        target: a.getAttribute('target'),
        rel: a.getAttribute('rel'),
      })),
  );
  assert.deepEqual(cardLinks, [
    {
      text: '次站-Sub2API',
      href: 'https://sub-relay.example.com',
      target: '_blank',
      rel: 'noopener noreferrer',
    },
    {
      text: '主站-NewAPI',
      href: 'https://main-newapi.example.com',
      target: '_blank',
      rel: 'noopener noreferrer',
    },
  ]);

  // Verify unconfigured banner & section in flat view (2 active visible, 1 disabled-only hidden)
  const bannerText = await desktop.$eval(
    '[data-testid="upstream-account-unconfigured-banner"]',
    (el) => el.innerText,
  );
  assert.ok(
    bannerText.includes('发现 2 个渠道站点尚未配置监控'),
    `unexpected banner: ${bannerText}`,
  );
  const initialUnconfiguredHosts = await desktop.$$eval(
    '[data-unconfigured-card]',
    (nodes) => nodes.map((n) => n.getAttribute('data-unconfigured-card')),
  );
  assert.deepEqual(initialUnconfiguredHosts, [
    'alpha-relay.example.com',
    'beta-proxy.example.com:8443',
  ]);

  // Verify unconfigured card name links
  const unconfLinks = await desktop.$$eval(
    '[data-unconfigured-card] [data-upstream-account-link]',
    (nodes) =>
      nodes.map((a) => ({
        href: a.getAttribute('href'),
        target: a.getAttribute('target'),
        rel: a.getAttribute('rel'),
      })),
  );
  assert.deepEqual(unconfLinks, [
    {
      href: 'https://alpha-relay.example.com',
      target: '_blank',
      rel: 'noopener noreferrer',
    },
    {
      href: 'https://beta-proxy.example.com:8443',
      target: '_blank',
      rel: 'noopener noreferrer',
    },
  ]);

  // Linking a second address is independent of account creation and ignore.
  const aliasHost = 'beta-proxy.example.com:8443';
  const aliasTool = '[data-testid="manage-site-aliases"]';
  const aliasModal = '[data-testid="site-alias-modal"]';
  const saveAlias = '[data-testid="site-alias-save"]';
  const selectPanel = async (page) => {
    await page.locator('[data-testid="site-alias-target"]').click();
    await page.waitForSelector('.semi-select-option', { visible: true });
    await page.keyboard.type('main-newapi');
    await page.waitForFunction(
      () => document.querySelectorAll('.semi-select-option').length === 1,
    );
    await page.click('.semi-select-option');
    await page.waitForSelector(saveAlias + ':enabled');
  };
  await desktop.click(`[data-unconfigured-link="${aliasHost}"]`);
  await desktop.waitForSelector(aliasModal, { visible: true });
  assert.equal(
    await desktop.$eval(aliasModal + ' input', (el) => el.value),
    aliasHost,
  );
  await selectPanel(desktop);
  rejectNextAlias = true;
  await desktop.click(saveAlias);
  await desktop.waitForFunction(() =>
    document.body.innerText.includes('alias conflict'),
  );
  assert.deepEqual(consoleErrors.splice(0), ['alias conflict']);
  assert.equal(aliases.size, 0);
  assert.ok(await desktop.$(`[data-unconfigured-card="${aliasHost}"]`));
  await desktop.click(saveAlias);
  await desktop.waitForSelector(aliasModal, { hidden: true });
  await desktop.waitForSelector(`[data-unconfigured-card="${aliasHost}"]`, {
    hidden: true,
  });
  assert.equal(aliases.get(aliasHost), 'main-newapi.example.com');
  assert.equal(createdPayloads.length, 0);
  assert.equal(ignoreCalls.length, 0);
  await desktop.click(aliasTool);
  const unlink = `[data-unlink-alias="${aliasHost}"]`;
  await desktop.waitForSelector(unlink, { visible: true });
  await desktop.locator(unlink).click();
  const confirm = '.semi-popconfirm .semi-button-primary';
  await desktop.waitForSelector(confirm, { visible: true });
  await desktop.locator(confirm).click();
  await desktop.waitForSelector(unlink, { hidden: true });
  await desktop.waitForSelector(`[data-unconfigured-card="${aliasHost}"]`);
  assert.equal(aliases.size, 0);
  await desktop.keyboard.press('Escape');
  await desktop.waitForSelector(aliasModal, { hidden: true });
  await desktop.waitForFunction(
    () => !document.body.innerText.includes('已解除关联'),
  );

  // A failed refresh must clear stale candidates, leave monitors usable and allow retry.
  const refresh = '[aria-label="刷新未配置发现"]';
  failNextDiscovery = true;
  await desktop.click(refresh);
  await desktop.waitForSelector('[data-testid="upstream-discovery-error"]');
  assert.equal((await desktop.$$('[data-unconfigured-card]')).length, 0);
  assert.equal((await desktop.$$('[data-upstream-account-card]')).length, 2);
  await desktop.click('[data-testid="upstream-discovery-error"] button');
  await desktop.waitForSelector('[data-unconfigured-card]');
  assert.equal(
    await desktop.$('[data-testid="upstream-discovery-error"]'),
    null,
  );

  // Search should keep the toggle accessible when only a disabled channel matches.
  const search = '[data-testid="upstream-account-toolbar"] input';
  await desktop.type(search, '已停用旧渠道');
  await desktop.waitForSelector('[data-testid="toggle-disabled-unconfigured"]');
  await desktop.click('[data-testid="toggle-disabled-unconfigured"]');
  await desktop.waitForSelector(
    '[data-unconfigured-card="retired-only.example.com"]',
  );
  assert.equal((await desktop.$$('[data-unconfigured-card]')).length, 1);
  await desktop.click('[data-testid="toggle-disabled-unconfigured"]');
  await desktop.click(search, { clickCount: 3 });
  await desktop.keyboard.press('Backspace');
  await desktop.waitForSelector(
    '[data-unconfigured-card="alpha-relay.example.com"]',
  );

  // Toggle disabled-only candidates on/off
  await desktop.click('[data-testid="toggle-disabled-unconfigured"]');
  await settle(desktop);
  assert.deepEqual(
    await desktop.$$eval('[data-unconfigured-card]', (nodes) =>
      nodes.map((n) => n.getAttribute('data-unconfigured-card')),
    ),
    [
      'alpha-relay.example.com',
      'beta-proxy.example.com:8443',
      'retired-only.example.com',
    ],
  );
  await desktop.click('[data-testid="toggle-disabled-unconfigured"]');
  await settle(desktop);

  // Switch to grouped view -> unconfigured remains a dedicated section
  await desktop.evaluate(() => {
    const radio = [...document.querySelectorAll('.semi-radio')].find((el) =>
      el.innerText.includes('按分组'),
    );
    radio?.click();
  });
  await settle(desktop);
  const sectionTypes = await desktop.$$eval(
    '[data-upstream-section]',
    (nodes) => nodes.map((n) => n.getAttribute('data-upstream-section')),
  );
  assert.equal(sectionTypes[sectionTypes.length - 1], 'unconfigured');

  // Filter strictly to unconfigured via banner button
  await desktop.evaluate(() => {
    const btn = [
      ...document.querySelectorAll(
        '[data-testid="upstream-account-unconfigured-banner"] button',
      ),
    ][0];
    btn?.click();
  });
  await settle(desktop);
  assert.equal(
    (await desktop.$$('[data-upstream-account-card]')).length,
    0,
    'configured cards hidden when viewing unconfigured group only',
  );
  assert.equal(
    (await desktop.$$('[data-unconfigured-card]')).length,
    2,
    'unconfigured cards shown',
  );

  // Search filters unconfigured candidates by channel tag
  const searchInput = await desktop.$(
    '[data-testid="upstream-account-toolbar"] input',
  );
  await searchInput.click({ clickCount: 3 });
  await searchInput.type('主力标签');
  await settle(desktop);
  assert.deepEqual(
    await desktop.$$eval('[data-unconfigured-card]', (nodes) =>
      nodes.map((n) => n.getAttribute('data-unconfigured-card')),
    ),
    ['alpha-relay.example.com'],
  );
  await searchInput.click({ clickCount: 3 });
  await desktop.keyboard.press('Backspace');
  await settle(desktop);

  // Ignore beta-proxy -> disappears and appears in Ignored modal -> Restore returns it
  await desktop.click(
    '[data-unconfigured-ignore="beta-proxy.example.com:8443"]',
  );
  await desktop.waitForSelector('[data-testid="open-ignored-discovery-modal"]');
  await settle(desktop);
  assert.deepEqual(ignoreCalls, ['beta-proxy.example.com:8443']);
  assert.deepEqual(
    await desktop.$$eval('[data-unconfigured-card]', (nodes) =>
      nodes.map((n) => n.getAttribute('data-unconfigured-card')),
    ),
    ['alpha-relay.example.com'],
  );

  await desktop.click('[data-testid="open-ignored-discovery-modal"]');
  await desktop.waitForSelector(
    '[data-ignored-restore="beta-proxy.example.com:8443"]',
  );
  await desktop
    .locator('[data-ignored-restore="beta-proxy.example.com:8443"]')
    .click();
  await desktop.waitForSelector(
    '[data-unconfigured-card="beta-proxy.example.com:8443"]',
  );
  assert.deepEqual(restoreCalls, ['beta-proxy.example.com:8443']);
  // Close modal
  await desktop.keyboard.press('Escape');
  await settle(desktop);
  assert.deepEqual(
    await desktop.$$eval('[data-unconfigured-card]', (nodes) =>
      nodes.map((n) => n.getAttribute('data-unconfigured-card')),
    ),
    ['alpha-relay.example.com', 'beta-proxy.example.com:8443'],
  );

  // Configure alpha-relay via side sheet -> pre-filled -> save -> moves out of unconfigured
  await desktop.click(
    '[data-unconfigured-configure="alpha-relay.example.com"]',
  );
  await desktop.waitForSelector('.semi-sidesheet');
  await settle(desktop);
  const prefilledValues = await desktop.evaluate(() => {
    const sheet = document.querySelector('.semi-sidesheet');
    const inputs = [...sheet.querySelectorAll('input')];
    return inputs.map((i) => i.value);
  });
  assert.ok(
    prefilledValues.includes('https://alpha-relay.example.com'),
    `expected prefilled base_url, got ${JSON.stringify(prefilledValues)}`,
  );
  assert.ok(
    prefilledValues.includes('alpha-relay.example.com'),
    `expected prefilled name, got ${JSON.stringify(prefilledValues)}`,
  );

  // Fill user_id and access_token and click 创建账户
  await desktop.evaluate(() => {
    const sheet = document.querySelector('.semi-sidesheet');
    const uidInput = sheet.querySelector('.semi-input-number input');
    const setter = Object.getOwnPropertyDescriptor(
      HTMLInputElement.prototype,
      'value',
    ).set;
    setter.call(uidInput, '42');
    uidInput.dispatchEvent(new Event('input', { bubbles: true }));
    uidInput.dispatchEvent(new Event('change', { bubbles: true }));
  });
  const tokenInput = await desktop.$('.semi-sidesheet input[type="password"]');
  await tokenInput.type('sk-alpha-live-token');
  await settle(desktop);
  // Capture an old snapshot and return it only after creation. The new GET
  // has to run independently, even when the automatic sync fails.
  const gate = {
    started: Promise.withResolvers(),
    release: Promise.withResolvers(),
  };
  discoveryGate = gate;
  await desktop.$eval(refresh, (button) => button.click());
  await Promise.race([
    gate.started.promise,
    new Promise((_, reject) => {
      const timer = setTimeout(
        () => reject(new Error('No refresh request')),
        5000,
      );
      timer.unref();
    }),
  ]);
  const previousReads = accountReads;
  failNextSync = true;
  const refreshed = desktop.waitForResponse(
    (res) =>
      new URL(res.url()).pathname === '/api/upstream_accounts' &&
      res.request().method() === 'GET',
  );
  await desktop.evaluate(() => {
    const btn = [...document.querySelectorAll('.semi-sidesheet button')].find(
      (b) => b.innerText.includes('创建账户'),
    );
    if (!btn) throw new Error('Missing create button');
    btn.click();
    btn.click();
  });
  await refreshed;
  assert.ok(accountReads > previousReads);
  assert.deepEqual(syncCalls, [100]);
  assert.deepEqual(consoleErrors.splice(0), ['fixture initial sync failure']);
  await desktop.waitForSelector(
    '[data-unconfigured-card="alpha-relay.example.com"]',
    { hidden: true },
  );
  const delayedResponse = desktop.waitForResponse(
    (res) =>
      new URL(res.url()).pathname === '/api/upstream_accounts/unconfigured',
  );
  gate.release.resolve();
  await delayedResponse;
  await settle(desktop, 250);
  assert.equal(
    await desktop.$('[data-unconfigured-card="alpha-relay.example.com"]'),
    null,
  );
  assert.equal(createdPayloads.length, 1);
  assert.equal(createdPayloads[0].base_url, 'https://alpha-relay.example.com');
  assert.equal(createdPayloads[0].name, 'alpha-relay.example.com');

  // Switch back to all groups -> alpha-relay is now a configured card with clickable link
  await desktop.evaluate(() => {
    const btn = [
      ...document.querySelectorAll(
        '[data-testid="upstream-account-unconfigured-banner"] button',
      ),
    ][0];
    btn?.click();
  });
  await settle(desktop);
  const newConfiguredLink = await desktop.$eval(
    '[data-upstream-account-name="alpha-relay.example.com"] [data-upstream-account-link]',
    (a) => a.getAttribute('href'),
  );
  assert.equal(newConfiguredLink, 'https://alpha-relay.example.com');

  // Verify CRS and CPA site card name links also exist with safe attributes
  await desktop.evaluate(() => {
    const tab = [...document.querySelectorAll('.semi-tabs-tab')].find((el) =>
      el.innerText.includes('CRS'),
    );
    tab?.click();
  });
  await desktop.waitForSelector('[data-site-kind="crs"]');
  const crsLink = await desktop.$eval('[data-site-kind="crs"]', (a) => ({
    href: a.getAttribute('href'),
    target: a.getAttribute('target'),
    rel: a.getAttribute('rel'),
  }));
  assert.deepEqual(crsLink, {
    href: 'https://crs-panel.example.com',
    target: '_blank',
    rel: 'noopener noreferrer',
  });
  // Verify clicking CRS site link does not open CRS detail SideSheet (stopPropagation)
  await desktop.evaluate(() => {
    const a = document.querySelector('[data-site-kind="crs"]');
    a.addEventListener('click', (e) => e.preventDefault(), { once: true });
    a.click();
  });
  await settle(desktop);
  assert.equal(
    (await desktop.$$('.semi-sidesheet')).length,
    0,
    'clicking CRS link must not trigger card detail side sheet',
  );

  await desktop.evaluate(() => {
    const tab = [...document.querySelectorAll('.semi-tabs-tab')].find((el) =>
      el.innerText.includes('CPA'),
    );
    tab?.click();
  });
  await desktop.waitForSelector('[data-site-kind="cpa"]');
  const cpaLink = await desktop.$eval('[data-site-kind="cpa"]', (a) => ({
    href: a.getAttribute('href'),
    target: a.getAttribute('target'),
    rel: a.getAttribute('rel'),
  }));
  assert.deepEqual(cpaLink, {
    href: 'https://cpa-panel.example.com:9000',
    target: '_blank',
    rel: 'noopener noreferrer',
  });
  // Verify clicking CPA site link does not toggle card selection (stopPropagation)
  const cpaCardClassBefore = await desktop.$eval(
    '[data-site-kind="cpa"]',
    (a) => a.closest('.semi-card')?.className || '',
  );
  await desktop.evaluate(() => {
    const a = document.querySelector('[data-site-kind="cpa"]');
    a.addEventListener('click', (e) => e.preventDefault(), { once: true });
    a.click();
  });
  await settle(desktop);
  const cpaCardClassAfter = await desktop.$eval(
    '[data-site-kind="cpa"]',
    (a) => a.closest('.semi-card')?.className || '',
  );
  assert.equal(
    cpaCardClassAfter,
    cpaCardClassBefore,
    'clicking CPA link must not toggle card selection',
  );

  // A site configured in another tab must not remain actionable on return.
  otherMonitorHost = 'beta-proxy.example.com:8443';
  await desktop.evaluate(() => {
    const wallet = [...document.querySelectorAll('.semi-tabs-tab')].find((el) =>
      el.innerText.includes('上游账户'),
    );
    wallet.click();
  });
  await desktop.waitForSelector(
    '[data-unconfigured-card="beta-proxy.example.com:8443"]',
    { hidden: true },
  );
  await desktop.waitForSelector('[data-upstream-account-card="100"]', {
    visible: true,
  });
  assert.equal(
    await desktop.$('[data-unconfigured-card="beta-proxy.example.com:8443"]'),
    null,
  );
  otherMonitorHost = '';
  await assertNoHorizontalOverflow(desktop, 'desktop');
  await desktop.close();

  // 2. Read-only admin check (has upstream_account.read + channel.read, NO upstream_account.manage)
  accounts = structuredClone(initialAccounts);
  ignoredSet = new Set();
  aliases.set('other.example.com', 'main-newapi.example.com');
  const readonlyPage = await open(DESKTOP, {
    user: {
      id: 2,
      username: 'readonly-auditor',
      role: 10,
      is_root: false,
      admin_permissions: ['upstream_account.read', 'channel.read'],
      group: 'default',
    },
  });
  await readonlyPage.waitForSelector('[data-upstream-section="unconfigured"]');
  assert.equal(
    (await readonlyPage.$$('[data-testid="upstream-account-actions"]')).length,
    0,
    'readonly auditor must not see global write actions',
  );
  assert.equal(
    (await readonlyPage.$$('[data-unconfigured-configure]')).length,
    0,
    'readonly auditor must not see configure button',
  );
  assert.equal(
    (await readonlyPage.$$('[data-unconfigured-ignore]')).length,
    0,
    'readonly auditor must not see ignore button',
  );
  assert.ok(
    (
      await readonlyPage.$$(
        '[data-unconfigured-card] [data-upstream-account-link]',
      )
    ).length === 2,
    'readonly auditor still gets clickable site links',
  );
  assert.equal(await readonlyPage.$('[data-unconfigured-link]'), null);
  await readonlyPage.click(aliasTool);
  await readonlyPage.waitForSelector('[data-site-alias="other.example.com"]');
  assert.equal(await readonlyPage.$(saveAlias), null);
  assert.equal(await readonlyPage.$('[data-unlink-alias]'), null);
  await readonlyPage.close();

  // Account managers with only own-channel scope may configure, but the
  // global ignore list stays read-only.
  ignoredSet = new Set(['beta-proxy.example.com:8443']);
  const scoped = await open(DESKTOP, {
    user: {
      id: 3,
      username: 'scoped-manager',
      role: 10,
      group: 'default',
      admin_permissions: [
        'upstream_account.read',
        'upstream_account.manage',
        'channel.read_own',
      ],
    },
  });
  await scoped.waitForSelector('[data-unconfigured-configure]');
  assert.equal(await scoped.$('[data-unconfigured-ignore]'), null);
  await scoped.click('[data-testid="open-ignored-discovery-modal"]');
  await scoped.waitForSelector('[data-ignored-configure]');
  assert.equal(await scoped.$('[data-ignored-restore]'), null);
  assert.equal(await scoped.$(aliasTool), null);
  assert.equal(await scoped.$('[data-unconfigured-link]'), null);
  await scoped.close();
  aliases.clear();

  // 3. Zero configured accounts + unconfigured candidates still renders unconfigured group
  accounts = [];
  ignoredSet = new Set();
  failNextDiscovery = true;
  const beforeEmpty = discoveryReads;
  const emptyAccountsPage = await open(DESKTOP, {
    user: {
      id: 1,
      username: 'admin-fixture',
      role: 100,
      is_root: true,
      group: 'default',
    },
  });
  assert.equal(
    discoveryReads - beforeEmpty,
    1,
    'one discovery on initial load',
  );
  await emptyAccountsPage.waitForSelector(
    '[data-testid="upstream-discovery-error"]',
  );
  await emptyAccountsPage.click(
    '[data-testid="upstream-discovery-error"] button',
  );
  await emptyAccountsPage.waitForSelector(
    '[data-upstream-section="unconfigured"]',
  );
  assert.equal(
    (await emptyAccountsPage.$$('[data-unconfigured-card]')).length,
    2,
  );
  await emptyAccountsPage.close();

  // 4. Mobile + English locale: translated banner/section & no horizontal overflow
  accounts = structuredClone(initialAccounts);
  ignoredSet = new Set();
  const mobileEn = await open(MOBILE, { language: 'en' });
  await mobileEn.waitForSelector('[data-upstream-section="unconfigured"]');
  const enBannerText = await mobileEn.$eval(
    '[data-testid="upstream-account-unconfigured-banner"]',
    (el) => el.innerText,
  );
  assert.ok(
    enBannerText.includes(
      'Found 2 channel site(s) without monitoring configured',
    ),
    enBannerText,
  );
  assert.ok(enBannerText.includes('View unconfigured'), enBannerText);
  const unconfText = await mobileEn.$eval(
    '[data-upstream-section="unconfigured"]',
    (el) => el.innerText,
  );
  assert.ok(unconfText.includes('Not configured'), unconfText);
  assert.ok(unconfText.includes('Include disabled (1)'), unconfText);
  assert.ok(unconfText.includes('Configure & Add'), unconfText);
  await assertNoHorizontalOverflow(mobileEn, 'mobile en');
  await mobileEn.click(aliasTool);
  await mobileEn.waitForSelector(aliasModal, { visible: true });
  await mobileEn.type(aliasModal + ' input', 'http://192.0.2.10:56854/v1');
  await selectPanel(mobileEn);
  await mobileEn.click(saveAlias);
  await mobileEn.waitForSelector('[data-site-alias="192.0.2.10:56854"]');
  assert.equal(aliases.get('192.0.2.10:56854'), 'main-newapi.example.com');
  assert.ok(
    (await mobileEn.$eval(aliasModal, (el) => el.innerText)).includes('Unlink'),
  );
  await assertNoHorizontalOverflow(mobileEn, 'mobile alias');
  await mobileEn.close();

  assert.deepEqual(pageErrors, [], 'page errors');
  assert.deepEqual(consoleErrors, [], 'console errors');
  console.log(
    `Upstream account discovery & links browser checks passed! Simulated initial sync error verified. pageerror=${pageErrors.length} unexpectedConsoleErrors=${consoleErrors.length}`,
  );
} finally {
  await browser.close();
  await previewServer?.close();
}
