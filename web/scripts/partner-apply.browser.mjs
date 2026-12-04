import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import puppeteer from 'puppeteer-core';
import { startBuiltPreview } from './built-preview.mjs';

// Self-contained acceptance for the supplier application page and the unified
// ticket workbench. Run after `bun run build`. Every API response is an
// isolated fixture; nothing reaches a real backend.
const previewServer = process.env.PARTNER_APPLY_TEST_URL
  ? null
  : await startBuiltPreview();
const base = (process.env.PARTNER_APPLY_TEST_URL || previewServer.base).replace(
  /\/$/,
  '',
);
const shots =
  process.env.PARTNER_APPLY_SCREENSHOTS ||
  (await fs.mkdtemp(path.join(os.tmpdir(), 'partner-apply-')));
await fs.mkdir(shots, { recursive: true });

const browser = await puppeteer.launch({
  executablePath:
    process.env.CHROME_PATH ||
    process.env.PUPPETEER_EXECUTABLE_PATH ||
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  headless: true,
  args: process.env.CI ? ['--no-sandbox'] : [],
});
await browser
  .defaultBrowserContext()
  .overridePermissions(base, ['clipboard-read', 'clipboard-write']);

const status = {
  system_name: '元衡',
  footer_html: '',
  logo: '/logo.png',
  chats: '[]',
  server_address: base,
  quota_per_unit: 500000,
  price: 1,
  usd_exchange_rate: 5,
  quota_display_type: 'USD',
  setup: true,
};

const pageErrors = [];
const calls = [];
const posts = [];
const patches = [];
let unreadCalls = 0;
let failUserList = false;
let holdAdminList = null;
let nextId = 41;
let feedback = {
  id: 11,
  userId: 7,
  reportId: 'a7149591-4139-4c52-a0a2-1fa4ae45958b',
  description: '客户端无法切换模型',
  appVersion: '0.1.108',
  platform: 'macos',
  context: { view: 'home', tool: 'dsh' },
  errors: [],
  status: 'pending',
  createdAt: 1792976400,
  updatedAt: 1792976400,
};
const applications = [
  {
    id: 40,
    user_id: 9,
    username: 'upstream-seed',
    site_name: '示例上游 <img src=x onerror=window.__partnerInjected=1>',
    site_url: 'javascript:alert(1)',
    contact_type: 'telegram',
    contact: '@seed_supplier',
    note: '月结\n支持开票',
    groups: [
      {
        name: 'GPT 官转',
        platform: 'openai',
        ratio: 0.6,
        models: ['gpt-5.1', 'gpt-5.1-mini'],
        description: '保真，可外接',
      },
      {
        name: 'Gemini 企业',
        platform: 'gemini',
        ratio: 0.9,
        models: [],
        description: '',
      },
    ],
    status: 'pending',
    admin_note: '',
    reviewer_id: 0,
    reviewed_at: 0,
    created_at: 1796400000,
    updated_at: 1796400000,
  },
];

const userView = (row) => {
  const {
    user_id: _user,
    username: _name,
    admin_note: _note,
    reviewer_id: _reviewer,
    reviewed_at: _reviewed,
    ...view
  } = row;
  return view;
};

function counts() {
  return {
    count: 0,
    pending_count: 0,
    partner_pending_count: applications.filter(
      (row) => row.status === 'pending',
    ).length,
    desktop_feedback_pending_count: feedback.status === 'pending' ? 1 : 0,
  };
}

