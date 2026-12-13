// Run against the Vite build, not a component fixture: overlays live outside #root.
import assert from 'node:assert/strict';
import { after, before, test } from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';
import puppeteer from 'puppeteer-core';
import { startBuiltPreview } from './built-preview.mjs';

let preview, browser;
before(async () => {
  preview = await startBuiltPreview();
  browser = await puppeteer.launch({
    executablePath:
      process.env.CHROME_PATH ||
      process.env.PUPPETEER_EXECUTABLE_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    args: process.env.CI ? ['--no-sandbox'] : [],
  });
});
after(async () => {
  try {
    await browser?.close();
  } finally {
    await preview?.close();
  }
});

async function visit(
  t,
  route,
  { width = 390, height = 750, role = 1, collapsed = false, respond } = {},
) {
  const context = await browser.createBrowserContext();
  const errors = [];
  t.after(async () => {
    await context.close();
    assert.deepEqual(errors, []);
  });
  const page = await context.newPage();
  page.setDefaultTimeout(5000);
  await page.emulateTimezone('Asia/Shanghai');
  await page.setViewport({ width, height, isMobile: true, hasTouch: true });
  page.on('pageerror', (e) => errors.push(e.message));
  const user = {
    id: 7,
    role,
    username: 'fixture',
    group: 'default',
    setting: '{}',
    quota: 30000000,
  };
  const status = {
    default_collapse_sidebar: collapsed,
    setup: true,
    system_name: '元衡',
    chats: '[]',
    price: 1,
    usd_exchange_rate: 7,
    quota_per_unit: 500000,
    quota_display_type: 'USD',
    enable_task: true,
    enable_drawing: true,
  };
  await page.evaluateOnNewDocument(
    (user, status, collapsed) => {
      localStorage.setItem('user', JSON.stringify(user));
      localStorage.setItem('status', JSON.stringify(status));
      localStorage.setItem('site-language', 'zh-CN');
      localStorage.setItem('i18nextLng', 'zh-CN');
      localStorage.setItem('default_collapse_sidebar', String(collapsed));
      for (const kind of ['regular', 'admin'])
        localStorage.setItem(
          `newapi:user-onboarding:${kind}:v1:user:7`,
          'done',
        );
    },
    user,
    status,
    collapsed,
  );
  const empty = { items: [], total: 0, page: 1, page_size: 10 };
  const ticket = {
    id: 1,
    user_id: 7,
    subject: '测试工单',
    category: 'api',
    status: 'open',
    created_at: 1700000000,
  };
  const data = {
    '/api/status': status,
    '/api/user/self': user,
    '/api/notice': '',
    '/api/user/topup/info': {
      enable_online_topup: true,
      min_topup: 10,
      amount_options: [10, 20, 30, 50, 100, 200, 500, 1000],
      pay_methods: [{ type: 'alipay', name: '支付宝' }],
    },
    '/api/subscription/self': { subscriptions: [], active_subscriptions: [] },
    '/api/user/payment-records/self': empty,
    '/api/ticket': { tickets: [ticket], total: 1 },
    '/api/ticket/1': { ticket, messages: [] },
    '/api/ticket/unread': { count: 0 },
    '/api/user/self/groups': { default: { ratio: 1 } },
    '/api/log/self/': empty,
    '/api/log/self/stat': { quota: 0, token: 0, rpm: 0, tpm: 0 },
    '/api/task/self': empty,
    '/api/task/': empty,
    '/api/mj/self/': empty,
  };
  const calls = [];
  await page.setRequestInterception(true);
  page.on('request', async (req) => {
    const url = new URL(req.url());
    if (url.origin !== preview.base) return req.abort();
    if (!url.pathname.startsWith('/api/')) return req.continue();
    const path = url.pathname;
    calls.push({ path, params: url.searchParams, body: req.postData() });
    const response = (await respond?.(path, url.searchParams, data[path])) ?? {
      success: true,
      data: data[path] ?? [],
    };
    if (path === '/api/ticket' && req.method() === 'POST')
      response.data = ticket;
    if (path === '/api/user/amount')
      Object.assign(response, {
        message: 'success',
        data: '10.00',
        currency: 'CNY',
      });
    return req.respond({
      contentType: 'application/json',
      body: JSON.stringify(response),
    });
  });
  await page.goto(`${preview.base}/console/${route}`);
  if (respond) {
    await page.waitForSelector('.wallet-page-toolbar button');
    await settle(page);
  } else await page.waitForNetworkIdle({ idleTime: 200 });
  return { page, calls };
}

// Semi animates both the modal and its portaled popovers on entry.
async function settle(page) {
  await page.evaluate(async () => {
    await new Promise((resolve) =>
      requestAnimationFrame(() => requestAnimationFrame(resolve)),
    );
    await Promise.allSettled(
      document
        .getAnimations()
        .filter((a) => a.effect?.getComputedTiming().endTime < 600)
        .map((a) => a.finished),
    );
  });
}

