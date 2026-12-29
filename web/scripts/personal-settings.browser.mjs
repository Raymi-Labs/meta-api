/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import puppeteer from 'puppeteer-core';
import { startBuiltPreview } from './built-preview.mjs';

const previewServer = process.env.CONSOLE_LAYOUT_TEST_URL
  ? null
  : await startBuiltPreview();
const base = (
  process.env.CONSOLE_LAYOUT_TEST_URL || previewServer.base
).replace(/\/$/, '');
const shotsDir = process.env.CONSOLE_LAYOUT_SCREENSHOTS || '';
if (shotsDir) await fs.mkdir(shotsDir, { recursive: true });

const browser = await puppeteer.launch({
  executablePath:
    process.env.CHROME_PATH ||
    process.env.PUPPETEER_EXECUTABLE_PATH ||
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  headless: true,
  args: process.env.CI ? ['--no-sandbox'] : [],
});

const statusData = {
  system_name: 'Meta API',
  footer_html: '',
  logo: '/logo.png',
  chats: '[]',
  server_address: base,
  quota_per_unit: 500000,
  price: 1,
  usd_exchange_rate: 7,
  quota_display_type: 'USD',
  setup: true,
  enterprise_enabled: true,
};

async function waitForScrollSettle(page) {
  await page.evaluate(
    () =>
      new Promise((resolve) => {
        const ws = document.querySelector('.app-workspace');
        let lastY = -1;
        let lastWs = -1;
        let lastX = -1;
        let stable = 0;
        const start = performance.now();
        function tick() {
          const y = window.scrollY;
          const w = ws ? ws.scrollTop : 0;
          const x = document.querySelector(
            '.personal-settings-nav-items',
          ).scrollLeft;
          if (
            Math.abs(x - lastX) < 0.5 &&
            Math.abs(y - lastY) < 0.5 &&
            Math.abs(w - lastWs) < 0.5
          ) {
            stable += 1;
          } else {
            stable = 0;
            lastY = y;
            lastX = x;
            lastWs = w;
          }
          if (stable >= 10 || performance.now() - start > 1600) {
            resolve();
            return;
          }
          requestAnimationFrame(tick);
        }
        requestAnimationFrame(tick);
      }),
  );
}