async function handle(request, role) {
  const url = new URL(request.url());
  const method = request.method();
  const json = (body, statusCode = 200) =>
    request.respond({
      status: statusCode,
      contentType: 'application/json',
      body: JSON.stringify(body),
    });
  calls.push({ method, path: url.pathname, search: url.search, role });
  const ok = (data) => json({ success: true, message: '', data });
  const p = url.pathname;
  if (p === '/api/status') return ok(status);
  if (p === '/api/user/self')
    return ok({
      id: role >= 10 ? 1 : 7,
      username: role >= 10 ? 'admin-fixture' : 'supplier-fixture',
      role,
      group: 'default',
      permissions: {},
      setting: '{}',
      // 旧配置仍带独立客户端反馈入口，应被前端迁移清理。
      sidebar_modules: JSON.stringify({
        admin: { enabled: true, desktopFeedback: true, ticketAdmin: true },
      }),
    });
  if (p === '/api/notice') return ok('');
  if (p === '/api/ticket/unread') return ok({ count: 0 });
  if (p === '/api/admin/ticket/unread') {
    if (role < 10) return json({ success: false, message: 'forbidden' }, 403);
    unreadCalls += 1;
    return ok(counts());
  }
  if (p === '/api/admin/ticket') return ok({ tickets: [], total: 0 });
  if (p === '/api/user/aff-withdrawals' || p === '/api/user/invoices')
    return ok({ items: [], total: 0 });
  if (p === '/api/partner-apply' && method === 'POST') {
    const body = JSON.parse(request.postData());
    posts.push(body);
    const row = {
      id: nextId++,
      user_id: 7,
      username: 'supplier-fixture',
      ...body,
      status: 'pending',
      admin_note: '',
      reviewer_id: 0,
      reviewed_at: 0,
      created_at: 1796403600,
      updated_at: 1796403600,
    };
    applications.unshift(row);
    return ok(userView(row));
  }
  if (p === '/api/partner-apply') {
    if (failUserList)
      return json({ success: false, message: 'fixture history unavailable' });
    const mine = applications.filter((row) => row.user_id === 7);
    return ok({
      page: Number(url.searchParams.get('page')) || 1,
      page_size: Number(url.searchParams.get('page_size')) || 10,
      total: mine.length,
      items: mine.map(userView),
    });
  }
  if (p.startsWith('/api/admin/partner-apply')) {
    if (role < 10) return json({ success: false, message: 'forbidden' }, 403);
    const id = Number(p.split('/')[4]);
    if (id) {
      const row = applications.find((item) => item.id === id);
      if (!row) return json({ success: false, message: 'not found' }, 404);
      if (method === 'PATCH') {
        const body = JSON.parse(request.postData());
        patches.push(body);
        Object.assign(row, {
          status: body.status,
          admin_note: body.admin_note ?? row.admin_note,
          reviewer_id: 1,
          reviewed_at: 1796407200,
        });
      }
      return ok(row);
    }
    const q = url.searchParams;
    const items = applications.filter(
      (row) =>
        (!q.get('status') || row.status === q.get('status')) &&
        (!q.get('platform') ||
          row.groups.some((group) => group.platform === q.get('platform'))) &&
        (!q.get('keyword') ||
          row.site_name.includes(q.get('keyword')) ||
          row.contact.includes(q.get('keyword'))) &&
        (!q.get('user_id') || row.user_id === Number(q.get('user_id'))),
    );
    const respond = () =>
      ok({ page: 1, page_size: 20, total: items.length, items });
    if (holdAdminList && q.get('keyword') === holdAdminList.keyword) {
      await holdAdminList.promise;
    }
    return respond();
  }
  if (p === '/api/desktop-feedback/')
    return ok({ page: 1, page_size: 20, total: 1, items: [feedback] });
  if (p === '/api/desktop-feedback/11') {
    if (method === 'PATCH') {
      feedback = { ...feedback, ...JSON.parse(request.postData()) };
    }
    return ok(feedback);
  }
  return ok({});
}

async function open(
  pathname,
  { role = 1, width = 1440, theme = 'light' } = {},
) {
  const page = await browser.newPage();
  await page.setViewport({ width, height: 900 });
  page.setDefaultTimeout(15000);
  page.on('pageerror', (error) => pageErrors.push(error.message));
  await page.evaluateOnNewDocument(
    (status, role, theme) => {
      const id = role >= 10 ? 1 : 7;
      localStorage.setItem('site-language', 'zh-CN');
      localStorage.setItem('i18nextLng', 'zh-CN');
      localStorage.setItem('status', JSON.stringify(status));
      localStorage.setItem(
        'user',
        JSON.stringify({ id, username: 'fixture', role, group: 'default' }),
      );
      localStorage.setItem(
        `newapi:user-onboarding:regular:v1:user:${id}`,
        'done',
      );
      localStorage.setItem(
        `newapi:user-onboarding:admin:v1:user:${id}`,
        'done',
      );
      localStorage.setItem('theme-mode', theme);
    },
    status,
    role,
    theme,
  );
  await page.setRequestInterception(true);
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (url.origin !== base) return request.abort();
    if (!url.pathname.startsWith('/api/')) return request.continue();
    return handle(request, role);
  });
  await page.goto(`${base}${pathname}`, { waitUntil: 'networkidle0' });
  return page;
}