async function tapText(page, text, selector = 'button') {
  const target = await page.waitForFunction(
    (selector, text) =>
      Array.from(document.querySelectorAll(selector)).find(
        (el) => el.getClientRects().length && el.innerText.trim() === text,
      ),
    {},
    selector,
    text,
  );
  await settle(page);
  await target.asElement().tap();
}

async function swipeUp(page, x, y, distance) {
  const touch = await page.touchscreen.touchStart(x, y);
  for (let step = 1; step <= 10; step++) {
    await touch.move(x, Math.round(y - (distance * step) / 10));
    await delay(20);
  }
  await delay(100);
  await touch.end();
  await delay(250);
}

async function fits(page, selector) {
  await page.waitForSelector(selector, { visible: true });
  await settle(page);
  const bounds = await page.$eval(selector, (el) => {
    const { left, right } = el.getBoundingClientRect();
    return { left, right, width: visualViewport.width };
  });
  assert(
    bounds.left >= -1 && bounds.right <= bounds.width + 1,
    `${selector}: ${JSON.stringify(bounds)}`,
  );
}

const menu = '[aria-label="打开侧边栏"]';
test('点侧栏外的充值预设只关闭菜单，不能修改金额或重新询价', async (t) => {
  const { page, calls } = await visit(t, 'topup');
  const preset = '.wallet-preset-grid button:nth-child(2)';
  await page.waitForSelector(preset);
  await page.waitForNetworkIdle({ idleTime: 550 }); // Includes the initial debounced quote.
  const box = await (await page.$(preset)).boundingBox();
  await page.tap(menu);
  await page.waitForSelector('.sidebar-nav');
  assert(await page.$eval('.app-workspace', (el) => el.inert));
  const quotes = () =>
    calls.filter((c) => c.path === '/api/user/amount').length;
  const before = quotes();
  assert(before > 0);
  await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
  await page.waitForNetworkIdle({ idleTime: 550 });
  assert.equal(
    await page.$eval(preset, (el) => el.getAttribute('aria-pressed')),
    'false',
  );
  assert.equal(quotes(), before);
  assert.equal(await page.$('.app-sider'), null);
  await page.tap(preset);
  await page.waitForSelector(`${preset}[aria-pressed="true"]`);
});

test('侧栏内外独立滚动，关闭后恢复滚动，桌面折叠偏好不变', async (t) => {
  const { page } = await visit(t, 'topup', {
    width: 360,
    height: 568,
    role: 100,
    collapsed: true,
  });
  await page.tap(menu);
  await page.waitForSelector('.sidebar-nav');
  await swipeUp(page, 300, 486, 305);
  assert.equal(await page.evaluate(() => scrollY), 0);
  await swipeUp(page, 90, 415, 260);
  assert(await page.$eval('.sidebar-nav', (el) => el.scrollTop > 0));
  await tapText(page, '收起侧边栏');
  await page.waitForSelector('.app-sider', { hidden: true });
  assert.equal(
    await page.evaluate(() => localStorage.getItem('default_collapse_sidebar')),
    'true',
  );
  await swipeUp(page, 300, 486, 305);
  assert(await page.evaluate(() => scrollY > 0));
  await page.tap(menu);
  await page.waitForSelector('.sidebar-nav a[href="/console/log"]');
  await page.tap('.sidebar-nav a[href="/console/log"]');
  await page.waitForSelector('.usage-logs-page');
  assert.equal(await page.$('.app-sider'), null);
  assert.equal(await page.evaluate(() => scrollY), 0);
});

test('窄屏账单能填完整订单号，带状态搜索后仍能重置', async (t) => {
  const { page, calls } = await visit(t, 'topup', { width: 320, height: 568 });
  await tapText(page, '账单');
  const input = '.topup-history-modal input[placeholder="订单号 / 商品名"]';
  await page.waitForSelector(input, { visible: true });
  await settle(page);
  await page.tap(input);
  await page.keyboard.type('ORD-12345');
  await tapText(page, '筛选');
  await page.waitForSelector('.topup-history-modal .semi-select', {
    visible: true,
  });
  await settle(page);
  await page.tap('.topup-history-modal .semi-select');
  await tapText(page, '待支付', '.semi-select-option');
  await page.waitForFunction(() =>
    document
      .querySelector('.topup-history-modal .semi-select')
      .innerText.includes('待支付'),
  );
  await tapText(page, '搜索');
  const records = () =>
    calls.filter((c) => c.path === '/api/user/payment-records/self').at(-1)
      ?.params;
  await page.waitForNetworkIdle({ idleTime: 200 });
  assert.equal(records().get('keyword'), 'ORD-12345');
  assert.equal(records().get('status'), 'pending');
  assert(
    await page.$eval(input, (el) => el.clientWidth >= 100),
    '订单号输入框被筛选按钮挤占',
  );
  await tapText(page, '重置', '.topup-history-modal button');
  await page.waitForFunction(
    (sel) => document.querySelector(sel)?.value === '',
    {},
    input,
  );
  await page.waitForNetworkIdle({ idleTime: 150 });
  assert(!records().has('keyword') && !records().has('status'));
});

