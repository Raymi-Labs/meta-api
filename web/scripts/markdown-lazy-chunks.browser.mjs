// Serve the shipped chunks. Replace only the agreement API response, from plain
// to rich Markdown, inside the same mounted production DocumentRenderer.
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { gzipSync } from 'node:zlib';
import { parseAst, preview } from 'vite';
import puppeteer from 'puppeteer-core';

const root = fileURLToPath(new URL('..', import.meta.url));
const dist = path.join(root, 'dist');
const assets = path.join(dist, 'assets');
const captures =
  process.env.WAVE5B_QA_DIR ||
  (await fs.mkdtemp(path.join(os.tmpdir(), 'wave5-5b-qa-')));
await fs.mkdir(captures, { recursive: true });
const plain = [
  '# Rendering notes',
  '',
  'Plans start at $19.99 and $29.99 per month.',
  '',
  '| Plan | Seats |',
  '| --- | ---: |',
  '| Basic | 2 |',
  '',
  '```js',
  'const answer = 42;',
  '```',
].join('\n');
const rich = [
  '# Equations and diagrams',
  '',
  'Energy is $E = mc^2$.',
  '',
  'Cost is $19.99 ($0.5$ units), and $0 < x < 1$.',
  '',
  '$$\\int_0^1 x^2 dx$$',
  '',
  '```mermaid',
  'graph TD; A[Start]-->B[Done]',
  '```',
].join('\n');
const heavy = /(?:katex|mermaid).*\.(?:js|css)$/i;
const productionFiles = await fs.readdir(assets);
const productionChunks = [];
for (const pattern of [
  /^MarkdownRenderer-.*\.js$/,
  /^markdown-.*\.js$/,
  /^katex-.*\.js$/,
  /^katex-.*\.css$/,
  /^mermaid(?:\.core)?-.*\.js$/,
]) {
  const matches = productionFiles.filter((name) => pattern.test(name));
  assert.equal(
    matches.length,
    1,
    `expected one production asset for ${pattern}: ${matches}`,
  );
  const name = matches[0];
  const bytes = await fs.readFile(path.join(assets, name));
  const info = { name, bytes: bytes.length, gzip: gzipSync(bytes).length };
  if (/^(MarkdownRenderer|markdown)-/.test(name)) {
    info.staticImports = parseAst(bytes.toString())
      .body.filter(
        (node) =>
          node.source &&
          [
            'ExportNamedDeclaration',
            'ExportAllDeclaration',
            'ImportDeclaration',
          ].includes(node.type),
      )
      .map((node) => node.source.value);
    assert.ok(
      info.staticImports.every((specifier) => !heavy.test(specifier)),
      `${name} statically references a heavyweight asset: ${JSON.stringify(info.staticImports)}`,
    );
  }
  productionChunks.push(info);
}
const html = await fs.readFile(path.join(dist, 'index.html'), 'utf8');
assert.doesNotMatch(html, /<(?:link|script)\b[^>]*(?:katex|mermaid)/i);
const filenames = (await fs.readdir(assets)).filter(
  (name) => !/ \d+\./.test(name),
);
const chunks = [];
for (const pattern of [
  /^MarkdownRenderer-.*\.js$/,
  /^markdown-.*\.js$/,
  /^katex-.*\.js$/,
  /^katex-.*\.css$/,
  /^mermaid[.-].*\.js$/,
]) {
  const matches = filenames.filter((name) => pattern.test(name));
  assert.equal(
    matches.length,
    1,
    `Build the current app before running this test (${pattern}): ${matches}`,
  );
  const name = matches[0];
  const bytes = await fs.readFile(path.join(assets, name));
  const info = { name, bytes: bytes.length, gzip: gzipSync(bytes).length };
  if (/^(MarkdownRenderer|markdown)-/.test(name)) {
    info.imports = parseAst(bytes.toString())
      .body.filter(
        (node) =>
          node.source &&
          [
            'ExportNamedDeclaration',
            'ExportAllDeclaration',
            'ImportDeclaration',
          ].includes(node.type),
      )
      .map((node) => node.source.value);
    assert.ok(
      info.imports.length > 0 && info.imports.every((id) => !heavy.test(id)),
      JSON.stringify(info),
    );
  }
  chunks.push(info);
}