const settle = (page) =>
  page.evaluate(
    () =>
      new Promise((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(resolve)),
      ),
  );

async function clickButton(page, text, scope = 'body') {
  const handle = await page.waitForFunction(
    (text, scope) =>
      [...document.querySelectorAll(`${scope} button`)].find(
        (button) =>
          button.getClientRects().length &&
          button.textContent.replace(/\s+/g, '').trim() === text,
      ),
    {},
    text,
    scope,
  );
  await handle.asElement().click();
}

async function chooseOption(page, selectSelector, label, search) {
  await page.click(selectSelector);
  if (search) await page.keyboard.type(search);
  await page.waitForSelector('.semi-select-option');
  let clicked = false;
  for (const option of await page.$$('.semi-select-option')) {
    if (
      (await option.evaluate((element) => element.textContent.trim())) === label
    ) {
      await option.click();
      clicked = true;
      break;
    }
  }
  assert.ok(clicked, `option ${label}`);
  await page.waitForFunction(
    (selector, label) =>
      document.querySelector(selector)?.textContent.includes(label),
    {},
    selectSelector,
    label,
  );
  await settle(page);
}

async function setTheme(page, theme) {
  await page.evaluate((theme) => {
    const dark = theme === 'dark';
    localStorage.setItem('theme-mode', theme);
    document.documentElement.classList.toggle('dark', dark);
    document.documentElement.style.colorScheme = theme;
    if (dark) document.body.setAttribute('theme-mode', 'dark');
    else document.body.removeAttribute('theme-mode');
  }, theme);
  await settle(page);
}

// 控制台内容区在内部滚动容器中，截图前按内容高度放大视口以拍到完整页面。
const contentHeight = (page) =>
  page.evaluate(() => {
    let max = innerHeight;
    for (const el of document.querySelectorAll('body *')) {
      const style = getComputedStyle(el);
      if (
        /(auto|scroll)/.test(style.overflowY) &&
        el.scrollHeight > el.clientHeight + 1 &&
        el.clientWidth > innerWidth / 2
      )
        max = Math.max(
          max,
          el.scrollHeight + el.getBoundingClientRect().top + 24,
        );
    }
    return Math.min(Math.ceil(max), 7000);
  });

async function capture(page, name, { modal = false } = {}) {
  for (const width of [1440, 390]) {
    await page.setViewport({ width, height: 900 });
    await settle(page);
    if (!modal)
      await page.setViewport({ width, height: await contentHeight(page) });
    for (const theme of ['light', 'dark']) {
      await setTheme(page, theme);
      await page.waitForFunction(
        () => document.documentElement.scrollWidth <= innerWidth,
        { timeout: 4000 },
      );
      await page.screenshot({
        path: path.join(shots, `${name}-${width}-${theme}.png`),
        fullPage: !modal,
      });
    }
  }
  await page.setViewport({ width: 1440, height: 900 });
  await setTheme(page, 'light');
}

const text = (page) => page.evaluate(() => document.body.innerText);

// 点击后输入并确认值落到目标字段，避免焦点迁移导致字符写入相邻输入框。
async function fill(page, selector, value) {
  await page.click(selector, { clickCount: 3 });
  await page.keyboard.press('Backspace');
  await page.keyboard.type(value);
  await page.waitForFunction(
    (selector, value) => document.querySelector(selector)?.value === value,
    {},
    selector,
    value,
  );
}