async function openPage(
  route,
  {
    width = 1920,
    height = 1080,
    theme = 'light',
    locale = 'zh-CN',
    sidebarPermission = true,
    checkin = false,
    onSettingPut = null,
    onSelfPut = null,
    onSelfGet = null,
    emailFlow = null,
    waitUntil = 'networkidle0',
  } = {},
) {
  const page = await browser.newPage();
  const errors = [];
  const savedSettings = [];
  const savedSelfUpdates = [];
  const unexpectedApis = [];
  await page.setViewport({ width, height });
  page.setDefaultTimeout(15000);
  page.on('pageerror', (err) => errors.push(err.message));
  const status = { ...statusData, checkin_enabled: checkin };
  if (emailFlow) {
    status.turnstile_check = true;
    status.turnstile_site_key = 'local-fixture';
    await page.evaluateOnNewDocument(() => {
      window.resets = 0;
      window.turnstile = {
        render: (_, options) => {
          window.finishEmailChallenge = options.callback;
          return 'fixture';
        },
        reset: () => window.resets++,
        remove: () => {},
      };
    });
  }

  const user = {
    id: 1,
    username: 'admin-layout',
    display_name: '商业布局验收',
    email: 'layout-qa@example.invalid',
    role: sidebarPermission ? 10 : 100,
    status: 1,
    group: 'default',
    quota: 125000000,
    setting: JSON.stringify({
      notify_type: 'email',
      quota_blocked_notify_enabled: true,
      quota_warning_threshold: 500000,
      accept_unset_model_ratio_model: false,
      record_ip_log: false,
    }),
    permissions: {
      sidebar_settings: sidebarPermission,
    },
  };

  await page.evaluateOnNewDocument(
    (u, s, themeMode, lng) => {
      localStorage.setItem('site-language', lng);
      localStorage.setItem('i18nextLng', lng);
      localStorage.setItem('theme-mode', themeMode);
      localStorage.setItem('status', JSON.stringify(s));
      localStorage.setItem('user', JSON.stringify(u));
      localStorage.setItem('enable_drawing', 'true');
      localStorage.setItem('enable_task', 'true');
      localStorage.setItem('enable_data_export', 'true');
      localStorage.setItem(
        'newapi:user-onboarding:regular:v1:user:' + u.id,
        'done',
      );
      localStorage.setItem(
        'newapi:user-onboarding:admin:v1:user:' + u.id,
        'done',
      );
    },
    user,
    status,
    theme,
    locale,
  );

  await page.setRequestInterception(true);
  page.on('request', async (req) => {
    const url = new URL(req.url());
    if (url.origin !== base) return req.abort();
    if (!url.pathname.startsWith('/api/')) return req.continue();
    const p = url.pathname;
    const method = req.method();
    const respond = (data, statusCode = 200) =>
      req.respond({
        status: statusCode,
        contentType: 'application/json',
        body: JSON.stringify({ success: true, message: '', data }),
      });

    if (p === '/api/status' && method === 'GET') return respond(status);
    if (emailFlow && p === '/api/verification' && method === 'GET') {
      emailFlow.requests.push(Object.fromEntries(url.searchParams));
      return respond(null, emailFlow.requests.length === 1 ? 429 : 200);
    }
    if (emailFlow && p === '/api/oauth/email/bind' && method === 'POST') {
      emailFlow.submissions.push({
        ...JSON.parse(req.postData()),
        userId: req.headers()['new-api-user'],
      });
      return respond({ email: 'First.Last@gmail.com' });
    }
    if (checkin && p === '/api/user/checkin' && method === 'GET')
      return respond({
        stats: { checked_in_today: false, total_checkins: 0, records: [] },
      });
    if (p === '/api/notice' && method === 'GET') return respond('');
    if (p === '/api/content-safety/self' && method === 'GET')
      return respond({ items: [], pending: false });
    if (p === '/api/user/self' && method === 'GET') {
      const snapshot = { ...user };
      if (onSelfGet) {
        const override = await onSelfGet(snapshot);
        if (override) return respond(override);
      }
      return respond(snapshot);
    }
    if (p === '/api/user/self' && method === 'PUT') {
      const payload = JSON.parse(req.postData() || '{}');
      const baseSetting = JSON.parse(user.setting || '{}');
      if (onSelfPut) await onSelfPut(payload, savedSelfUpdates.length);
      savedSelfUpdates.push(payload);
      if (payload.sidebar_modules !== undefined) {
        // 模拟真实后端 controller/user.go:1240 读写同一份 user.setting 的行为
        user.sidebar_modules = payload.sidebar_modules;
        user.setting = JSON.stringify({
          ...baseSetting,
          sidebar_modules: payload.sidebar_modules,
        });
      }
      return respond(null);
    }
    if (p === '/api/user/setting' && method === 'PUT') {
      const payload = JSON.parse(req.postData() || '{}');
      const baseSetting = JSON.parse(user.setting || '{}');
      if (onSettingPut) await onSettingPut(payload, savedSettings.length);
      savedSettings.push(payload);
      user.setting = JSON.stringify({ ...baseSetting, ...payload });
      return respond(null);
    }
    if (p === '/api/user/passkey' && method === 'GET')
      return respond({ enabled: false });
    if (p === '/api/user/2fa/status' && method === 'GET')
      return respond({
        enabled: false,
        locked: false,
        backup_codes_remaining: 0,
      });
    if (p === '/api/user/oauth/bindings' && method === 'GET')
      return respond([]);
    if (p === '/api/user/quota-notices' && method === 'GET')
      return respond({
        total: 1,
        page: 1,
        items: [
          {
            id: 101,
            created_at: 1792800000000,
            status: 'submitted',
            medium: 'email',
            recipient: 'la***@example.invalid',
            attempts: 1,
            summary: JSON.stringify([
              {
                scope: 'wallet:0',
                count: 12,
                token_name: 'prod-key',
                model_name: 'gpt-5',
                request_id: 'req-layout-1',
              },
            ]),
          },
        ],
      });
    if (p === '/api/ticket/unread' && method === 'GET')
      return respond({ count: 0 });
    if (p === '/api/admin/ticket/unread' && method === 'GET')
      return respond({
        count: 0,
        pending_count: 1,
        partner_pending_count: 1,
        desktop_feedback_pending_count: 0,
      });
    if (p === '/api/enterprise/self' && method === 'GET')
      return respond({
        enabled: true,
        enterprise: { id: 3, name: 'Raymi Enterprise' },
        member: {
          role: 'admin',
          available: 42000000,
          reserved: 1500000,
          consumed: 18500000,
        },
        models: ['gpt-5', 'claude-sonnet-4-5', 'gemini-2.5-pro'],
        pending_requests: 0,
      });
    if (
      [
        '/api/user/aff-withdrawals',
        '/api/user/invoices',
        '/api/user/payment-records/self',
      ].includes(p) &&
      method === 'GET'
    )
      return respond({ items: [], total: 0 });
    unexpectedApis.push(`${method} ${p}`);
    return req.respond({
      status: 500,
      contentType: 'application/json',
      body: JSON.stringify({
        success: false,
        message: `Unexpected fixture API ${method} ${p}`,
      }),
    });
  });

  await page.goto(`${base}${route}`, { waitUntil });
  await page.evaluate(
    () =>
      new Promise((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(resolve)),
      ),
  );
  return { page, errors, savedSettings, savedSelfUpdates, unexpectedApis };
}