test('手机工单创建、查看详情、回复并退出', async (t) => {
  const { page, calls } = await visit(t, 'tickets', {
    width: 320,
    height: 568,
  });
  await tapText(page, '创建工单');
  await fits(page, '.semi-modal');
  await page.tap('.semi-modal input');
  await page.keyboard.type('test');
  await page.tap('.semi-modal .semi-select');
  await tapText(page, '接口问题', '.semi-select-option');
  await page.waitForSelector('.semi-select-option', { hidden: true });
  await page.tap('.semi-modal textarea');
  await page.keyboard.type('description');
  await tapText(page, '确定', '.semi-modal-footer button');
  await page.waitForSelector('#ticket-reply-body');
  await fits(page, '.semi-modal:has(#ticket-reply-body)');
  assert.equal(
    JSON.parse(calls.find((c) => c.path === '/api/ticket' && c.body).body)
      .category,
    'api',
  );
  await page.waitForSelector('.semi-modal:has(#subject)', { hidden: true });
  await page.tap('#ticket-reply-body');
  await page.keyboard.type('reply');
  await tapText(page, '发送回复');
  await page.waitForNetworkIdle({ idleTime: 250 });
  assert.deepEqual(
    JSON.parse(calls.find((c) => c.path === '/api/ticket/1/reply').body),
    { body: 'reply' },
  );
  await settle(page);
  await page.tap('.semi-modal-close');
  await page.waitForSelector('.semi-modal', { hidden: true });
});

for (const [route, path] of [
  ['log', '/api/log/self/'],
  ['task', '/api/task/self'],
  ['midjourney', '/api/mj/self/'],
]) {
  test(`${route}: 列设置左侧选项能切换`, async (t) => {
    const { page } = await visit(t, route);
    if (route !== 'log') await tapText(page, '显示操作项');
    await tapText(page, '列设置');
    await fits(page, '.semi-modal');
    const all = '.semi-modal .semi-checkbox';
    const states = async () => {
      await settle(page);
      return page.$$eval(all, (els) =>
        els.map((el) => el.querySelector('input').checked),
      );
    };
    const labels = await page.$$eval(all, (els) =>
      els.map((el) => el.innerText),
    );
    assert(!labels.some((label) => ['用户', '渠道'].includes(label)));
    assert(
      (await states()).every(Boolean),
      '普通用户的全选不应计入管理员专用列',
    );
    await page.tap(all);
    assert((await states()).every((v) => !v));
    await page.tap(all);
    assert((await states()).every(Boolean));
    const first = async () => {
      const [, option] = await page.$$(all);
      await option.tap();
    };
    await first();
    await tapText(page, '取消', '.semi-modal-footer button');
    await page.waitForSelector('.semi-modal', { hidden: true });
    await tapText(page, '列设置');
    await fits(page, '.semi-modal');
    assert((await states()).every(Boolean), '取消不能保存草稿');
    await first();
    await tapText(page, '确定', '.semi-modal-footer button');
    await page.waitForSelector('.semi-modal', { hidden: true });
    await tapText(page, '列设置');
    await fits(page, '.semi-modal');
    assert.equal((await states())[1], false, '确定后应保留选择');
  });
  test(`${route}: 滑到结束时间，选近 7 天后提交真实筛选`, async (t) => {
    const { page, calls } = await visit(t, route, { width: 360, height: 640 });
    if (route !== 'log') await tapText(page, '显示操作项');
    const times = await page.$$eval(
      '.semi-datepicker-range-input input',
      (fields) => fields.map((el) => el.scrollWidth - el.clientWidth),
    );
    assert(
      times.length === 2 && times.every((overflow) => overflow <= 1),
      '时间必须完整显示',
    );
    await page.tap('.semi-datepicker-range-input input');
    await fits(page, '.semi-portal .semi-datepicker');
    const grid = await (
      await page.$('.semi-datepicker-month-grid')
    ).boundingBox();
    await swipeUp(
      page,
      grid.x + 130,
      grid.y + grid.height - 15,
      grid.height - 35,
    );
    const end = '.semi-datepicker-month-grid-right';
    await page.tap(end + ' .semi-datepicker-switch-time');
    await page.waitForSelector(end + ' .semi-datepicker-tpk', {
      visible: true,
    });
    assert(
      await page.$eval(
        end + ' .semi-datepicker-tpk',
        (el) => el.clientHeight > 100,
      ),
    );
    await tapText(page, '近 7 天', '.semi-datepicker button');
    await page.tap('.semi-datepicker-footer button:last-child');
    await page.waitForSelector('.semi-portal .semi-datepicker', {
      hidden: true,
    });
    const requests = () => calls.filter((c) => c.path === path);
    const count = requests().length;
    await tapText(page, '查询');
    await page.waitForNetworkIdle({ idleTime: 200 });
    assert.equal(requests().length, count + 1);
    const query = requests().at(-1).params;
    assert.equal(query.get('p'), '1');
    assert(!query.has('channel_id'));
    const span =
      (query.get('end_timestamp') - query.get('start_timestamp')) /
      (route === 'midjourney' ? 1000 : 1);
    assert(Math.abs(span - 7 * 86400) < 2, `错误的时间跨度: ${span}`);
  });
}

