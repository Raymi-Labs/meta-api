import assert from 'node:assert/strict';
import puppeteer from 'puppeteer-core';
import { startBuiltPreview } from './built-preview.mjs';

// Exercise the built console with a local inventory only. No upstream requests.
const preview = await startBuiltPreview();
let browser;
try {
  browser = await puppeteer.launch({
    headless: true,
    executablePath:
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  });
  for (const canManage of [true, false]) {
    const page = await browser.newPage();
    page.setDefaultTimeout(8000);
    await page.setViewport({ width: 1440, height: 960 });
    const user = {
      id: 7,
      username: 'fixture',
      role: 10,
      group: 'default',
      setting: '{}',
      admin_permissions: canManage
        ? ['model.read', 'model.manage']
        : ['model.read'],
    };
    const status = {
      system_name: '元衡',
      quota_per_unit: 500000,
      server_address: preview.base,
      setup: true,
      chats: '[]',
    };
    await page.evaluateOnNewDocument(
      (user, status) => {
        localStorage.setItem('site-language', 'zh-CN');
        localStorage.setItem('i18nextLng', 'zh-CN');
        localStorage.setItem('user', JSON.stringify(user));
        localStorage.setItem('status', JSON.stringify(status));
        localStorage.setItem('newapi:user-onboarding:admin:v1:user:7', 'done');
      },
      user,
      status,
    );
    const writes = [],
      errors = [],
      lists = [];
    const models = Array.from({ length: 13 }, (_, id) => ({
      id: id + 1,
      model_name: id ? `sample-${id}` : 'already-priced',
      status: 1,
      name_rule: 0,
      sync_official: 1,
    }));
    const filled = new Set([1]);
    page.on('pageerror', (e) => errors.push(e.message));
    await page.setRequestInterception(true);
    page.on('request', (req) => {
      const { origin, pathname, searchParams } = new URL(req.url());
      if (origin !== preview.base) return req.abort();
      if (!pathname.startsWith('/api/')) return req.continue();
      let data =
        {
          '/api/status': status,
          '/api/user/self': user,
          '/api/notice': '',
          '/api/models/retirements/pending': 0,
          '/api/user/retirement_notices': [],
        }[pathname] ?? {};
      if (req.method() === 'GET' && pathname === '/api/models/') {
        const missing = searchParams.get('missing_official_price') === 'true';
        const filtered = models.filter((m) => !missing || !filled.has(m.id));
        const page = Number(searchParams.get('p')),
          size = Number(searchParams.get('page_size'));
        lists.push([missing, page]);
        data = {
          items: filtered.slice((page - 1) * size, page * size),
          total: filtered.length,
          page,
          vendors: [],
        };
      } else if (
        req.method() === 'POST' &&
        pathname.startsWith('/api/models/')
      ) {
        const payload = JSON.parse(req.postData());
        writes.push([pathname, payload]);
        for (const m of payload.models ?? []) filled.add(m.id);
        data = { updated: payload.models?.length ?? 0, skipped: 0, pending: 0 };
      }
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ success: true, data }),
      });
    });
    const text = (label, visible = true) =>
      page.waitForFunction(
        (label, visible) => document.body.innerText.includes(label) === visible,
        {},
        label,
        visible,
      );
    const click = async (selector, label) => {
      const element = await page.waitForFunction(
        (selector, label) =>
          [...document.querySelectorAll(selector)].find(
            (el) =>
              el.getBoundingClientRect().width > 0 &&
              el.textContent.trim() === label,
          ),
        {},
        selector,
        label,
      );
      await page.evaluate(() =>
        Promise.all(
          document
            .getAnimations()
            .filter((a) => a.effect?.getTiming().iterations !== Infinity)
            .map((a) => a.finished.catch(() => {})),
        ),
      );
      await element.asElement().click();
    };
    await page.goto(`${preview.base}/console/models`, {
      waitUntil: 'networkidle0',
      timeout: 30000,
    });
    await text('already-priced');
    await click('.semi-checkbox', '广场缺少官价');
    await text('already-priced', false);
    await click('.semi-page-item', '2');
    await text('sample-12');
    await page.click('thead .semi-checkbox');
    await text('已选择 2 个模型');
    if (canManage) {
      await click('button', '补齐官价');
      await text('不覆盖已有价格或更改扣费');
      await click('.semi-modal button', '取消');
      await text('不覆盖已有价格或更改扣费', false);
      assert.equal(writes.length, 0);
      await click('button', '补齐官价');
      await click('.semi-modal button', '补齐官价');
      await text('sample-10');
      assert.deepEqual(writes, [
        [
          '/api/models/fill_official_prices',
          {
            models: [
              { id: 12, model_name: 'sample-11' },
              { id: 13, model_name: 'sample-12' },
            ],
          },
        ],
      ]);
      assert.deepEqual(lists.slice(-2), [
        [true, 2],
        [true, 1],
      ]);
      await click('button', '重置');
      await text('already-priced');
    } else {
      assert.ok(
        !(await page.evaluate(() =>
          document.body.innerText.includes('补齐官价'),
        )),
      );
      assert.equal(writes.length, 0);
    }
    assert.deepEqual(errors, []);
    console.log(
      'PASS',
      canManage
        ? 'confirm, cancel, refill, last-page fallback and reset'
        : 'read-only selection',
    );
    await page.close();
  }
} finally {
  try {
    await browser?.close();
  } finally {
    await preview.close();
  }
}
