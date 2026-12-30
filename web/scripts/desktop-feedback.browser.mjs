import assert from 'node:assert/strict';
import puppeteer from 'puppeteer-core';
import { startBuiltPreview } from './built-preview.mjs';

// Run after `bun run build`. Without DESKTOP_FEEDBACK_TEST_URL the script serves
// the built dist on a random loopback port and closes it afterwards.
// All account/API responses are isolated fixtures; no production submission.
const previewServer = process.env.DESKTOP_FEEDBACK_TEST_URL
  ? null
  : await startBuiltPreview();
const base = (
  process.env.DESKTOP_FEEDBACK_TEST_URL || previewServer.base
).replace(/\/$/, '');
const browser = await puppeteer.launch({
  executablePath:
    process.env.CHROME_PATH ||
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  headless: true,
});
const pageErrors = [];
const queries = [];
const patches = [];
const ticketCreates = [];
let failList = false;
let unreadCalls = 0;
let failSave = false;
let failCreateTicket = false;
let row = {
  id: 11,
  userId: 7,
  reportId: 'a7149591-4139-4c52-a0a2-1fa4ae45958b',
  description: '模型切换失败 <script>window.__feedbackInjected=true</script>',
  appVersion: '0.1.108',
  platform: 'macos',
  context: { view: 'home', tool: 'dsh' },
  errors: [
    {
      occurredAt: '2026-10-26T01:00:00Z',
      source: 'toast',
      message: 'error sending request for https://meta-api.vip/api/user/models',
    },
  ],
  status: 'pending',
  ticketId: 0,
  createdAt: 1792976400,
  updatedAt: 1792976400,
};
let linkedTicket = null;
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