test('横屏管理员可以选专用列，日期取消键可见且不改筛选', async (t) => {
  const { page, calls } = await visit(t, 'task', {
    width: 667,
    height: 375,
    role: 10,
  });
  await tapText(page, '显示操作项');
  await tapText(page, '列设置');
  await fits(page, '.semi-modal');
  const labels = await page.$$eval('.semi-modal .semi-checkbox', (els) =>
    els.map((e) => e.innerText),
  );
  assert(labels.includes('用户') && labels.includes('渠道'));
  await tapText(page, '用户', '.semi-modal .semi-checkbox');
  await tapText(page, '确定', '.semi-modal-footer button');
  await page.waitForSelector('.semi-modal', { hidden: true });
  const saved = await page.evaluate(() =>
    JSON.parse(localStorage.getItem('task-logs-table-columns-admin')),
  );
  assert.equal(saved.username, false);
  assert.equal(saved.channel, true);
  assert(calls.some((c) => c.path === '/api/task/'));
  const times = () =>
    page.$$eval('.semi-datepicker-range-input input', (fields) =>
      fields.map((e) => e.value),
    );
  const before = await times();
  await page.tap('.semi-datepicker-range-input input');
  await fits(page, '.semi-portal .semi-datepicker');
  const footer = '.semi-datepicker-footer';
  assert(
    await page.$eval(
      footer,
      (el) => el.getBoundingClientRect().bottom <= visualViewport.height + 1,
    ),
    '横屏操作栏超出视口',
  );
  await tapText(page, '近 7 天', '.semi-datepicker button');
  await tapText(page, '取消', footer + ' button');
  await page.waitForSelector(footer, { hidden: true });
  assert.deepEqual(await times(), before);
});

const paymentPath = '/api/user/payment-records/self';
function paymentPage(page = 1) {
  const items = Array.from({ length: page === 1 ? 10 : 1 }, (_, i) => {
    const id = (page - 1) * 10 + i + 1;
    return {
      id,
      trade_no: `BILL-${id}-20261213000000-0123456789ABCDEF`,
      record_type: 'topup',
      order_type: 'topup',
      payment_method: 'alipay',
      amount: 100,
      money: 49.99 + id,
      currency: 'CNY',
      status: id === 2 ? 'pending' : 'success',
      payment_amount_known: true,
      create_time: 1797088800,
    };
  });
  return { success: true, data: { items, page, total: 11, page_size: 10 } };
}

const billButton = '.wallet-page-toolbar button';
const billModal = '.topup-history-modal .semi-modal';
const billText = (page) => page.$eval(billModal, (el) => el.innerText);
const waitForBill = (page, text) =>
  page.waitForFunction(
    (sel, value) => document.querySelector(sel)?.innerText.includes(value),
    {},
    billModal,
    text,
  );

test('钱包配置晚到：按首屏的账单坐标仍能一次点开', async (t) => {
  const info = Promise.withResolvers();
  const { page } = await visit(t, 'topup', {
    respond: async (path, params, data) => {
      if (path !== '/api/user/topup/info') return;
      await info.promise;
      return { success: true, data: { ...data, enable_stripe_topup: true } };
    },
  });
  const point = async () =>
    page.$$eval(billButton, (els) => {
      const btn = els.find((e) => e.innerText === '账单');
      const { x, y, width, height } = btn.getBoundingClientRect();
      return [x + width / 2, y + height / 2];
    });
  await page.waitForSelector(billButton);
  await settle(page);
  const pos = await point();
  info.resolve();
  await page.waitForSelector('.wallet-status-dot');
  await settle(page);
  assert.deepEqual(await point(), pos, '自动充值配置不能推走账单按钮');
  await page.touchscreen.tap(...pos);
  await fits(page, billModal);
});