try {
  // ── 普通用户：旧别名重定向、侧栏入口、表单校验与提交 ──
  const user = await open('/partner-apply?from=demo#top');
  assert.equal(
    await user.evaluate(() => location.pathname + location.search),
    '/console/partner-apply?from=demo',
  );
  await user.waitForFunction(() =>
    document.body.innerText.includes('提供您的上游，开启合作'),
  );
  assert.ok(await user.$('a[href="/console/partner-apply"]'), 'sidebar entry');
  assert.equal(await user.$('a[href="/console/ticket-admin"]'), null);
  await user.waitForFunction(() =>
    document.body.innerText.includes('暂无提交'),
  );
  for (const copy of [
    '请勿在此填写 API 密钥。',
    '提交后无法修改，请确认无误再提交。',
    '提交报价',
    '平台比价',
    '联系合作',
    '1 / 最多 20',
    '提交后不能修改，如需更正请重新提交。',
  ])
    assert.ok((await text(user)).includes(copy), copy);
  assert.equal(
    await user.$eval('.partner-apply-warning', (el) => el.getAttribute('role')),
    'note',
  );
  await capture(user, 'user-empty');

  await clickButton(user, '提交');
  await user.waitForFunction(() =>
    document.body.innerText.includes('请填写站点名称'),
  );
  assert.equal(posts.length, 0, 'invalid form is not submitted');

  await settle(user);
  await fill(user, '#partner-site-name', '可靠上游');
  await fill(user, '#partner-site-url', 'https://:8080');
  await fill(user, '#partner-contact', 'sk-zhangsan');
  const groupKey = await user.$eval('.partner-apply-group input', (el) =>
    el.id.replace(/-name$/, ''),
  );
  await fill(user, `#${groupKey}-name`, 'Claude 官转');
  await chooseOption(
    user,
    `.partner-apply-group .semi-select`,
    'Anthropic (Claude)',
    'anth',
  );
  await fill(user, `#${groupKey}-ratio`, '0.8');
  await user.click(`#${groupKey}-models input`).catch(async () => {
    await user.click(`.partner-apply-group .semi-tagInput`);
  });
  await user.keyboard.type('claude-sonnet-4');
  await user.keyboard.press('Enter');
  await user.keyboard.type('claude-sonnet-4');
  await user.keyboard.press('Enter');
  await user.keyboard.type('claude-opus-4');
  await user.keyboard.press('Enter');
  await fill(user, `#${groupKey}-description`, '保真，并发 200');
  await clickButton(user, '提交');
  await user.waitForFunction(() =>
    document.body.innerText.includes('站点地址仅支持有效的 http 或 https 地址'),
  );
  assert.equal(posts.length, 0, 'empty hostname is rejected locally');
  await settle(user);
  await fill(user, '#partner-site-url', 'https://supplier.example.com');

  await clickButton(user, '添加分组');
  await user.waitForFunction(() =>
    document.body.innerText.includes('2 / 最多 20'),
  );
  const secondKey = await user.$$eval('.partner-apply-group', (groups) =>
    groups[1].querySelector('input').id.replace(/-name$/, ''),
  );
  await fill(user, `#${secondKey}-name`, '泄露测试');
  await chooseOption(
    user,
    `.partner-apply-group:nth-of-type(2) .semi-select`,
    'OpenAI',
  ).catch(async () => {
    const selects = await user.$$('.partner-apply-group .semi-select');
    await selects[1].click();
    await user.waitForSelector('.semi-select-option');
    await user.$$eval('.semi-select-option', (options) =>
      options.find((o) => o.textContent.trim() === 'OpenAI').click(),
    );
  });
  await fill(
    user,
    `#${secondKey}-description`,
    'sk-proj-abcdefghijklmnopqrstuvwxyz123456',
  );
  await clickButton(user, '提交');
  await user.waitForFunction(() =>
    document.body.innerText.includes('请勿提交 API 密钥、访问令牌或私钥'),
  );
  assert.equal(posts.length, 0, 'secret is blocked before submission');
  await capture(user, 'user-filled');
  await user.click(`button[aria-label="删除第 2 个分组"]`);
  await user.waitForFunction(() =>
    document.body.innerText.includes('1 / 最多 20'),
  );
  assert.equal(
    await user.$eval(
      '.partner-apply-group-delete',
      (button) => button.disabled,
    ),
    true,
    'last group cannot be removed',
  );

  await clickButton(user, '提交');
  await user.waitForFunction(() => document.body.innerText.includes('#41'));
  assert.deepEqual(posts, [
    {
      site_name: '可靠上游',
      site_url: 'https://supplier.example.com',
      contact_type: 'wechat',
      contact: 'sk-zhangsan',
      note: '',
      groups: [
        {
          name: 'Claude 官转',
          platform: 'anthropic',
          ratio: 0.8,
          models: ['claude-sonnet-4', 'claude-opus-4'],
          description: '保真，并发 200',
        },
      ],
    },
  ]);
  assert.equal(await user.$eval('#partner-site-name', (el) => el.value), '');
  assert.equal(await user.$$eval('.partner-apply-group', (g) => g.length), 1);
  assert.ok((await text(user)).includes('待处理'));
  assert.ok(!(await text(user)).includes('admin_note'));
  await clickButton(user, '查看1个分组明细');
  await user.waitForFunction(() =>
    document.body.innerText.includes('claude-opus-4'),
  );
  await capture(user, 'user-submitted');

  failUserList = true;
  await user.reload({ waitUntil: 'networkidle0' });
  await user.waitForFunction(() =>
    document.body.innerText.includes('fixture history unavailable'),
  );
  assert.ok(!(await text(user)).includes('暂无提交'), 'error is not empty');
  failUserList = false;
  await clickButton(user, '重试');
  await user.waitForFunction(() => document.body.innerText.includes('#41'));
  await user.close();

  // 普通用户无法进入管理工作台，也不会请求管理接口。
  const before = calls.filter((c) => c.path.startsWith('/api/admin/')).length;
  for (const target of [
    '/console/ticket-admin?tab=partner&id=40',
    '/console/desktop-feedback?id=11',
  ]) {
    const ordinary = await open(target);
    assert.ok(!ordinary.url().includes('/console/ticket-admin'), target);
    assert.ok(!ordinary.url().includes('/console/desktop-feedback'), target);
    await ordinary.close();
  }
  assert.equal(
    calls.filter((c) => c.path.startsWith('/api/admin/')).length,
    before,
    'ordinary users never call administrator APIs',
  );

  // ── 管理员：侧栏收敛与红点、通知直达、三页签、深链与审核 ──
  const admin = await open('/console/ticket-admin', { role: 10 });
  assert.equal(await admin.$('a[href="/console/desktop-feedback"]'), null);
  const dot = 'a[href="/console/ticket-admin"] .ticket-pending-dot';
  await admin.waitForSelector(dot, { visible: true });
  await admin.click('.sidebar-collapse-button button');
  await admin.waitForSelector(`body.sidebar-collapsed ${dot}`, {
    visible: true,
  });
  await admin.click('.sidebar-collapse-button button');
  await admin.waitForSelector('.ticket-toolbar .semi-select');
  assert.ok(
    (
      await admin.$eval('.ticket-workbench-tabs', (el) => el.textContent)
    ).includes('供货商申请'),
  );

  await admin.click('button[aria-label="系统公告"]');
  await admin.waitForFunction(() =>
    [...document.querySelectorAll('.semi-tabs-tab')].some((tab) =>
      tab.textContent.includes('我的工单'),
    ),
  );
  await admin.evaluate(() =>
    [...document.querySelectorAll('.semi-modal .semi-tabs-tab')]
      .find((tab) => tab.textContent.includes('我的工单'))
      .click(),
  );
  // 种子申请 #40 与刚提交的 #41 均待处理。
  await admin.waitForFunction(() =>
    [...document.querySelectorAll('.semi-modal button')].some(
      (button) => button.textContent.trim() === '供货商申请 (2)',
    ),
  );
  for (const label of ['工单管理 (0)', '客户端反馈 (1)'])
    assert.ok(
      await admin.evaluate(
        (label) =>
          [...document.querySelectorAll('.semi-modal button')].some(
            (button) => button.textContent.trim() === label,
          ),
        label,
      ),
      label,
    );
  await clickButton(admin, '供货商申请(2)', '.semi-modal');
  await admin.waitForFunction(
    () => new URLSearchParams(location.search).get('tab') === 'partner',
  );
  await admin.waitForFunction(() =>
    document
      .querySelector('.partner-admin .semi-table')
      ?.textContent.includes('@seed_supplier'),
  );
  assert.equal(
    await admin.$('.ticket-toolbar'),
    null,
    'inactive tab unmounted',
  );
  assert.equal(await admin.evaluate(() => window.__partnerInjected), undefined);
  assert.equal(
    await admin.$$eval(
      '.partner-admin a',
      (links) =>
        links.filter((link) => link.href.startsWith('javascript')).length,
    ),
    0,
    'unsafe site links render as text',
  );
  await capture(admin, 'admin-partner');

  // 过滤参数与迟到响应。
  let release;
  holdAdminList = {
    keyword: 'stale',
    promise: new Promise((resolve) => (release = resolve)),
  };
  await admin.type('input[aria-label="关键词"]', 'stale');
  await clickButton(admin, '查询', '.partner-admin');
  await admin.waitForFunction(() => true);
  await new Promise((resolve) => setTimeout(resolve, 150));
  await admin.click('input[aria-label="关键词"]', { clickCount: 3 });
  await admin.keyboard.type('seed');
  await chooseOption(admin, '.partner-admin-filters .semi-select', '待处理');
  await admin.type('input[aria-label="用户 ID"]', '9a');
  await clickButton(admin, '查询', '.partner-admin');
  await admin.waitForFunction(() =>
    document
      .querySelector('.partner-admin .semi-table')
      ?.textContent.includes('@seed_supplier'),
  );
  release();
  await admin.waitForNetworkIdle();
  await settle(admin);
  assert.ok(
    (
      await admin.$eval('.partner-admin .semi-table', (el) => el.textContent)
    ).includes('@seed_supplier'),
    'stale empty response does not override the latest filter',
  );
  const latest = calls
    .filter((c) => c.path === '/api/admin/partner-apply')
    .at(-1).search;
  const latestParams = new URLSearchParams(latest);
  if (latestParams.get('status') !== 'pending')
    console.error(calls.filter((c) => c.path === '/api/admin/partner-apply'));
  assert.equal(latestParams.get('keyword'), 'seed');
  assert.equal(latestParams.get('status'), 'pending');
  assert.equal(latestParams.get('user_id'), '9');
  holdAdminList = null;

  await clickButton(admin, '查看详情', '.partner-admin');
  await admin.waitForFunction(
    () => new URLSearchParams(location.search).get('id') === '40',
  );
  await admin.waitForFunction(() =>
    document
      .querySelector('.partner-admin-detail')
      ?.textContent.includes('gpt-5.1-mini'),
  );
  await clickButton(admin, '复制', '.semi-modal');
  await admin.waitForFunction(
    async () => (await navigator.clipboard.readText()) === '@seed_supplier',
  );
  await capture(admin, 'admin-partner-detail', { modal: true });
  await chooseOption(admin, '.partner-admin-review .semi-select', '已联系');
  await admin.type('.partner-admin-review textarea', '已电话沟通');
  const unreadBefore = unreadCalls;
  await clickButton(admin, '保存', '.semi-modal');
  await admin.waitForFunction(() =>
    document
      .querySelector('.partner-admin-detail')
      ?.textContent.includes('处理人'),
  );
  assert.deepEqual(patches, [
    { status: 'contacted', admin_note: '已电话沟通' },
  ]);
  await admin.waitForFunction(
    () =>
      [...document.querySelectorAll('.ticket-workbench-tabs .semi-tabs-tab')]
        .find((tab) => tab.textContent.includes('供货商申请'))
        ?.querySelector('.ticket-workbench-count')?.textContent === '1',
  );
  assert.ok(unreadCalls > unreadBefore, 'save refreshes the shared counts');
  // 客户端反馈仍待处理，红点保留。
  await admin.waitForSelector(dot, { visible: true });
  await admin.click('.semi-modal-close');
  await admin.waitForSelector('.semi-modal', { hidden: true });
  await admin.waitForFunction(
    () => !new URLSearchParams(location.search).has('id'),
  );

  // 页签切换：仅挂载激活页签。
  await admin.evaluate(() =>
    [...document.querySelectorAll('.ticket-workbench-tabs .semi-tabs-tab')]
      .find((tab) => tab.textContent.includes('客户端反馈'))
      .click(),
  );
  await admin.waitForFunction(
    () =>
      new URLSearchParams(location.search).get('tab') === 'desktop-feedback' &&
      document.body.innerText.includes('客户端无法切换模型'),
  );
  assert.equal(await admin.$('.partner-admin'), null);
  await capture(admin, 'admin-feedback');
  await admin.evaluate(() =>
    [...document.querySelectorAll('.ticket-workbench-tabs .semi-tabs-tab')]
      .find((tab) => tab.textContent.trim().startsWith('工单'))
      .click(),
  );
  await admin.waitForSelector('.ticket-toolbar .semi-select');
  assert.equal(
    await admin.evaluate(() => new URLSearchParams(location.search).get('tab')),
    'tickets',
  );
  await capture(admin, 'admin-tickets');
  await admin.close();

  // 深链：?id= 只作用于当前页签；以原生深色主题启动，核对真实主题渲染。
  const deep = await open('/console/ticket-admin?tab=partner&id=40', {
    role: 10,
    theme: 'dark',
  });
  await deep.waitForFunction(() =>
    document
      .querySelector('.partner-admin-detail')
      ?.textContent.includes('已电话沟通'),
  );
  await deep.screenshot({
    path: path.join(shots, 'admin-partner-detail-native-dark.png'),
  });
  await deep.click('.semi-modal-close');
  await deep.waitForSelector('.semi-modal', { hidden: true });
  await deep.screenshot({
    path: path.join(shots, 'admin-partner-native-dark.png'),
  });
  // 已挂载时站内跳转到另一条深链（如通知链接）也会打开对应详情。
  await deep.evaluate(() => {
    history.pushState({}, '', '/console/ticket-admin?tab=partner&id=41');
    dispatchEvent(new PopStateEvent('popstate'));
  });
  await deep.waitForFunction(() =>
    document
      .querySelector('.semi-modal')
      ?.textContent.includes('供货商申请详情 #41'),
  );
  await deep.close();
  for (const width of [1440, 390]) {
    const native = await open('/console/partner-apply', {
      width,
      theme: 'dark',
    });
    await native.waitForFunction(() => document.body.innerText.includes('#41'));
    await native.setViewport({ width, height: await contentHeight(native) });
    await native.screenshot({
      path: path.join(shots, `user-native-dark-${width}.png`),
      fullPage: true,
    });
    await native.close();
  }
  const detailCallsBefore = calls.filter((c) =>
    c.path.startsWith('/api/admin/partner-apply/'),
  ).length;
  const legacy = await open('/console/desktop-feedback?id=11', { role: 10 });
  await legacy.waitForFunction(
    () =>
      location.pathname === '/console/ticket-admin' &&
      new URLSearchParams(location.search).get('tab') === 'desktop-feedback' &&
      new URLSearchParams(location.search).get('id') === '11',
  );
  await legacy.waitForFunction(() =>
    document.querySelector('.semi-modal')?.textContent.includes('反馈详情 #11'),
  );
  assert.equal(
    calls.filter((c) => c.path.startsWith('/api/admin/partner-apply/')).length,
    detailCallsBefore,
    'feedback deep link never opens a partner application',
  );
  await legacy.close();

  assert.deepEqual(pageErrors, []);
  console.log(
    `Partner apply browser checks passed: alias redirect, sidebar entry, validation, secret blocking, submit/reset/history, retry, permission isolation, sidebar dot, notice shortcuts, tabs, filters, stale responses, copy, review save, deep links, legacy redirect. Screenshots: ${shots}`,
  );
} finally {
  await browser.close();
  await previewServer?.close();
}