async function fixture(role = 10, width = 1280, adminPermissions = null) {
  const page = await browser.newPage();
  await page.setViewport({ width, height: 900 });
  page.on('pageerror', (error) => pageErrors.push(error.message));
  page.setDefaultTimeout(12000);
  const userPayload = {
    id: 7,
    username: 'feedback-fixture',
    role,
    group: 'default',
    ...(adminPermissions ? { admin_permissions: adminPermissions } : {}),
  };
  await page.evaluateOnNewDocument(
    (status, userPayload) => {
      localStorage.setItem('site-language', 'zh-CN');
      localStorage.setItem('i18nextLng', 'zh-CN');
      localStorage.setItem('status', JSON.stringify(status));
      localStorage.setItem('user', JSON.stringify(userPayload));
      localStorage.setItem('newapi:user-onboarding:regular:v1:user:7', 'done');
      localStorage.setItem('newapi:user-onboarding:admin:v1:user:7', 'done');
      localStorage.setItem('theme-mode', 'light');
    },
    status,
    userPayload,
  );
  await page.setRequestInterception(true);
  page.on('request', async (request) => {
    const url = new URL(request.url());
    if (url.origin !== base) return request.abort();
    if (!url.pathname.startsWith('/api/')) return request.continue();
    let result = { success: true, data: {} };
    if (url.pathname === '/api/status')
      result = { success: true, data: status };
    else if (url.pathname === '/api/user/self')
      result.data = {
        ...userPayload,
        permissions: {},
        setting: '{}',
      };
    else if (url.pathname === '/api/notice') result.data = '';
    else if (url.pathname === '/api/user/retirement_notices') result.data = [];
    else if (url.pathname === '/api/admin/ticket/unread') {
      unreadCalls += 1;
      result.data = {
        count: 0,
        pending_count: linkedTicket ? 1 : 0,
        partner_pending_count: 0,
        desktop_feedback_pending_count: row.status === 'pending' ? 1 : 0,
      };
    } else if (url.pathname === '/api/admin/ticket') {
      result.data = {
        tickets: linkedTicket ? [linkedTicket] : [],
        total: linkedTicket ? 1 : 0,
        page: 1,
      };
    } else if (url.pathname === '/api/admin/ticket/88') {
      result.data = {
        ticket: linkedTicket,
        messages: [
          {
            id: 1,
            ticket_id: 88,
            sender_id: 7,
            sender_role: 'user',
            body: '已由客户端反馈 #11 生成工单，方便后续跟进与沟通。',
            is_internal: false,
            created_at: 1792976500,
          },
        ],
        logs: [],
        desktop_feedback_id: 11,
      };
    } else if (url.pathname === '/api/admin/ticket/88/attachments') {
      result.data = [];
    } else if (url.pathname === '/api/desktop-feedback/') {
      queries.push(url.search);
      result = failList
        ? { success: false, message: 'fixture list unavailable' }
        : {
            success: true,
            data: {
              page: Number(url.searchParams.get('p')),
              page_size: 20,
              total: 1,
              items: [row],
            },
          };
    } else if (url.pathname === '/api/desktop-feedback/11/ticket') {
      ticketCreates.push(request.method());
      if (failCreateTicket) {
        result = { success: false, message: 'fixture ticket unavailable' };
      } else {
        const created = !linkedTicket;
        if (!linkedTicket) {
          linkedTicket = {
            id: 88,
            user_id: row.userId,
            subject: '[客户端反馈 #11] 模型切换失败',
            category: 'other',
            status: 'in_progress',
            assignee: 7,
            request_id: '',
            user_unread: true,
            staff_unread: false,
            last_message_at: 1792976500,
            status_updated_at: 1792976500,
            created_at: 1792976500,
            updated_at: 1792976500,
          };
        }
        row = {
          ...row,
          ticketId: 88,
          status: row.status === 'pending' ? 'in_progress' : row.status,
        };
        result = {
          success: true,
          data: { ticketId: 88, created, feedback: row },
        };
      }
    } else if (url.pathname === '/api/desktop-feedback/11') {
      if (request.method() === 'PATCH') {
        const body = JSON.parse(request.postData());
        patches.push(body);
        if (failSave)
          result = { success: false, message: 'fixture save unavailable' };
        else {
          row = { ...row, status: body.status };
          result.data = row;
        }
      } else result.data = row;
    }
    return request.respond({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(result),
    });
  });
  await page.goto(`${base}/console/desktop-feedback`, {
    waitUntil: 'networkidle0',
  });
  if (role >= 10) {
    // 旧入口已并入「工单管理 → 客户端反馈」页签。
    await page.waitForFunction(
      () =>
        location.pathname === '/console/ticket-admin' &&
        new URLSearchParams(location.search).get('tab') === 'desktop-feedback',
    );
  }
  return page;
}
async function clickText(page, text) {
  const clicked = await page.evaluate((text) => {
    const button = [...document.querySelectorAll('button')].find(
      (button) => button.textContent.trim() === text,
    );
    if (!button) return false;
    button.click();
    return true;
  }, text);
  assert.ok(clicked, `button ${text}`);
}
try {
  const page = await fixture();
  await page.waitForFunction(() =>
    document.body.innerText.includes('模型切换失败'),
  );
  await page.screenshot({
    path: '/tmp/newapi-desktop-feedback-list.png',
    fullPage: true,
  });
  assert.equal(await page.evaluate(() => window.__feedbackInjected), undefined);
  await page.type('input[aria-label="版本"]', '0.1.108');
  await clickText(page, '查询');
  await page.waitForFunction(
    () => !document.querySelector('.semi-spin-spinning'),
  );
  await page.waitForNetworkIdle();
  assert.ok(queries.some((query) => query.includes('appVersion=0.1.108')));
  await clickText(page, '查看详情');
  await page.waitForFunction(() =>
    document.body.innerText.includes('error sending request'),
  );
  assert.equal(await page.evaluate(() => window.__feedbackInjected), undefined);
  await page.screenshot({
    path: '/tmp/newapi-desktop-feedback.png',
    fullPage: true,
  });
  await page.click('.semi-modal .semi-select');
  await page.waitForSelector('.semi-select-option');
  for (const option of await page.$$('.semi-select-option')) {
    if (
      (await option.evaluate((element) => element.textContent.trim())) ===
      '已解决'
    ) {
      await option.click();
      break;
    }
  }
  await page.waitForFunction(() =>
    [...document.querySelectorAll('.semi-modal button')].some(
      (button) => button.textContent.trim() === '保存' && !button.disabled,
    ),
  );
  failSave = true;
  await clickText(page, '保存');
  await page.waitForFunction(() =>
    document.body.innerText.includes('fixture save unavailable'),
  );
  assert.equal(row.status, 'pending');
  failSave = false;
  await page.waitForFunction(() =>
    document
      .querySelector('.ticket-workbench-tabs .semi-tabs-tab-active')
      ?.textContent.includes('1'),
  );
  const unreadBeforeSave = unreadCalls;
  await clickText(page, '保存');
  await page.waitForNetworkIdle();
  assert.ok(
    unreadCalls > unreadBeforeSave,
    'saving feedback status refreshes the shared staff counts',
  );
  await page.waitForFunction(
    () =>
      !document.querySelector(
        '.ticket-workbench-tabs .semi-tabs-tab-active .ticket-workbench-count',
      ),
  );
  assert.deepEqual(patches, [{ status: 'resolved' }, { status: 'resolved' }]);
  assert.equal(row.status, 'resolved');
  await page.click('.semi-modal-close');
  failList = true;
  await clickText(page, '刷新');
  await page.waitForFunction(() =>
    document.body.innerText.includes('fixture list unavailable'),
  );
  assert.equal(
    await page.evaluate(() =>
      document
        .querySelector('.semi-table')
        ?.textContent.includes('模型切换失败'),
    ),
    false,
  );
  failList = false;
  await clickText(page, '刷新');
  await page.waitForFunction(() =>
    document.body.innerText.includes('模型切换失败'),
  );
  // Reset to pending so one-click ticket conversion also verifies pending -> in_progress & count transfer.
  row = { ...row, status: 'pending', ticketId: 0 };
  await clickText(page, '刷新');
  await page.waitForFunction(() =>
    [...document.querySelectorAll('button')].some(
      (button) => button.textContent.trim() === '生成工单',
    ),
  );
  // Failure path shows error banner and leaves row unconverted.
  failCreateTicket = true;
  await clickText(page, '生成工单');
  await page.waitForFunction(() =>
    document.body.innerText.includes('fixture ticket unavailable'),
  );
  assert.equal(row.ticketId, 0);
  // Retry succeeds, refreshes shared counts, and opens the generated ticket detail directly.
  failCreateTicket = false;
  const unreadBeforeConvert = unreadCalls;
  await clickText(page, '生成工单');
  await page.waitForFunction(
    () =>
      location.pathname === '/console/ticket-admin' &&
      new URLSearchParams(location.search).get('tab') === 'tickets' &&
      new URLSearchParams(location.search).get('id') === '88' &&
      document.body.innerText.includes('关联客户端反馈') &&
      document.body.innerText.includes('#11'),
  );
  assert.ok(
    unreadCalls > unreadBeforeConvert,
    'converting feedback to ticket refreshes shared staff counts',
  );
  assert.deepEqual(ticketCreates, ['POST', 'POST']);
  assert.equal(row.status, 'in_progress');
  assert.equal(row.ticketId, 88);
  // Back-link in TicketAdminDetail jumps directly to feedback #11 detail modal with ticket link.
  await page.evaluate(() => {
    const link = [
      ...document.querySelectorAll('.semi-modal .semi-typography-link'),
    ].find((el) => el.textContent.trim() === '#11');
    if (!link) throw new Error('missing feedback back-link #11');
    link.click();
  });
  await page.waitForFunction(
    () =>
      new URLSearchParams(location.search).get('tab') === 'desktop-feedback' &&
      new URLSearchParams(location.search).get('id') === '11' &&
      document.body.innerText.includes('前往工单 #88'),
  );
  await page.click('.semi-modal-close');
  await page.waitForFunction(() =>
    [...document.querySelectorAll('button')].some(
      (button) => button.textContent.trim() === '工单 #88',
    ),
  );
  await clickText(page, '工单 #88');
  await page.waitForFunction(
    () =>
      new URLSearchParams(location.search).get('tab') === 'tickets' &&
      new URLSearchParams(location.search).get('id') === '88',
  );
  await page.goBack();
  await page.waitForFunction(
    () =>
      new URLSearchParams(location.search).get('tab') === 'desktop-feedback',
  );
  // Also verify one-click conversion directly inside the feedback detail modal.
  row = { ...row, status: 'pending', ticketId: 0 };
  linkedTicket = null;
  await clickText(page, '刷新');
  await page.waitForFunction(() =>
    [...document.querySelectorAll('button')].some(
      (button) => button.textContent.trim() === '生成工单',
    ),
  );
  await clickText(page, '查看详情');
  await page.waitForFunction(() =>
    [...document.querySelectorAll('.semi-modal button')].some(
      (button) => button.textContent.trim() === '生成工单',
    ),
  );
  await page.evaluate(() => {
    const button = [...document.querySelectorAll('.semi-modal button')].find(
      (el) => el.textContent.trim() === '生成工单',
    );
    if (!button) throw new Error('missing modal create ticket button');
    button.click();
  });
  await page.waitForFunction(
    () =>
      location.pathname === '/console/ticket-admin' &&
      new URLSearchParams(location.search).get('tab') === 'tickets' &&
      new URLSearchParams(location.search).get('id') === '88',
  );
  await page.screenshot({
    path: '/tmp/newapi-desktop-feedback-ticket.png',
    fullPage: true,
  });
  await page.goBack();
  await page.waitForFunction(
    () =>
      new URLSearchParams(location.search).get('tab') === 'desktop-feedback',
  );
  await page.setViewport({ width: 390, height: 844 });
  await page.screenshot({
    path: '/tmp/newapi-desktop-feedback-mobile.png',
    fullPage: true,
  });
  await page.close();

  // Feedback-only staff (no ticket.read / ticket.write) sees neither create button nor clickable ticket button.
  row = { ...row, ticketId: 0 };
  const feedbackOnly = await fixture(10, 1280, ['desktop_feedback.manage']);
  await feedbackOnly.waitForFunction(() =>
    document.body.innerText.includes('模型切换失败'),
  );
  assert.equal(
    await feedbackOnly.evaluate(() =>
      [...document.querySelectorAll('button')].some(
        (button) => button.textContent.trim() === '生成工单',
      ),
    ),
    false,
    'staff without ticket.write must not see create ticket button',
  );
  row = { ...row, ticketId: 88 };
  await clickText(feedbackOnly, '刷新');
  await feedbackOnly.waitForFunction(() =>
    document.body.innerText.includes('工单 #88'),
  );
  assert.equal(
    await feedbackOnly.evaluate(() =>
      [...document.querySelectorAll('button')].some(
        (button) => button.textContent.trim() === '工单 #88',
      ),
    ),
    false,
    'staff without ticket.read must see read-only tag instead of clickable button',
  );
  await feedbackOnly.close();

  const before = queries.length;
  const ordinary = await fixture(1);
  assert.ok(!ordinary.url().includes('/console/desktop-feedback'));
  assert.ok(!ordinary.url().includes('/console/ticket-admin'));
  assert.equal(
    queries.length,
    before,
    'ordinary users never load admin feedback',
  );
  await ordinary.close();
  assert.deepEqual(pageErrors, []);
  console.log(
    'Desktop feedback browser checks passed: legacy route redirect, filters, details, escaped text, failed/successful status save, failed/retried listing, one-click ticket creation & round-trip links, RBAC button visibility, mobile layout, admin route.',
  );
} finally {
  await browser.close();
  await previewServer?.close();
}
