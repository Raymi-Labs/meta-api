import assert from 'node:assert/strict';
import puppeteer from 'puppeteer-core';
import fs from 'node:fs/promises';

const baseURL = process.env.PRICING_TEST_URL || 'http://127.0.0.1:5198';
const screenshotDir = process.env.PROTOCOL_SCREENSHOT_DIR;
const user = { id: 7, role: 1, username: 'protocol-fixture', group: 'default' };
const status = {
  system_name: 'New API',
  quota_per_unit: 500000,
  quota_display_type: 'USD',
  server_address: baseURL,
  HeaderNavModules: JSON.stringify({
    pricing: { enabled: true, requireAuth: false },
  }),
};
const longModel = `unknown-${'longmodel'.repeat(8)}-preview-mini`;
const entries = [
  ['typesafe/jev-1.14', ['decisions']],
  ['gpt-chat-fixture', ['openai']],
  ['responses-fixture', ['openai', 'openai-response']],
  ['image-fixture', ['image-generation', 'openai']],
  ['video-fixture', ['openai-video', 'openai']],
  [longModel, []],
];
const pricing = {
  success: true,
  vendors: [{ id: 1, name: 'OpenAI' }],
  usable_group: { Public: 'Allowed' },
  group_ratio: { Public: 1 },
  supported_endpoint: {
    openai: { path: '/v1/chat/completions', method: 'POST' },
    'openai-response': { path: '/v1/responses', method: 'POST' },
  },
  data: entries.map(([model_name, supported_endpoint_types]) => ({
    model_name,
    supported_endpoint_types,
    vendor_id: 1,
    enable_groups: ['Public'],
    quota_type: 0,
    model_ratio:
      model_name === longModel
        ? 1234567.89
        : model_name === 'gpt-chat-fixture'
          ? 0.15
          : 1,
    completion_ratio: model_name === 'gpt-chat-fixture' ? 6 : 2,
    supports_cache_read: true,
    cache_ratio: 0.1,
    supports_cache_creation: true,
    cache_creation_ratio: 1.25,
    supports_cache_creation_ttl: true,
    cache_creation_ratio_1h: 2,
    ...(model_name === 'responses-fixture'
      ? {
          billing_mode: 'tiered_expr',
          billing_expr: 'tier("base", p*4+c*20+cr*.4+cc*5+cc1h*8)',
        }
      : {}),
  })),
};
// Check rendered text, not just scrollWidth: clipped suffixes and wrapped decimals
// can fit a card's bounding box while still making it impossible to compare.
async function checkCatalogReflow(page, width) {
  const { rows, suffixVisible, amountsIntact } = await page.$$eval(
    '.pricing-catalog-grid article',
    (cards, name) => {
      const rows = new Map();
      for (const card of cards) {
        const top = Math.round(card.getBoundingClientRect().top);
        const quoteY = card
          .querySelector('.pricing-card-prices')
          .getBoundingClientRect().top;
        rows.set(top, [...(rows.get(top) || []), quoteY]);
      }
      const card = cards.find((item) => item.ariaLabel === name);
      const link = card.querySelector('h2 a');
      const range = document.createRange();
      range.selectNodeContents(link);
      range.setStart(link.firstChild, name.length - 4);
      const suffix = range.getBoundingClientRect();
      const heading = link.parentElement.getBoundingClientRect();
      const amountsIntact = [
        ...card.querySelectorAll('.pricing-card-prices > div'),
      ].every((col) => {
        const amount = col.querySelector('strong');
        range.selectNodeContents(amount);
        const fragments = range.getClientRects();
        const unit = col.querySelector('dd span').getBoundingClientRect();
        return (
          fragments.length === 1 &&
          fragments[0].right <= unit.left + 1 &&
          unit.right <= col.getBoundingClientRect().right + 1 &&
          unit.top < fragments[0].bottom &&
          unit.bottom > fragments[0].top
        );
      });
      return {
        rows: [...rows.values()],
        amountsIntact,
        suffixVisible:
          suffix.width > 0 &&
          suffix.bottom <= heading.bottom + 1 &&
          suffix.left >= heading.left - 1 &&
          suffix.right <= heading.right + 1,
      };
    },
    longModel,
  );
  assert(
    suffixVisible && amountsIntact,
    JSON.stringify({ width, suffixVisible, amountsIntact }),
  );
  assert(
    rows.every((ys) => Math.max(...ys) - Math.min(...ys) < 1),
    `price bands must align in each row at ${width}px`,
  );
}