test('账单首屏：慢请求不闪空表，金额和状态同屏，展开单号、翻页、滚动后能关闭', async (t) => {
  const gate = Promise.withResolvers();
  const { page, calls } = await visit(t, 'topup', {
    width: 320,
    height: 568,
    respond: async (path, params) => {
      if (path !== paymentPath) return;
      await gate.promise;
      return paymentPage(Number(params.get('p')));
    },
  });
  await tapText(page, '账单', billButton);
  await fits(page, billModal);
  const initial = await billText(page);
  gate.resolve();
  assert(!initial.includes('暂无支付记录'));
  await waitForBill(page, '¥50.99');
  const row = '.payment-records-mobile summary';
  await fits(page, row);
  assert.match(await page.$eval(row, (el) => el.innerText), /成功/);
  assert(
    await page.$eval(
      row,
      (el) => el.getBoundingClientRect().bottom <= visualViewport.height,
    ),
  );
  await page.tap(row);
  await waitForBill(page, 'BILL-1-20261213000000-0123456789ABCDEF');
  assert(!/标记异常|补单/.test(await billText(page)));
  await tapText(
    page,
    '申请发票',
    '.payment-records-mobile details[open] button',
  );
  await fits(page, '.wallet-bill-apply .semi-modal');
  assert(
    await page.$eval(
      '.wallet-bill-apply .semi-modal-close',
      (el) => el.getBoundingClientRect().top >= 0,
    ),
  );
  await page.tap('.wallet-bill-apply .semi-modal-close');
  await page.waitForSelector('.wallet-bill-apply .semi-modal', {
    hidden: true,
  });
  await page.tap(row);
  await swipeUp(page, 175, 474, 300);
  assert(
    await page.$eval(
      '.wallet-bills-dialog [role=tabpanel][aria-hidden=false]',
      (el) => el.scrollTop > 0,
    ),
    '手指滑动应滚动账单内容，而不是依赖自动定位',
  );
  assert(
    await page.$eval(
      '.topup-history-modal .semi-modal-close',
      (el) => el.getBoundingClientRect().top >= 0,
    ),
  );
  const next = '.payment-records-mobile .semi-page-next';
  for (let i = 0; i < 4; i++) {
    if (
      await page.$eval(
        next,
        (el) => el.getBoundingClientRect().bottom <= visualViewport.height - 16,
      )
    )
      break;
    await swipeUp(page, 175, 474, 300);
  }
  assert(
    await page.$eval(next, (el) => {
      const r = el.getBoundingClientRect();
      return el.contains(
        document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2),
      );
    }),
    '手指可以滑到下一页按钮',
  );
  await page.tap(next);
  await waitForBill(page, '¥60.99');
  assert.equal(
    calls
      .filter((c) => c.path === paymentPath)
      .at(-1)
      .params.get('p'),
    '2',
  );
  assert(!calls.some((c) => c.path === '/api/user/payment-records'));
  await page.tap('.topup-history-modal .semi-modal-close');
  await page.waitForSelector(billModal, { hidden: true });
  assert.notEqual(
    await page.evaluate(() => document.body.style.overflow),
    'hidden',
  );
});

test('账单请求失败后可重试，关闭重开不复用上一次请求', async (t) => {
  const gate = Promise.withResolvers();
  let count = 0;
  const { page } = await visit(t, 'topup', {
    respond: async (path) => {
      if (path !== paymentPath) return;
      if (++count === 1) return { success: false, message: '加载支付记录失败' };
      if (count === 2) {
        await gate.promise;
        return paymentPage(1);
      }
      return paymentPage(2);
    },
  });
  await tapText(page, '账单', billButton);
  await fits(page, billModal);
  assert((await billText(page)).includes('加载支付记录失败'));
  assert(!(await billText(page)).includes('暂无支付记录'));
  await tapText(page, '重试', billModal + ' button');
  await page.tap('.topup-history-modal .semi-modal-close');
  await page.waitForSelector(billModal, { hidden: true });
  await tapText(page, '账单', billButton);
  await fits(page, billModal);
  gate.resolve();
  await page.waitForNetworkIdle({ idleTime: 250 });
  const text = await billText(page);
  assert(text.includes('¥60.99') && !text.includes('¥50.99'));
});

test('管理员点账单保留管理范围，操作只在展开后可见', async (t) => {
  const { page, calls } = await visit(t, 'topup', {
    role: 10,
    respond: (path) =>
      path === '/api/user/payment-records' ? paymentPage() : undefined,
  });
  await tapText(page, '账单', billButton);
  await fits(page, billModal);
  assert(!calls.some((c) => c.path === paymentPath));
  assert(!/补单/.test(await billText(page)));
  await page.tap('.payment-records-mobile details:nth-of-type(2) summary');
  await waitForBill(page, '补单');
  assert(!calls.some((c) => c.path.includes('/complete')));
  await page.tap('.wallet-bills-dialog .semi-modal-close');
  await page.waitForSelector(billModal, { hidden: true });
  await tapText(page, '申请发票', billButton);
  await fits(page, billModal);
  assert.equal(
    await page.$eval(
      '.wallet-bills-dialog .semi-tabs-tab-active',
      (el) => el.innerText,
    ),
    '发票',
  );
  await page.tap('.wallet-bills-dialog .semi-modal-close');
  await page.waitForSelector(billModal, { hidden: true });
  calls.length = 0;
  await tapText(page, '账单', billButton);
  await fits(page, billModal);
  assert.equal(
    await page.$eval(
      '.wallet-bills-dialog .semi-tabs-tab-active',
      (el) => el.innerText,
    ),
    '支付记录',
  );
  assert(
    !calls.some(
      (c) =>
        c.path === '/api/user/invoices' && c.params.get('page_size') === '10',
    ),
  );
});