async function jump(page, key) {
  const selector =
    '.personal-settings-nav-item[aria-controls="personal-section-' + key + '"]';
  await page.$eval(selector, (button) => button.click());
  await waitForScrollSettle(page);
  const position = await page.evaluate((sel) => {
    const item = document.querySelector(sel);
    const nav = item.parentElement.getBoundingClientRect();
    const section = document.getElementById(item.getAttribute('aria-controls'));
    const rect = item.getBoundingClientRect();
    return {
      active: item.getAttribute('aria-current'),
      top: nav.top,
      gap: section.getBoundingClientRect().top - nav.bottom,
      visible: rect.left >= nav.left - 1 && rect.right <= nav.right + 1,
    };
  }, selector);
  assert.equal(position.active, 'location', key);
  assert.ok(position.visible, key + ' selected item is visible');
  assert.ok(
    position.gap >= -1,
    key + ' title clears the sticky nav: ' + JSON.stringify(position),
  );
  if (key === 'notification') {
    assert.ok(
      Math.abs(position.top - 64) <= 1,
      'sticky below global header: ' + JSON.stringify(position),
    );
    assert.ok(position.gap <= 2, 'anchor stops just below nav');
  }
}

try {
  {
    const emailFlow = { requests: [], submissions: [] };
    const { page, errors, unexpectedApis } = await openPage(
      '/console/personal',
      {
        emailFlow,
      },
    );
    await page.click('#personal-section-binding .personal-item-card button');
    const emailInput = '.semi-modal input[name="email"]';
    const send = '.semi-modal-body button';
    await page.waitForSelector(emailInput, { visible: true });
    await page.waitForFunction(() => !!window.finishEmailChallenge);
    await page.type(emailInput, 'First.Last+qa@Gmail.com');
    await page.click(send);
    assert.equal(emailFlow.requests.length, 0);
    for (const attempt of [1, 2]) {
      if (attempt === 2) {
        await page.click(emailInput, { clickCount: 3 });
        await page.keyboard.type('First.Last@Gmail.com');
      }
      const token = 'test+&' + attempt;
      await page.evaluate((value) => window.finishEmailChallenge(value), token);
      await page.click(send);
      await page.waitForFunction((n) => window.resets === n, {}, attempt);
      assert.deepEqual(emailFlow.requests.at(-1), {
        email:
          attempt === 1 ? 'First.Last+qa@Gmail.com' : 'First.Last@Gmail.com',
        purpose: 'bind',
        turnstile: token,
      });
      assert.equal(await page.$eval(send, (el) => el.disabled), attempt === 2);
    }
    await page.type(
      '.semi-modal input[name="email_verification_code"]',
      '123abc',
    );
    await page.click('.semi-modal-footer .semi-button-primary');
    await page.waitForFunction(
      () =>
        document
          .querySelector('#personal-section-binding')
          .textContent.includes('First.Last@gmail.com') &&
        JSON.parse(localStorage.getItem('user')).email ===
          'First.Last@gmail.com',
    );
    assert.deepEqual(emailFlow.submissions, [
      { email: 'First.Last@Gmail.com', code: '123abc', userId: '1' },
    ]);
    assert.deepEqual(errors, []);
    assert.deepEqual(unexpectedApis, []);
    await page.close();
    console.log('Email binding, challenge reset and rate-limit retry passed');
  }

  for (const [width, height, theme, locale, checkin] of [
    [390, 844, 'light', 'zh-CN', false],
    [390, 844, 'dark', 'zh-CN', true],
    [768, 900, 'light', 'zh-CN', false],
    [1024, 900, 'light', 'ru', false],
    [1280, 600, 'dark', 'ru', false],
    [1440, 900, 'light', 'zh-CN', true],
    [1920, 1080, 'light', 'zh-CN', false],
    [1920, 1080, 'dark', 'zh-CN', false],
    [2560, 1200, 'light', 'zh-CN', false],
  ]) {
    const { page, errors, unexpectedApis } = await openPage(
      '/console/personal/',
      { width, height, theme, locale, checkin },
    );
    await page.waitForSelector('#personal-section-sidebar');
    if (checkin) await page.waitForSelector('.checkin-calendar');
    const layout = await page.evaluate(() => {
      const box = (sel) => document.querySelector(sel).getBoundingClientRect();
      const nav = document.querySelector('.personal-settings-nav');
      const rect = nav.getBoundingClientRect();
      const identity = box('.personal-identity');
      const main = box('.personal-settings-main');
      const items = Array.from(nav.querySelectorAll('button'));
      const security = Array.from(
        document.querySelectorAll(
          '.personal-security-grid > .personal-item-card',
        ),
        (el) => el.getBoundingClientRect(),
      );
      const current = nav.querySelector('[aria-current=location]');
      return {
        isDark: document.documentElement.classList.contains('dark'),
        aligned:
          Math.abs(rect.top - identity.bottom) < 1 &&
          Math.abs(main.left - identity.left) < 1 &&
          Math.abs(main.right - identity.right) < 1 &&
          Math.abs(rect.width - main.width) < 1 &&
          main.top > rect.bottom &&
          Math.abs(
            box('.personal-initial').left -
              box('#personal-section-binding').left,
          ) < 1 &&
          Math.abs(
            box('.personal-initial').left -
              items[0].getBoundingClientRect().left,
          ) < 1,
        singleRow: items.every(
          (el) =>
            Math.abs(
              el.getBoundingClientRect().top -
                items[0].getBoundingClientRect().top,
            ) < 1 && el.scrollWidth <= el.clientWidth + 1,
        ),
        noIcons: !nav.querySelector('svg'),
        height: rect.height,
        count: items.length,
        active: current.getAttribute('aria-controls'),
        underline: getComputedStyle(current, '::after').height,
        overflow:
          document.documentElement.scrollWidth > window.innerWidth + 1 ||
          main.scrollWidth > main.clientWidth + 2,
        navOverflows:
          nav.firstElementChild.scrollWidth >
          nav.firstElementChild.clientWidth + 1,
        personalSelected: Boolean(
          document.querySelector(
            '.semi-navigation-item-selected [data-onboarding="sidebar-personal"]',
          ),
        ),
        twoColumns:
          security.length >= 4 &&
          security[1].left >= security[0].right &&
          Math.abs(security[1].top - security[0].top) < 2 &&
          box('.personal-notification-history').left >=
            box('.personal-notification-fields').right,
      };
    });
    const tag =
      width + 'px ' + theme + ' ' + locale + ' ' + JSON.stringify(layout);
    assert.equal(layout.isDark, theme === 'dark', tag);
    assert.ok(layout.aligned && layout.singleRow && layout.noIcons, tag);
    assert.equal(layout.count, 7, tag);
    assert.equal(layout.height, width < 768 ? 44 : 48, tag);
    assert.equal(layout.underline, '2px', tag);
    assert.equal(layout.active, 'personal-section-binding', tag);
    assert.equal(layout.overflow, false, tag);
    if (width === 390) assert.ok(layout.navOverflows, tag);
    if (width >= 768) assert.ok(layout.personalSelected, tag);
    if (width >= 1440) assert.ok(layout.twoColumns, tag);
    if (shotsDir)
      await page.screenshot({
        path: path.join(shotsDir, 'personal-' + width + '-' + theme + '.png'),
      });
    if (width === 1024)
      await page.emulateMediaFeatures([
        { name: 'prefers-reduced-motion', value: 'reduce' },
      ]);
    await jump(page, 'notification');
    if (shotsDir)
      await page.screenshot({
        path: path.join(
          shotsDir,
          'personal-notification-' + width + '-' + theme + '.png',
        ),
      });
    if (width === 390 || width === 1920 || locale === 'ru') {
      await jump(page, 'sidebar');
      await jump(page, 'binding');
    }
    if (width === 1920 && theme === 'light') {
      for (const item of ['security', 'preferences', 'pricing', 'privacy'])
        await jump(page, item);
      await page.setViewport({ width: 1024, height: 680 });
      await waitForScrollSettle(page);
      await jump(page, 'notification');
    }
    assert.deepEqual(errors, []);
    assert.deepEqual(unexpectedApis, []);
    console.log('Personal settings', width, theme, locale, 'passed');
    await page.close();
  }

  {
    const { page, errors, savedSettings, savedSelfUpdates, unexpectedApis } =
      await openPage('/console/personal/', {
        width: 1920,
        sidebarPermission: true,
      });
    await page.waitForSelector('[data-testid="quota-notice-history"]');
    await page.waitForSelector('[id="quotaBlockedNotifyEnabled"]');
    // Per-section save isolation:
    // 1) Switch notification to Webhook (leaving webhookUrl empty -> invalid notification form!)
    // 2) Toggle Pricing switch ON (unsaved draft!)
    // 3) Toggle Privacy switch ON and click ONLY Privacy's 保存设置
    await page.evaluate(() => {
      const webhookLabel = Array.from(
        document.querySelectorAll('#personal-section-notification label'),
      ).find((el) => el.textContent.includes('Webhook'));
      webhookLabel.click();
    });
    await page.click('#personal-section-pricing [role="switch"]');
    await page.click('#personal-section-privacy [role="switch"]');
    await page.click('#personal-section-privacy .personal-footer button');
    await page.waitForFunction(() =>
      document.body.textContent.includes('设置保存成功'),
    );
    assert.equal(savedSettings.length, 1);
    assert.equal(
      savedSettings[0].record_ip_log,
      true,
      'privacy change is saved',
    );
    assert.equal(
      savedSettings[0].accept_unset_model_ratio_model,
      false,
      'unsaved pricing toggle must NOT be submitted by privacy save',
    );
    assert.equal(
      savedSettings[0].notify_type,
      'email',
      'unsaved invalid webhook draft must NOT be submitted by privacy save',
    );

    // Sidebar independent save hits PUT /api/user/self
    await page.click(
      '#personal-section-sidebar .personal-footer button:last-child',
    );
    await page.waitForFunction(() =>
      document.body.textContent.includes('侧边栏设置保存成功'),
    );
    assert.equal(savedSelfUpdates.length, 1);
    assert.equal(typeof savedSelfUpdates[0].sidebar_modules, 'string');

    assert.deepEqual(errors, []);
    assert.deepEqual(unexpectedApis, []);
    await page.close();
  }

  // Delayed PUT consecutive-save serialization & post-submit edit preservation
  {
    let releasePut = null;
    let putCount = 0;
    const { page, errors, savedSettings, unexpectedApis } = await openPage(
      '/console/personal',
      {
        width: 1440,
        sidebarPermission: false,
        onSettingPut: async () => {
          putCount += 1;
          if (putCount === 1 || putCount === 2) {
            await new Promise((resolve) => {
              releasePut = resolve;
            });
          }
        },
      },
    );
    await page.waitForSelector('#personal-section-pricing [role="switch"]');

    // Turn Pricing ON and click Pricing save (PUT #1 held in flight)
    await page.click('#personal-section-pricing [role="switch"]');
    await page.click('#personal-section-pricing .personal-footer button');
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-privacy .personal-footer button',
      );
      return Boolean(btn?.disabled);
    });
    // Attempting to save Privacy while PUT #1 is in flight must be blocked
    await page.click('#personal-section-privacy [role="switch"]');
    await page.evaluate(() => {
      document
        .querySelector('#personal-section-privacy .personal-footer button')
        ?.click();
    });
    assert.equal(putCount, 1, 'shared lock blocks concurrent PUT #2');

    // While PUT #1 is still in flight, user toggles Pricing back OFF -> post-submit edit must survive!
    await page.click('#personal-section-pricing [role="switch"]');
    releasePut();
    releasePut = null;
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-privacy .personal-footer button',
      );
      return Boolean(btn && !btn.disabled);
    });
    assert.equal(savedSettings.length, 1);
    assert.equal(savedSettings[0].accept_unset_model_ratio_model, true);
    assert.equal(savedSettings[0].record_ip_log, false);
    const pricingCheckedAfterRefresh = await page.$eval(
      '#personal-section-pricing [role="switch"]',
      (el) => el.getAttribute('aria-checked'),
    );
    assert.equal(
      pricingCheckedAfterRefresh,
      'false',
      'post-submit edit made while PUT #1 was in flight is preserved after refresh',
    );

    // Now save Privacy (PUT #2 held, then released) -> MUST keep server-saved pricing=true!
    await page.click('#personal-section-privacy .personal-footer button');
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-pricing .personal-footer button',
      );
      return Boolean(btn?.disabled);
    });
    releasePut();
    releasePut = null;
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-pricing .personal-footer button',
      );
      return Boolean(btn && !btn.disabled);
    });
    assert.equal(savedSettings.length, 2);
    assert.equal(
      savedSettings[1].accept_unset_model_ratio_model,
      true,
      'consecutive Privacy save preserves prior committed Pricing state',
    );
    assert.equal(savedSettings[1].record_ip_log, true);
    assert.deepEqual(errors, []);
    assert.deepEqual(unexpectedApis, []);
    await page.close();
  }

  // Interleaved Pricing <-> Sidebar save shares the same submission lock
  {
    let releaseSettingPut = null;
    let releaseSelfPut = null;
    let settingPutStarted = 0;
    let selfPutStarted = 0;
    const { page, errors, savedSettings, savedSelfUpdates, unexpectedApis } =
      await openPage('/console/personal', {
        width: 1440,
        sidebarPermission: true,
        onSettingPut: async () => {
          settingPutStarted += 1;
          await new Promise((resolve) => {
            releaseSettingPut = resolve;
          });
        },
        onSelfPut: async () => {
          selfPutStarted += 1;
          await new Promise((resolve) => {
            releaseSelfPut = resolve;
          });
        },
      });
    await page.waitForSelector('#personal-section-sidebar .personal-footer');

    // Start Pricing save -> Sidebar save button must be disabled and blocked
    await page.click('#personal-section-pricing [role="switch"]');
    await page.click('#personal-section-pricing .personal-footer button');
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-sidebar .personal-footer button:last-child',
      );
      return Boolean(btn?.disabled);
    });
    await page.evaluate(() => {
      document
        .querySelector(
          '#personal-section-sidebar .personal-footer button:last-child',
        )
        ?.click();
    });
    assert.equal(settingPutStarted, 1);
    assert.equal(
      selfPutStarted,
      0,
      'sidebar save is blocked while setting PUT is in flight',
    );

    releaseSettingPut();
    releaseSettingPut = null;
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-sidebar .personal-footer button:last-child',
      );
      return Boolean(btn && !btn.disabled);
    });

    // Now start Sidebar save -> Privacy save button must be disabled and blocked
    await page.click(
      '#personal-section-sidebar .personal-footer button:last-child',
    );
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-privacy .personal-footer button',
      );
      return Boolean(btn?.disabled);
    });
    await page.click('#personal-section-privacy [role="switch"]');
    await page.evaluate(() => {
      document
        .querySelector('#personal-section-privacy .personal-footer button')
        ?.click();
    });
    assert.equal(selfPutStarted, 1);
    assert.equal(
      settingPutStarted,
      1,
      'privacy save is blocked while sidebar PUT is in flight',
    );

    releaseSelfPut();
    releaseSelfPut = null;
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-privacy .personal-footer button',
      );
      return Boolean(btn && !btn.disabled);
    });

    assert.equal(savedSettings.length, 1);
    assert.equal(savedSelfUpdates.length, 1);
    assert.deepEqual(errors, []);
    assert.deepEqual(unexpectedApis, []);
    await page.close();
  }

  // Delayed pre-save GET /api/user/self cannot coalesce or roll back saved snapshot
  {
    const staleResolvers = [];
    let selfGetCount = 0;
    let holdInitialGets = true;
    const { page, errors, savedSettings, unexpectedApis } = await openPage(
      '/console/personal',
      {
        width: 1440,
        sidebarPermission: false,
        waitUntil: 'domcontentloaded',
        onSelfGet: async (snapshot) => {
          selfGetCount += 1;
          if (holdInitialGets) {
            const frozenStale = { ...snapshot };
            await new Promise((resolve) => staleResolvers.push(resolve));
            return frozenStale;
          }
          return null;
        },
      },
    );
    await page.waitForSelector('#personal-section-pricing [role="switch"]');

    assert.ok(
      staleResolvers.length >= 1,
      'initial pre-save GET /api/user/self is still in flight',
    );

    // Stop holding future GETs so the post-save forced refresh can finish while old GETs stay held
    holdInitialGets = false;

    // Save Pricing while initial GETs are still pending -> post-save refresh must NOT coalesce onto stale GET
    await page.click('#personal-section-pricing [role="switch"]');
    await page.click('#personal-section-pricing .personal-footer button');
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-privacy .personal-footer button',
      );
      return (
        document.body.textContent.includes('设置保存成功') &&
        Boolean(btn && !btn.disabled)
      );
    });
    assert.equal(savedSettings.length, 1);
    assert.equal(savedSettings[0].accept_unset_model_ratio_model, true);
    assert.ok(
      selfGetCount > staleResolvers.length,
      'post-save refresh bypassed in-flight GET dedup and issued a fresh GET',
    );

    // Now release ALL delayed pre-save GETs carrying stale accept_unset_model_ratio_model=false
    while (staleResolvers.length) staleResolvers.shift()();
    await new Promise((r) => setTimeout(r, 150));

    // Save Privacy next -> must STILL preserve committed Pricing=true (stale GET was discarded)
    await page.click('#personal-section-privacy [role="switch"]');
    await page.click('#personal-section-privacy .personal-footer button');
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-privacy .personal-footer button',
      );
      return Boolean(btn && !btn.disabled);
    });
    assert.equal(savedSettings.length, 2);
    assert.equal(
      savedSettings[1].accept_unset_model_ratio_model,
      true,
      'stale delayed GET did not reset savedSettingsRef before Privacy save',
    );
    assert.equal(savedSettings[1].record_ip_log, true);
    assert.deepEqual(errors, []);
    assert.deepEqual(unexpectedApis, []);
    await page.close();
  }

  // Sidebar config waits for real GET before enabling edits/save and preserves existing prefs (token: false)
  {
    const initSidebarResolvers = [];
    let selfGetIndex = 0;
    let holdInit = true;
    const initialSidebarModules = JSON.stringify({
      console: { enabled: true, token: false, task: true },
    });
    const { page, errors, savedSelfUpdates, unexpectedApis } = await openPage(
      '/console/personal',
      {
        width: 1440,
        sidebarPermission: true,
        waitUntil: 'domcontentloaded',
        onSelfGet: async (snapshot) => {
          selfGetIndex += 1;
          const baseUser = {
            ...snapshot,
            sidebar_modules: snapshot.sidebar_modules || initialSidebarModules,
          };
          // 第 1–2 次 GET 返回权限使边栏卡片挂载；第 3 次起（NotificationSettings 初始拉取）先挂起验证未加载完成前禁止编辑与保存
          if (holdInit && selfGetIndex >= 3) {
            await new Promise((resolve) => initSidebarResolvers.push(resolve));
            return baseUser;
          }
          return baseUser;
        },
      },
    );
    await page.waitForSelector(
      '#personal-section-sidebar .personal-footer button:last-child',
    );
    const deadline = Date.now() + 3000;
    while (initSidebarResolvers.length === 0 && Date.now() < deadline) {
      await new Promise((r) => setTimeout(r, 30));
    }
    assert.ok(
      initSidebarResolvers.length >= 1,
      'sidebar init GET /api/user/self is held in flight',
    );

    // 真实配置未返回前，保存按钮与开关必须处于禁用状态，绝不允许用默认值覆盖已有 token: false
    const disabledBeforeLoad = await page.$eval(
      '#personal-section-sidebar .personal-footer button:last-child',
      (el) => Boolean(el.disabled),
    );
    assert.equal(
      disabledBeforeLoad,
      true,
      'sidebar save button stays disabled until real server config loads',
    );
    await page.evaluate(() => {
      document
        .querySelector(
          '#personal-section-sidebar .personal-footer button:last-child',
        )
        ?.click();
    });
    assert.equal(
      savedSelfUpdates.length,
      0,
      'cannot submit fallback sidebar defaults before init GET finishes',
    );

    // 放行初始化 GET（包含已有 token: false, task: true）
    holdInit = false;
    while (initSidebarResolvers.length) initSidebarResolvers.shift()();
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-sidebar .personal-footer button:last-child',
      );
      return Boolean(btn && !btn.disabled);
    });
    const tokenInitiallyChecked = await page.$eval(
      '#personal-section-sidebar [aria-label="令牌管理"]',
      (el) =>
        el.getAttribute('aria-checked') ??
        el.querySelector('input')?.checked?.toString(),
    );
    assert.equal(
      tokenInitiallyChecked,
      'false',
      'existing server preference token=false is hydrated before editing',
    );

    // 关掉「任务日志」并保存（PUT #1）：必须同时保留既有 token: false 与新改的 task: false
    await page.click('#personal-section-sidebar [aria-label="任务日志"]');
    await page.click(
      '#personal-section-sidebar .personal-footer button:last-child',
    );
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-sidebar .personal-footer button:last-child',
      );
      return (
        document.body.textContent.includes('侧边栏设置保存成功') &&
        Boolean(btn && !btn.disabled)
      );
    });
    assert.equal(savedSelfUpdates.length, 1);
    const firstSaved = JSON.parse(savedSelfUpdates[0].sidebar_modules);
    assert.equal(
      firstSaved.console.token,
      false,
      'first sidebar save preserves pre-existing token=false',
    );
    assert.equal(firstSaved.console.task, false);

    // 再次保存（PUT #2）并验证已有 token: false 与 task: false 均保持不变
    await page.click(
      '#personal-section-sidebar .personal-footer button:last-child',
    );
    await page.waitForFunction(() => {
      const btn = document.querySelector(
        '#personal-section-sidebar .personal-footer button:last-child',
      );
      return Boolean(btn && !btn.disabled);
    });
    assert.equal(savedSelfUpdates.length, 2);
    const secondSaved = JSON.parse(savedSelfUpdates[1].sidebar_modules);
    assert.equal(
      secondSaved.console.token,
      false,
      'second sidebar save preserves token=false',
    );
    assert.equal(
      secondSaved.console.task,
      false,
      'second sidebar save preserves task=false',
    );
    assert.deepEqual(errors, []);
    assert.deepEqual(unexpectedApis, []);
    await page.close();
  }

  // Without sidebar permission the last visible section is privacy.
  for (const width of [390, 1440]) {
    const { page, errors, unexpectedApis } = await openPage(
      '/console/personal',
      {
        width,
        height: 1080,
        sidebarPermission: false,
      },
    );
    await page.waitForSelector('.personal-settings-nav');
    const navTexts = await page.$$eval('.personal-settings-nav-item', (els) =>
      els.map((e) => e.textContent.trim()),
    );
    assert.equal(navTexts.includes('边栏设置'), false);
    assert.equal(await page.$('#personal-section-sidebar'), null);

    await page.evaluate(() => {
      const root =
        window.innerWidth < 768
          ? document.scrollingElement
          : document.querySelector('.app-workspace');
      root.scrollTop = root.scrollHeight;
    });
    await waitForScrollSettle(page);
    const bottomActive = await page.$eval(
      '.personal-settings-nav-item.is-active',
      (el) => el.textContent.trim(),
    );
    assert.equal(
      bottomActive,
      '隐私设置',
      'scrolling to bottom highlights last section (隐私设置)',
    );
    assert.deepEqual(errors, []);
    assert.deepEqual(unexpectedApis, []);
    await page.close();
  }

  console.log(
    'Personal settings navigation, permissions, drafts and serialized saves passed.',
  );
} finally {
  await browser.close();
  await previewServer?.close();
}