let server, browser;
const errors = [];
const runs = [];
try {
  server = await preview({
    root,
    configFile: false,
    preview: { host: '127.0.0.1', port: 0, open: false, proxy: {} },
  });
  const origin = `http://127.0.0.1:${server.httpServer.address().port}`;
  browser = await puppeteer.launch({
    headless: true,
    executablePath:
      process.env.PUPPETEER_EXECUTABLE_PATH ||
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  });
  for (const [device, width, height, theme] of [
    ['desktop', 1440, 900, 'dark'],
    ['mobile', 390, 844, 'light'],
  ]) {
    const context = await browser.createBrowserContext();
    try {
      const page = await context.newPage();
      await page.setViewport({ width, height });
      await page.setCacheEnabled(false);
      await page.evaluateOnNewDocument(
        (cached, theme) => {
          localStorage.setItem('user_agreement', cached);
          localStorage.setItem('theme-mode', theme);
          localStorage.setItem('site-language', 'zh-CN');
          localStorage.setItem('i18nextLng', 'zh-CN');
        },
        plain,
        theme,
      );
      let releaseRich;
      const requests = [];
      page.on('pageerror', (e) => errors.push(e.message));
      page.on('console', (m) => {
        if (m.type() === 'error') errors.push(m.text());
      });
      page.on('requestfailed', (r) =>
        errors.push(`${r.method()} ${r.url()} ${r.failure()?.errorText}`),
      );
      await page.setRequestInterception(true);
      page.on('request', (request) => {
        const url = new URL(request.url());
        const reply = (data) =>
          request.respond({
            status: 200,
            contentType: 'application/json',
            body: JSON.stringify({ success: true, data }),
          });
        if (url.origin !== origin && ['http:', 'https:'].includes(url.protocol))
          return request.abort();
        if (url.pathname.startsWith('/assets/'))
          requests.push(path.basename(url.pathname));
        if (url.pathname === '/api/user-agreement') {
          releaseRich = () => reply(rich);
          return;
        }
        if (url.pathname === '/api/status')
          return reply({
            setup: true,
            user_agreement_enabled: true,
            quota_per_unit: 500000,
            system_name: 'Meta API',
          });
        if (url.pathname.startsWith('/api/')) return reply([]);
        return request.continue();
      });
      await page.goto(`${origin}/user-agreement`, {
        waitUntil: 'domcontentloaded',
      });
      await page.waitForSelector('.markdown-body pre code.hljs .hljs-keyword');
      await page.waitForNetworkIdle({ concurrency: 1, idleTime: 800 }); // only the held document response is outstanding
      assert.equal(
        await page.$eval('.markdown-body h1', (e) => e.textContent),
        'Rendering notes',
      );
      assert.equal(
        await page.$eval('.markdown-body td', (e) => e.textContent),
        'Basic',
      );
      assert.equal(
        await page.$eval('.markdown-body pre code', (e) =>
          e.textContent.trim(),
        ),
        'const answer = 42;',
      );
      assert.equal(
        await page.$eval('.markdown-body p', (e) => e.textContent),
        'Plans start at $19.99 and $29.99 per month.',
      );
      const plainHeavy = requests.filter((name) => heavy.test(name));
      assert.deepEqual(plainHeavy, []);
      const start = requests.length;
      assert.equal(typeof releaseRich, 'function');
      await releaseRich();
      await page.waitForFunction(
        () =>
          document.querySelectorAll('.markdown-body .katex').length === 4 &&
          document.querySelector('.katex-display') &&
          document
            .querySelector('.mermaid-container svg .nodeLabel')
            ?.textContent.includes('Start'),
        { timeout: 30000 },
      );
      assert.deepEqual(
        await page.$$eval('.markdown-body .katex annotation', (nodes) =>
          nodes.map((node) => node.textContent),
        ),
        ['E = mc^2', '0.5', '0 < x < 1', '\\int_0^1 x^2 dx'],
      );
      assert.ok(
        await page.$$eval('.markdown-body p', (nodes) =>
          nodes.some((node) => node.textContent.startsWith('Cost is $19.99 (')),
        ),
      );
      assert.match(
        await page.$eval('.mermaid-container svg', (e) => e.textContent),
        /Start/,
      );
      assert.match(
        await page.$eval('.mermaid-container svg', (e) => e.textContent),
        /Done/,
      );
      await page.waitForNetworkIdle();
      await page.evaluate(async () => {
        await document.fonts.ready;
        document
          .querySelector('.markdown-body')
          .scrollIntoView({ block: 'center' });
      });
      const richAssets = requests.slice(start);
      const richHeavy = richAssets.filter((name) => heavy.test(name));
      for (const pattern of [
        /^katex-.*\.js$/i,
        /^katex-.*\.css$/i,
        /^mermaid[.-].*\.js$/i,
      ])
        assert.equal(
          richHeavy.filter((name) => pattern.test(name)).length,
          1,
          `${pattern}: ${richHeavy}`,
        );
      assert.equal(
        await page.evaluate(
          () =>
            document.body.getAttribute('theme-mode') === 'dark' &&
            document.documentElement.classList.contains('dark'),
        ),
        theme === 'dark',
      );
      assert.deepEqual(errors, []);
      const screenshot = path.join(
        captures,
        `markdown-math-mermaid-${device}-${theme}.png`,
      );
      await page.screenshot({ path: screenshot });
      runs.push({
        device,
        theme,
        plainHeavy,
        richHeavy,
        additionalRequests: richAssets,
        screenshot,
      });
    } finally {
      await context.close();
    }
  }
  console.log(
    JSON.stringify(
      {
        browser: await browser.version(),
        productionChunks,
        fixtureChunks: chunks,
        runs,
        errors,
      },
      null,
      2,
    ),
  );
} finally {
  try {
    await browser?.close();
  } finally {
    await server?.close();
  }
}
