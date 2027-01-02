import assert from 'node:assert/strict';
import puppeteer from 'puppeteer-core';
import { startBuiltPreview } from './built-preview.mjs';

// Use the complete console, including the sidebar and global notices. Only the
// local build is served; the API and all user data below are fixtures.
const preview = await startBuiltPreview();
let browser;
try {
  browser = await puppeteer.launch({
    headless: true,
    executablePath:
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  });
  const status = {
    system_name: '元衡',
    chats: '[]',
    server_address: preview.base,
    quota_per_unit: 500000,
    setup: true,
  };
  for (const { role, width, permissions, allowed } of [
    { role: 100, width: 1260, permissions: [], allowed: true },
    { role: 10, width: 390, permissions: ['model.read'], allowed: true },
    { role: 1, width: 1260, permissions: [], allowed: false },
  ]) {
    const page = await browser.newPage();
    const errors = [];
    const calls = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await page.setViewport({ width, height: 880 });
    const user = {
      id: 7,
      role,
      username: 'fixture',
      group: 'default',
      setting: '{}',
      admin_permissions: permissions,
    };
    await page.evaluateOnNewDocument(
      (user, status) => {
        localStorage.setItem('site-language', 'zh-CN');
        localStorage.setItem('i18nextLng', 'zh-CN');
        localStorage.setItem('user', JSON.stringify(user));
        localStorage.setItem('status', JSON.stringify(status));
        for (const type of ['admin', 'regular'])
          localStorage.setItem(
            `newapi:user-onboarding:${type}:v1:user:7`,
            'done',
          );
      },
      user,
      status,
    );
    await page.setRequestInterception(true);
    page.on('request', (req) => {
      const { origin, pathname } = new URL(req.url());
      if (origin !== preview.base) return req.abort();
      if (!pathname.startsWith('/api/')) return req.continue();
      calls.push(`${req.method()} ${pathname}`);
      const data =
        {
          '/api/status': status,
          '/api/user/self': user,
          '/api/notice': '',
          '/api/models/': {
            items: [
              { id: 1, model_name: 'demo-model', status: 1, name_rule: 0 },
            ],
            page: 1,
            total: 1,
            vendors: [],
          },
        }[pathname] ?? {};
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ success: true, data }),
      });
    });
    await page.goto(`${preview.base}/console/models`, {
      waitUntil: 'networkidle0',
      timeout: 30000,
    });
    if (allowed && width === 390) {
      await page.evaluate(() =>
        [...document.querySelectorAll('button')]
          .find((el) => el.innerText.trim() === '显示操作项')
          .click(),
      );
      await page.waitForFunction(
        () => document.body.innerText.includes('隐藏操作项'),
        { timeout: 5000 },
      );
    }
    if (allowed) {
      await page.waitForFunction(
        () => document.body.innerText.includes('demo-model'),
        { timeout: 6000 },
      );
    }
    const body = await page.evaluate(() =>
      document.body.innerText.replace(/\s/g, ''),
    );
    assert.deepEqual(errors, []);
    assert.equal(
      body.includes('demo-model'),
      allowed,
      `${role}: ${body.slice(0, 260)}`,
    );
    assert.equal(calls.includes('GET /api/models/'), allowed);
    if (allowed) {
      assert.ok(body.includes('同步模型资料') && body.includes('预填组管理'));
      if (width === 1260) assert.ok(await page.$('a[href="/console/models"]'));
    } else {
      assert.equal(new URL(page.url()).pathname, '/forbidden');
    }
    assert.ok(!body.includes('下架管理'));
    assert.deepEqual(
      calls.filter(
        (p) => p.includes('retirement') || p.startsWith('POST /api/models/'),
      ),
      [],
    );
    await page.close();
    console.log(`PASS: model admin role=${role} width=${width}`);
  }
} finally {
  try {
    await browser?.close();
  } finally {
    await preview.close();
  }
}
