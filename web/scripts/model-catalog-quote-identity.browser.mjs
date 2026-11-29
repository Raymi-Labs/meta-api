import assert from 'node:assert/strict';
import puppeteer from 'puppeteer-core';

// Run against a local frontend build. All APIs are read-only synthetic fixtures.
const base = process.env.PRICING_TEST_URL || 'http://127.0.0.1:5198';
assert(['127.0.0.1', 'localhost', '[::1]'].includes(new URL(base).hostname));
const first = 'review-sol';
const second = 'review-sol-mini';
const alias = 'Review Sol';
const make = (model_name, extra) => ({
  model_name,
  vendor_id: 1,
  quota_type: 0,
  model_ratio: 1,
  completion_ratio: 2,
  enable_groups: ['Public'],
  supported_endpoint_types: ['openai'],
  release_date: '2026-10-12',
  ...extra,
});
const models = [
  make(first, {
    display_name: alias,
    model_ratio: 0.0002,
    completion_ratio: 5,
  }),
  make('review-call', { quota_type: 1, model_price: 0.0004 }),
  make('review-hour', { quota_type: 2, audio_duration_price: 0.0004 }),
  make('review-tiny', { model_ratio: 1e-10 }),
  make('review-text/echo', { display_name: 'Unique title' }),
  ...Array.from({ length: 17 }, (_, i) =>
    make(`filler-${i}`, { vendor_id: 2, release_date: '2026-09-01' }),
  ),
  make(second, {
    display_name: alias,
    model_ratio: 0,
    release_date: '2026-08-01',
  }),
];
const status = {
  system_name: 'Meta API',
  server_address: base,
  quota_per_unit: 500000,
  price: 1,
  quota_display_type: 'USD',
  HeaderNavModules: JSON.stringify({
    pricing: { enabled: true, requireAuth: false },
  }),
};
const browser = await puppeteer.launch({
  executablePath:
    process.env.CHROME_PATH ||
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  headless: true,
});
try {
  for (const [width, restricted] of [
    [1440, false],
    [390, false],
    [390, true],
  ]) {
    const context = await browser.createBrowserContext();
    try {
      const page = await context.newPage();
      const errors = [],
        writes = [];
      page.on('pageerror', (e) => errors.push(e.message));
      await page.setViewport({ width, height: 900 });
      const user = {
        id: restricted ? 9 : 7,
        role: 1,
        group: 'Public',
        username: 'test',
      };
      await page.evaluateOnNewDocument(
        (s, u, dark) => {
          localStorage.setItem('user', JSON.stringify(u));
          localStorage.setItem('status', JSON.stringify(s));
          localStorage.setItem('site-language', 'zh-CN');
          localStorage.setItem('theme-mode', dark ? 'dark' : 'light');
          Object.defineProperty(navigator, 'clipboard', {
            value: {
              writeText: async (text) => {
                window.__copied = text;
              },
            },
          });
        },
        status,
        user,
        width === 390,
      );
      await page.setRequestInterception(true);
      page.on('request', (req) => {
        const url = new URL(req.url());
        if (url.origin !== base) return req.abort();
        if (req.method() !== 'GET') {
          writes.push(url.pathname);
          return req.abort();
        }
        if (!url.pathname.startsWith('/api/')) return req.continue();
        let body = { success: true, data: [] };
        switch (url.pathname) {
          case '/api/status':
            body.data = status;
            break;
          case '/api/user/self':
            body.data = user;
            break;
          case '/api/pricing':
            body = {
              success: true,
              data: restricted ? [models[0]] : models,
              vendors: [
                { id: 1, name: 'Example' },
                { id: 2, name: 'Other' },
              ],
              group_ratio: { Public: 1 },
              usable_group: { Public: 'Public' },
              supported_endpoint: {
                openai: { path: '/v1/chat/completions', method: 'POST' },
              },
            };
            break;
          case '/api/health/models':
            body.data = { enabled: true, models: [] };
            break;
          case '/api/health/groups':
            body.data = { enabled: true, groups: [] };
            break;
        }
        return req.respond({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify(body),
        });
      });
      const link = (id, heading = 'h2') =>
        `${heading} a[href="/model/${encodeURIComponent(id)}"]`;
      const visibleTitle = async (id, title, heading = 'h2') => {
        const selector = link(id, heading);
        await page.waitForSelector(selector);
        assert.deepEqual(
          await page.$eval(selector, (el) => [
            el.textContent,
            el.closest('article').getAttribute('aria-label'),
          ]),
          [title, title],
        );
      };
      await page.goto(base + '/pricing');
      await visibleTitle(first, restricted ? alias : first);
      if (!restricted) {
        await visibleTitle('review-text/echo', 'Unique title');
        assert.equal(await page.$(link(second)), null);
        await page.click('[aria-label="Next"]');
        await visibleTitle(second, second);
        await page.click(`button[aria-label="复制模型名称: ${second}"]`);
        await page.waitForFunction((id) => window.__copied === id, {}, second);
        assert.equal(new URL(page.url()).pathname, '/pricing');
        const search = '.pricing-catalog-search input';
        await page.type(search, second);
        await page.waitForFunction(
          () =>
            document.querySelectorAll('article.pricing-model-card').length ===
            1,
        );
        await visibleTitle(second, second);
        await page.click(search, { clickCount: 3 });
        await page.keyboard.press('Backspace');
        await page.type(search, 'review-');
        await page.waitForFunction(
          () =>
            document.querySelectorAll('article.pricing-model-card').length ===
            6,
        );
        const cardAmount = (id) =>
          page.$eval(
            link(id),
            (el) =>
              el.closest('article').querySelector('.pricing-card-prices strong')
                .textContent,
          );
        assert.equal(await cardAmount(first), '<¥0.01');
        assert.equal(await cardAmount(second), '¥0.00');
        await page.click('button[aria-label="表格视图"]');
        await page.waitForSelector('tbody tr .whitespace-nowrap');
        for (const unit of ['M', 'K']) {
          if (unit === 'K') await page.click('.pricing-unit-toggle');
          await page.waitForFunction(
            (u) =>
              document
                .querySelector('tbody')
                ?.innerText.includes(`/ 1${u} Tokens`),
            {},
            unit,
          );
          const rates = await page.$$eval('tbody tr', (rows) =>
            Object.fromEntries(
              rows.map((row) => {
                const a = row.querySelector('a[href^="/model/"]');
                return [
                  decodeURIComponent(
                    a.getAttribute('href').slice('/model/'.length),
                  ),
                  [...row.querySelectorAll('.whitespace-nowrap')].map((cell) =>
                    cell.innerText.replace(/\s+/g, ' ').trim(),
                  ),
                ];
              }),
            ),
          );
          const suffix = ` / 1${unit} Tokens`;
          assert.deepEqual(
            rates[first].slice(0, 2),
            (unit === 'M'
              ? ['¥0.0004', '¥0.0020']
              : ['¥0.0000004', '¥0.000002']
            ).map((v) => v + suffix),
          );
          assert.equal(
            rates[second][0],
            (unit === 'M' ? '¥0.0000' : '¥0.000000') + suffix,
          );
          assert.equal(rates['review-call'][0], '¥0.0004 / 次');
          assert.equal(rates['review-hour'][0], '¥0.0004 / 小时');
          assert.equal(rates['review-tiny'][0], '<¥0.00000001' + suffix);
        }
        await page.click('button[aria-label="卡片视图"]');
        await page.waitForSelector(link(second));
        assert.equal(
          await page.evaluate(
            () => document.documentElement.scrollWidth <= innerWidth + 1,
          ),
          true,
        );
        await page.click(link(second));
        await page.waitForSelector('#related article');
        // Its twin is the detail being viewed, not one of the related cards.
        await visibleTitle(first, first, '#related h3');
        await page.goto(`${base}/compare?model=${first}&model=${second}`);
        await page.waitForSelector(
          '.model-compare-table thead th[scope="col"]',
        );
        assert.deepEqual(
          await page.$$eval(
            '.model-compare-table thead th[scope="col"]',
            (els) => els.map((e) => e.textContent),
          ),
          ['模型属性', first, second],
        );
        assert.equal(
          await page.$eval('.model-compare-heading h1', (e) => e.textContent),
          `${first} vs ${second}`,
        );
      } else {
        assert.equal(await page.$(link(second)), null);
      }
      assert.deepEqual(errors, []);
      assert.deepEqual(writes, []);
      console.log(
        `Catalog prices and visible identities: ${width}px, ${restricted ? 'restricted' : 'full'} catalog passed`,
      );
    } finally {
      await context.close();
    }
  }
} finally {
  await browser.close();
}