const browser = await puppeteer.launch({
  executablePath:
    process.env.CHROME_PATH ||
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  headless: true,
});
try {
  if (screenshotDir) await fs.mkdir(screenshotDir, { recursive: true });
  for (const mobile of [false, true]) {
    const page = await browser.newPage();
    const errors = [],
      mutations = [],
      groupHealthRequests = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.setViewport({ width: mobile ? 390 : 1440, height: 1000 });
    await page.evaluateOnNewDocument(
      (user, status, mobile) => {
        localStorage.setItem('user', JSON.stringify(user));
        localStorage.setItem('status', JSON.stringify(status));
        localStorage.setItem('i18nextLng', 'zh-CN');
        localStorage.setItem('theme-mode', mobile ? 'dark' : 'light');
        Object.defineProperty(navigator, 'clipboard', {
          value: {
            writeText: async (text) => {
              window.__protocolCopy = text;
            },
          },
        });
      },
      user,
      status,
      mobile,
    );
    await page.setRequestInterception(true);
    page.on('request', async (req) => {
      const url = new URL(req.url());
      if (url.origin !== baseURL) return req.abort();
      if (!url.pathname.startsWith('/api/')) return req.continue();
      if (req.method() !== 'GET') mutations.push(url.pathname);
      let body = { success: true, data: [] };
      if (url.pathname === '/api/status')
        body = { success: true, data: status };
      if (url.pathname === '/api/pricing') body = pricing;
      if (url.pathname === '/api/user/self')
        body = { success: true, data: user };
      if (url.pathname === '/api/health/groups') {
        groupHealthRequests.push(url.searchParams.get('model'));
        body = {
          success: true,
          data: {
            enabled: true,
            groups: [
              {
                group: 'Public',
                request_count: 100,
                success_count: 99,
                success_rate: 99,
                uptime_rate: 99,
                series: [
                  {
                    ts: 1793451600,
                    request_count: 100,
                    success_count: 99,
                    success_rate: 99,
                    uptime_rate: 99,
                  },
                ],
              },
            ],
          },
        };
      }
      if (url.pathname === '/api/health/models')
        body = { success: true, data: { enabled: true, models: [] } };
      await req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify(body),
      });
    });
    await page.goto(baseURL + '/pricing');
    await page.waitForSelector('article[aria-label="gpt-chat-fixture"]');
    assert.equal(await page.$('.pricing-content-body [role="tab"]'), null);
    assert.equal(await page.$('.group-health-overview'), null);
    assert.deepEqual(
      groupHealthRequests,
      [],
      'catalog must not load group overview',
    );
    assert.equal(
      await page.$eval(
        'body',
        (el) => el.getAttribute('theme-mode') === 'dark',
      ),
      mobile,
    );
    for (const [name] of entries) {
      const card = await page.$eval(
        `article[aria-label="${name}"]`,
        (el) => el.innerText,
      );
      assert.doesNotMatch(
        card,
        /已声明协议|Responses · 示例|缓存.*价格|阶梯计费|OpenAI|动态计费|按量计费/,
        name,
      );
      assert.match(card, /输入/);
      assert.match(card, /输出/);
    }
    assert.deepEqual(
      await page.$$eval(
        'article[aria-label="gpt-chat-fixture"] .pricing-card-prices strong',
        (els) => els.map((el) => el.textContent),
      ),
      ['¥0.30', '¥1.80'],
    );
    assert.deepEqual(
      await page.$$eval(
        'article[aria-label="responses-fixture"] .pricing-card-prices strong',
        (els) => els.map((el) => el.textContent),
      ),
      ['¥4.00', '¥20.00'],
    );
    if (!mobile) {
      for (const width of [320, 390, 768, 1024, 1280, 1440]) {
        await page.setViewport({ width, height: 1000 });
        const layout = await page.$eval(
          'article[aria-label="gpt-chat-fixture"]',
          (card) => {
            const center = (el) => {
              const rect = el.getBoundingClientRect();
              return rect.top + rect.height / 2;
            };
            const prices = [
              ...card.querySelectorAll('.pricing-card-prices > div'),
            ];
            const metrics = [
              ...card.querySelectorAll('.pricing-card-performance dd'),
            ];
            return {
              priceOffsets: prices.map((el) =>
                Math.abs(
                  center(el.querySelector('dt')) -
                    center(el.querySelector('dd')),
                ),
              ),
              columnWidths: prices.map(
                (el) => el.getBoundingClientRect().width,
              ),
              metricCenters: metrics.map(center),
              headerCenters: [
                '.pricing-model-icon',
                '.pricing-model-identity',
                '.pricing-model-card-header > button',
              ].map((selector) => center(card.querySelector(selector))),
              overflow: card.scrollWidth > card.clientWidth + 1,
            };
          },
        );
        assert(
          layout.priceOffsets.every((offset) => offset < 1),
          JSON.stringify({ width, layout }),
        );
        assert(Math.abs(layout.columnWidths[0] - layout.columnWidths[1]) < 1);
        assert(
          Math.max(...layout.metricCenters) -
            Math.min(...layout.metricCenters) <
            1,
        );
        assert(
          Math.max(...layout.headerCenters) -
            Math.min(...layout.headerCenters) <
            1,
        );
        assert.equal(layout.overflow, false);
        await checkCatalogReflow(page, width);
      }
      await page.click('.pricing-unit-toggle');
      await page.waitForFunction(
        () =>
          document.querySelector(
            'article[aria-label="gpt-chat-fixture"] .pricing-card-prices strong',
          )?.textContent === '<¥0.01',
      );
      assert.equal(
        await page.$eval(
          'article[aria-label="gpt-chat-fixture"] .pricing-card-prices strong',
          (el) => el.title,
        ),
        '¥0.0003 / 1K Tokens',
      );
      await page.click('.pricing-unit-toggle');
    }
    if (mobile) {
      // At 390px the wide quote still fits a full row at twice the text size.
      const enlarged = await page.addStyleTag({
        content: ':root { font-size: 200%; }',
      });
      await checkCatalogReflow(page, 390);
      await enlarged.evaluate((el) => el.remove());
    }
    await page.click('button[aria-label="复制模型名称: gpt-chat-fixture"]');
    await page.waitForFunction(
      () => window.__protocolCopy === 'gpt-chat-fixture',
    );
    await page.click('input[aria-label="选择模型: gpt-chat-fixture"]');
    assert.match(page.url(), /\/pricing$/);
    await page.click('input[aria-label="选择模型: gpt-chat-fixture"]');
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth + 2,
      ),
      true,
    );
    if (screenshotDir)
      await page.screenshot({
        path: `${screenshotDir}/catalog-${mobile ? 'mobile' : 'desktop'}.png`,
      });
    await page.click('button[aria-label="表格视图"]');
    await page.waitForSelector('table .model-protocol-template');
    assert.match(
      await page.$eval('table', (el) => el.innerText),
      /Responses · 示例 · 未声明/,
    );
    await page.click('button[aria-label="卡片视图"]');
    await page.waitForSelector('article[aria-label="gpt-chat-fixture"]');
    await page.click('button[aria-label="更多筛选"]');
    await page.waitForFunction(
      () =>
        document.querySelector(
          '[aria-label="已声明协议"] .pricing-filter-chip-count',
        ) != null,
    );
    const responseCount = await page.$eval(
      '[aria-label="已声明协议"]',
      (el) => {
        const b = [...el.querySelectorAll('button')].find(
          (b) =>
            b.querySelector('.pricing-filter-chip-label')?.textContent ===
            'Responses',
        );
        b.click();
        return b.querySelector('.pricing-filter-chip-count').textContent;
      },
    );
    assert.equal(
      responseCount,
      '1',
      'undeclared example must not count as Responses support',
    );
    await page.keyboard.press('Escape');
    await page.waitForSelector('.pricing-filter-drawer .semi-sidesheet-inner', {
      hidden: true,
    });
    await page.waitForFunction(
      () => document.querySelectorAll('.pricing-model-card').length === 1,
    );
    assert(await page.$('article[aria-label="responses-fixture"]'));
    assert.match(
      await page.$eval('.pricing-active-filters', (el) => el.innerText),
      /已声明协议: Responses/,
    );
    await page.click('.pricing-reset');
    await page.waitForSelector('article[aria-label="gpt-chat-fixture"]');
    await page.click('article[aria-label="gpt-chat-fixture"]');
    await page.waitForSelector('#quick-start .model-quickstart pre');
    assert.match(page.url(), /\/model\/gpt-chat-fixture$/);
    await page.waitForSelector('.model-group-uptime:not([disabled])');
    await page.click('.model-group-uptime');
    await page.waitForSelector('.model-group-row .group-health-panel');
    assert.equal(
      await page.$eval('.model-group-uptime', (el) =>
        el.getAttribute('aria-expanded'),
      ),
      'true',
    );
    assert(groupHealthRequests.every((model) => model === 'gpt-chat-fixture'));
    await page.click('.model-group-uptime');
    await page.waitForSelector('.model-group-row .group-health-panel', {
      hidden: true,
    });
    for (const key of ['cache', 'create-cache']) {
      assert(await page.$(`.model-group-row [data-price-key="${key}"]`), key);
    }
    assert.equal(
      await page.$('.model-group-row [data-price-key="create-cache-1h"]'),
      null,
    );
    await page.click(
      '.model-quickstart-protocols button[value="openai-response"]',
    );
    await page.$eval('#quick-start', (el) => el.scrollIntoView());
    assert.equal(await page.$('#endpoints'), null);
    assert.doesNotMatch(
      await page.$eval('.model-detail-sections', (el) => el.innerText),
      /API端点/,
    );
    assert.match(
      await page.$eval('#quick-start', (el) => el.innerText),
      /该模型尚未声明支持此协议/,
    );
    assert.equal(
      await page.$eval(
        '.model-quickstart-protocols button[aria-pressed="true"]',
        (el) => el.value,
      ),
      'openai-response',
    );
    if (screenshotDir)
      await page.screenshot({
        path: `${screenshotDir}/quick-start-${mobile ? 'mobile' : 'desktop'}.png`,
      });
    await page.waitForFunction(() =>
      document
        .querySelector('.model-quickstart pre')
        ?.textContent.includes('/v1/responses'),
    );
    await page.evaluate(() => {
      document.querySelector('.model-quickstart-copy').click();
    });
    await page.waitForFunction(() =>
      window.__protocolCopy?.includes('/v1/responses'),
    );
    assert.match(await page.evaluate(() => window.__protocolCopy), /input/);
    await page.select('select[aria-label="代码语言"]', 'TypeScript');
    await page.waitForFunction(() =>
      document
        .querySelector('.model-quickstart pre')
        ?.textContent.includes('fetch('),
    );
    assert.equal(
      await page.$eval(
        '.model-quickstart-protocols button[aria-pressed="true"]',
        (el) => el.value,
      ),
      'openai-response',
    );
    await page.click('.model-quickstart-protocols button[value="openai"]');
    await page.waitForFunction(() =>
      document
        .querySelector('.model-quickstart pre')
        ?.textContent.includes('/v1/chat/completions'),
    );
    assert.equal(await page.$('.model-quickstart-note[role="status"]'), null);
    await page.goto(baseURL + '/model/gpt-chat-fixture#endpoints');
    await page.waitForSelector('#quick-start .model-quickstart pre');
    await page.waitForFunction(() => {
      const heading = document.querySelector('#quick-start h2');
      const top = heading.getBoundingClientRect().top;
      return top >= 0 && top < window.innerHeight / 2;
    });
    assert.equal(await page.$('#endpoints'), null);
    assert.equal(
      await page.$eval(
        '.model-quickstart-protocols button[aria-pressed="true"]',
        (el) => el.value,
      ),
      'openai',
      'legacy endpoint links retain the declared protocol default',
    );
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= window.innerWidth + 2,
      ),
      true,
    );
    await page.goto(
      baseURL + '/model/' + encodeURIComponent('typesafe/jev-1.14'),
    );
    await page
      .waitForSelector('#quick-start .model-quickstart pre')
      .catch(async (e) => {
        console.error(await page.$eval('body', (el) => el.innerText), errors);
        throw e;
      });
    assert.deepEqual(
      await page.$$eval('.model-quickstart-protocols button', (els) =>
        els.map((el) => el.value),
      ),
      ['decisions'],
    );
    const jevCode = await page.$eval(
      '.model-quickstart pre',
      (el) => el.textContent,
    );
    assert.match(jevCode, /\/v1\/decisions/);
    assert.match(jevCode, /questions/);
    assert.equal(
      await page.$('.model-detail-header-actions a[href^="/playground"]'),
      null,
    );
    assert.match(
      await page.$eval(
        '.model-detail-header-actions .model-action-primary',
        (el) => el.textContent,
      ),
      /快速开始/,
    );
    if (screenshotDir)
      await page.screenshot({
        path: `${screenshotDir}/jev-${mobile ? 'mobile' : 'desktop'}.png`,
      });
    assert.deepEqual(errors, []);
    assert.deepEqual(mutations, []);
    await page.close();
    console.log(
      `${mobile ? 'Mobile/dark' : 'Desktop'} protocol labels, metadata boundaries, detail navigation and copy passed`,
    );
  }
} finally {
  await browser.close();
}