const billPane = '.wallet-bills-dialog [role=tabpanel][aria-hidden=false]';
const billTabs = '.wallet-bills-dialog [role=tab]';
const invoicePath = '/api/user/invoices/self';
const eligiblePath = '/api/user/invoices/eligible-orders';
const reviewPath = '/api/user/aff-withdrawals';
const myWithdrawalsPath = `${reviewPath}/self`;
const recordsResponse = (items, total = items.length) => ({
  success: true,
  data: { items, total, page: 1, page_size: 10 },
});
const withdrawal = {
  id: 12,
  user_id: 7,
  status: 'pending',
  created_at: 1797088800,
  amount_cents: 3750,
  quota: 30000000,
  alipay_account: 'demo01234567890123456789@example.invalid',
  alipay_name: '模拟本人',
};
const invoice = {
  id: 42,
  title: '本地模拟测试有限公司',
  title_type: 'company',
  tax_number: 'SAMPLE123456789123',
  email: 'demo012345678901234567890@example.invalid',
  total_money: 125.38,
  status: 'pending',
  created_at: 1797088800,
  items: [{ id: 1, trade_no: 'BILL-20261213000000-0123456789ABCDEF' }],
};
const activeBillText = (page) => page.$eval(billPane, (el) => el.innerText);

async function switchBillTab(page, label) {
  await tapText(page, label, billTabs);
  await page.waitForFunction(
    (label) =>
      document.querySelector('.wallet-bills-dialog .semi-tabs-tab-active')
        ?.innerText === label,
    {},
    label,
  );
  await settle(page);
}

async function assertFitsPane(page, selector) {
  await fits(page, selector);
  assert.deepEqual(
    await page.$eval(selector, (root) =>
      [root, ...root.querySelectorAll('*')]
        .filter(
          (el) =>
            el.clientWidth &&
            el.scrollWidth > el.clientWidth + 2 &&
            ['auto', 'scroll'].includes(getComputedStyle(el).overflowX),
        )
        .map((el) => [el.className, el.clientWidth, el.scrollWidth]),
    ),
    [],
    '核对金额和操作不应横向滚动',
  );
}

test('管理员在个人与审核间切换，迟到的个人响应不能覆盖审核记录', async (t) => {
  const pending = Promise.withResolvers();
  const { page, calls } = await visit(t, 'topup', {
    role: 10,
    width: 430,
    respond: async (path, params) => {
      if (path === myWithdrawalsPath) {
        await pending.promise;
        return recordsResponse([withdrawal]);
      }
      if (path === reviewPath && params.get('page_size') === '10')
        return recordsResponse([
          {
            ...withdrawal,
            id: 22,
            user_id: 9,
            username: '审核对象',
            amount_cents: 8110,
            alipay_name: '模拟审核',
          },
        ]);
    },
  });
  try {
    await tapText(page, '账单', billButton);
    await switchBillTab(page, '我的提现记录');
    // 请求拦截器在响应放行前不会通知后注册的 waitForRequest。
    assert(calls.some((c) => c.path === myWithdrawalsPath));
    assert(await page.$(`${billPane} [role=status]`));
    await switchBillTab(page, '提现审核');
    await waitForBill(page, '¥81.10');
  } finally {
    pending.resolve();
  }
  await page.waitForNetworkIdle({ idleTime: 200 });
  const text = await activeBillText(page);
  assert(text.includes('¥81.10') && !text.includes('¥37.50'), text);
  await page.tap(`${billPane} summary`);
  await waitForBill(page, '审核对象');
  await assertFitsPane(page, billPane);
  await tapText(page, '驳回', `${billPane} details[open] button`);
  await page.waitForSelector(
    '.topup-history-modal:not(.wallet-bills-dialog) .semi-modal',
  );
  await page.keyboard.press('Escape');
  await page.waitForSelector(
    '.topup-history-modal:not(.wallet-bills-dialog) .semi-modal',
    { hidden: true },
  );
  assert((await activeBillText(page)).includes('审核对象'));
  assert(
    !calls.some(
      (c) => c.path.endsWith('/reject') || c.path.endsWith('/approve'),
    ),
  );
});

test('发票重开重新查询，旧请求不会覆盖新结果，窄屏能看详情和本人提现', async (t) => {
  const gate = Promise.withResolvers();
  let count = 0;
  const { page, calls } = await visit(t, 'topup', {
    width: 320,
    height: 600,
    respond: async (path, params) => {
      if (path === invoicePath && params.get('page_size') === '10') {
        if (++count === 1) {
          await gate.promise;
          return recordsResponse([
            { ...invoice, title: '旧申请', total_money: 200 },
          ]);
        }
        return recordsResponse([
          invoice,
          { ...invoice, id: 43, title: '第二笔' },
        ]);
      }
      if (path === `${invoicePath}/42`) return { success: true, data: invoice };
      if (path === myWithdrawalsPath) return recordsResponse([withdrawal]);
    },
  });
  try {
    await tapText(page, '申请发票', billButton);
    await fits(page, billModal);
    await page.tap('.wallet-bills-dialog .semi-modal-close');
    await page.waitForSelector(billModal, { hidden: true });
    await tapText(page, '申请发票', billButton);
    await fits(page, billModal);
  } finally {
    gate.resolve();
  }
  await page.waitForNetworkIdle({ idleTime: 200 });
  assert.equal(count, 2);
  const text = await activeBillText(page);
  assert(text.includes('¥125.38') && !text.includes('旧申请'), text);
  await page.tap(`${billPane} summary`);
  await assertFitsPane(page, billPane);
  await tapText(page, '详情', `${billPane} details[open] button`);
  await page.waitForSelector(
    '.topup-history-modal:not(.wallet-bills-dialog) .semi-modal',
  );
  await settle(page);
  assert(calls.some((c) => c.path === `${invoicePath}/42`));
  await page.keyboard.press('Escape');
  await page.waitForSelector(
    '.topup-history-modal:not(.wallet-bills-dialog) .semi-modal',
    { hidden: true },
  );
  await switchBillTab(page, '提现订单');
  await waitForBill(page, '¥37.50');
  await page.tap(`${billPane} summary`);
  await assertFitsPane(page, billPane);
  assert(!(await activeBillText(page)).includes(withdrawal.alipay_account));
  assert(
    !calls.some(
      (c) => c.path === reviewPath || c.path === '/api/user/invoices',
    ),
  );
});

test('连续从两笔支付申请开票，勾选、金额和 Esc 返回层级正确', async (t) => {
  const gate = Promise.withResolvers();
  let count = 0;
  const [first, , third, fourth] = paymentPage().data.items;
  const { page, calls } = await visit(t, 'topup', {
    width: 360,
    respond: async (path) => {
      if (path === paymentPath) return paymentPage();
      if (path !== eligiblePath) return;
      if (++count === 1) {
        await gate.promise;
        return recordsResponse([first]);
      }
      return recordsResponse([third, fourth]);
    },
  });
  const child = '.wallet-bill-apply .semi-modal';
  const apply = async (index) => {
    const row = `${billPane} details:nth-of-type(${index})`;
    await page.tap(row + ' summary');
    await tapText(page, '申请发票', row + ' button');
    await fits(page, child);
  };
  try {
    await tapText(page, '账单', billButton);
    await fits(page, billModal);
    await apply(1);
    await page.tap('.wallet-bill-apply .semi-modal-close');
    await page.waitForSelector(child, { hidden: true });
    await page.tap(`${billPane} summary`);
    await apply(3);
  } finally {
    gate.resolve();
  }
  await page.waitForNetworkIdle({ idleTime: 200 });
  assert.equal(count, 2);
  assert.deepEqual(
    calls
      .filter((c) => c.path === eligiblePath)
      .map((c) => [
        c.params.get('preferred_order_type'),
        c.params.get('preferred_order_id'),
      ]),
    [
      ['topup', '1'],
      ['topup', '3'],
    ],
  );
  const childText = () => page.$eval(child, (el) => el.innerText);
  assert.match(await childText(), /已选 1 笔订单\s+金额 ¥52.99/);
  await assertFitsPane(page, '.wallet-bill-apply .semi-modal-body');
  await page.tap('.wallet-bill-apply tbody tr:nth-child(2) .semi-checkbox');
  assert.match(await childText(), /已选 2 笔订单\s+金额 ¥106.98/);
  await page.keyboard.press('Escape');
  await page.waitForSelector(child, { hidden: true });
  await settle(page);
  assert((await activeBillText(page)).includes(third.trade_no));
  await page.keyboard.press('Escape');
  await page.waitForSelector(billModal, { hidden: true });
  assert(!calls.some((c) => c.path === '/api/user/invoices'));
});

test('支付记录按订单类型和原单号关联发票，不能把发票明细 ID 当成订单 ID', async (t) => {
  const { page } = await visit(t, 'topup', {
    respond: (path) => {
      if (path === paymentPath) return paymentPage();
      if (path === invoicePath)
        return recordsResponse([
          {
            id: 77,
            status: 'invoiced',
            items: [
              {
                id: 3,
                order_id: 1,
                order_type: 'topup',
                source_type: 'system_order',
              },
            ],
          },
          {
            id: 78,
            status: 'invoiced',
            items: [
              {
                id: 31,
                order_id: 3,
                order_type: 'sellable_token_purchase',
                source_type: 'system_order',
              },
            ],
          },
          {
            id: 79,
            status: 'rejected',
            items: [
              {
                id: 41,
                order_id: 1,
                order_type: 'topup',
                source_type: 'system_order',
              },
            ],
          },
          {
            id: 80,
            status: 'pending',
            items: [
              {
                id: 42,
                order_id: 4,
                order_type: 'topup',
                source_type: 'system_order',
              },
            ],
          },
        ]);
    },
  });
  await tapText(page, '账单', billButton);
  await fits(page, billModal);
  await page.waitForNetworkIdle({ idleTime: 200 });
  for (const [index, label] of [
    [1, '已开票'],
    [3, '申请发票'],
    [4, '申请中'],
  ]) {
    const row = `${billPane} details:nth-of-type(${index})`;
    await page.tap(row + ' summary');
    const text = await page.$eval(row, (el) => el.innerText);
    assert(text.includes(label), text);
    if (index !== 3) assert(!text.includes('申请发票'));
    await page.tap(row + ' summary');
  }
});

test('当前页自带发票状态时，不额外下载发票列表，只有未开票订单允许申请', async (t) => {
  const { page, calls } = await visit(t, 'topup', {
    respond: (path) => {
      if (path !== paymentPath) return;
      const [first, , third, fourth] = paymentPage().data.items;
      return recordsResponse([
        { ...first, invoice_status: 'invoiced' },
        { ...third, invoice_status: 'pending' },
        { ...fourth, invoice_status: '' },
      ]);
    },
  });
  await tapText(page, '账单', billButton);
  await fits(page, billModal);
  for (const [index, label] of [
    [1, '已开票'],
    [2, '申请中'],
    [3, '申请发票'],
  ]) {
    const row = `${billPane} details:nth-of-type(${index})`;
    await page.tap(row + ' summary');
    const text = await page.$eval(row, (el) => el.innerText);
    assert(text.includes(label), text);
    if (index !== 3) assert(!text.includes('申请发票'));
    await page.tap(row + ' summary');
  }
  assert.equal(
    calls
      .find((c) => c.path === paymentPath)
      .params.get('include_invoice_status'),
    '1',
  );
  assert(!calls.some((c) => c.path === invoicePath));
});

test('提现审核的用户名、页码、迟到错误不能带入我的提现', async (t) => {
  const gate = Promise.withResolvers();
  const { page, calls } = await visit(t, 'topup', {
    role: 10,
    width: 430,
    respond: async (path, params) => {
      if (path === myWithdrawalsPath) return recordsResponse([withdrawal]);
      if (path !== reviewPath || params.get('page_size') !== '10') return;
      if (params.get('p') === '2') {
        await gate.promise;
        return { success: false, message: '审核查询失败' };
      }
      return recordsResponse(
        [
          {
            ...withdrawal,
            amount_cents: 9700,
            user_id: 9,
            username: 'filter-name',
          },
        ],
        11,
      );
    },
  });
  try {
    await tapText(page, '账单', billButton);
    await switchBillTab(page, '提现审核');
    await waitForBill(page, '¥97.00');
    await page.tap(`${billPane} input[placeholder="ID/用户名"]`);
    await page.keyboard.type('filter-name');
    await tapText(page, '搜索', `${billPane} button`);
    await page.waitForNetworkIdle({ idleTime: 150 });
    await waitForBill(page, '¥97.00');
    await page.tap(`${billPane} .semi-page-next`);
    await page.waitForSelector(`${billPane} [role=status]`);
    await switchBillTab(page, '我的提现记录');
    await waitForBill(page, '¥37.50');
  } finally {
    gate.resolve();
  }
  await page.waitForNetworkIdle({ idleTime: 200 });
  const review = calls.filter((c) => c.path === reviewPath).at(-1).params;
  assert.equal(review.get('p'), '2');
  assert.equal(review.get('username'), 'filter-name');
  const personal = calls.find((c) => c.path === myWithdrawalsPath).params;
  assert.equal(personal.get('p'), '1');
  assert(!personal.has('username'));
  await page.tap(`${billPane} summary`);
  const text = await activeBillText(page);
  assert(text.includes('¥37.50') && !/¥97.00|通过|驳回/.test(text), text);
  assert(
    !(await page.evaluate(() => document.body.innerText)).includes(
      '审核查询失败',
    ),
  );
});

test('可开票订单查询失败能原地重试，同时保留申请表和当前订单', async (t) => {
  let count = 0;
  const { page } = await visit(t, 'topup', {
    respond: (path) => {
      if (path === paymentPath) return paymentPage();
      if (path === eligiblePath)
        return ++count === 1
          ? { success: false, message: '查询失败' }
          : recordsResponse([paymentPage().data.items[0]]);
    },
  });
  await tapText(page, '账单', billButton);
  await fits(page, billModal);
  await page.tap(`${billPane} summary`);
  await tapText(page, '申请发票', `${billPane} details[open] button`);
  const child = '.wallet-bill-apply';
  const title = `${child} input[placeholder="请输入发票抬头"]`;
  await fits(page, title);
  await page.tap(title);
  await page.keyboard.type('QA');
  await tapText(page, '重试', `${child} button`);
  await page.waitForSelector(`${child} tbody tr`);
  assert.equal(count, 2);
  assert.equal(await page.$eval(title, (el) => el.value), 'QA');
  assert.match(
    await page.$eval(child, (el) => el.innerText),
    /已选 1 笔订单\s+金额 ¥50.99/,
  );
});
