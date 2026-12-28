import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import puppeteer from 'puppeteer-core';
import { mcodeCatalog } from './mcode-download-fixture.mjs';

// Exercise the real project shell with public, synthetic catalog/download data.
const baseURL = process.env.DOWNLOAD_TEST_URL || 'http://127.0.0.1:5187';
const screenshotDir = process.env.DOWNLOAD_SCREENSHOT_DIR;
if (screenshotDir) await mkdir(screenshotDir, { recursive: true });
const downloadDir = await mkdtemp(join(tmpdir(), 'desktop-download-test-'));
const catalog = {
  version: '1.2.3',
  pub_date: '2026-10-17T00:00:00Z',
  packages: [
    ['macos-arm64', 'aarch64.dmg'],
    ['macos-x64', 'x64.dmg'],
    ['windows-x64', 'x64-setup.exe'],
  ].map(([id, suffix]) => ({
    id,
    filename: `YuanHeng.Desktop_1.2.3_${suffix}`,
    size: 23416225,
    url: `https://meta-api.vip/desktop/update/releases/1.2.3/YuanHeng.Desktop_1.2.3_${suffix}`,
  })),
};
const browser = await puppeteer.launch({
  executablePath:
    process.env.CHROME_PATH ||
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  headless: true,
});
try {
  for (const [width, language, dark] of [
    [1440, 'zh', false],
    [320, 'en', true],
  ]) {
    const page = await browser.newPage();
    const errors = [];
    const downloads = [];
    let catalogMode = 'ready';
    let mcodeStatus = 200;
    page.on('pageerror', (error) => errors.push(error.message));
    await page.setViewport({ width, height: 1100 });
    await page.emulateMediaFeatures([
      { name: 'prefers-color-scheme', value: dark ? 'dark' : 'light' },
    ]);
    await page.evaluateOnNewDocument(
      (language, dark) => {
        localStorage.setItem(
          'site-language',
          language === 'zh' ? 'zh-CN' : language,
        );
        localStorage.setItem('theme-mode', dark ? 'dark' : 'light');
      },
      language,
      dark,
    );
    const session = await page.createCDPSession();
    await session.send('Browser.setDownloadBehavior', {
      behavior: 'allow',
      downloadPath: downloadDir,
    });
    await page.setRequestInterception(true);
    page.on('request', async (request) => {
      const url = new URL(request.url());
      if (url.origin !== new URL(baseURL).origin) {
        if (
          [...catalog.packages, ...mcodeCatalog.packages].some((item) =>
            url.pathname.endsWith(`/${item.filename}`),
          )
        ) {
          const filename = url.pathname.split('/').at(-1);
          downloads.push(url.href);
          await request.respond({
            status: 200,
            contentType: 'application/octet-stream',
            headers: {
              'Content-Disposition': `attachment; filename="${filename}"`,
            },
            body: `fixture:${url.href}`,
          });
        } else await request.abort();
      } else if (url.pathname === '/mcode/downloads.json') {
        await request.respond({
          status: mcodeStatus,
          contentType: 'application/json',
          body: JSON.stringify(mcodeCatalog),
        });
      } else if (url.pathname === '/desktop/update/downloads.json') {
        const body =
          catalogMode === 'custom'
            ? {
                ...catalog,
                packages: catalog.packages.map((item) => ({
                  ...item,
                  url: item.url.replace('meta-api.vip', 'custom.example.com'),
                })),
              }
            : catalog;
        await request.respond({
          status: catalogMode === 'error' ? 503 : 200,
          contentType: 'application/json',
          body: JSON.stringify(body),
        });
      } else if (url.pathname.startsWith('/api/')) {
        await request.respond({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify({
            success: true,
            data:
              url.pathname === '/api/status'
                ? { setup: true, system_name: '元衡 API', logo: '/logo.png' }
                : [],
          }),
        });
      } else await request.continue();
    });
    const ready = () => page.waitForSelector('article.desktop-download-card');
    await page.goto(`${baseURL}/download`, { waitUntil: 'networkidle0' });
    await ready();
    const guideSteps = () =>
      page.$$eval('.desktop-guide li', (items) =>
        items.map((i) => i.textContent),
      );
    assert.equal(
      await page.$eval('.desktop-guide', (el) => el.open),
      width > 880,
    );
    assert.equal((await guideSteps()).length, 3);
    const manualSteps = () =>
      page.$$eval('.desktop-manual li', (items) =>
        items.map((i) => i.textContent),
      );
    assert.match((await manualSteps())[1], /API/);
    assert.equal((await manualSteps()).length, 3);
    assert.equal(
      await page.$eval('.desktop-guide-jump', (a) => a.hash),
      '#desktop-manual',
    );
    assert.equal((await page.$$('.desktop-download-products small')).length, 2);
    assert.match(
      await page.$eval('.desktop-download-shared', (el) => el.textContent),
      /共用元衡账号和余额|account and balance/,
    );
    await page.focus('.desktop-guide summary');
    await page.keyboard.press('Enter');
    assert.equal(
      await page.$eval('.desktop-guide', (el) => el.open),
      width <= 880,
    );
    await page.keyboard.press('Enter');
    assert.equal(
      await page.$$eval('.desktop-download-action', (links) => links.length),
      3,
    );
    assert.equal(
      await page.$$eval('.desktop-download-backups a', (links) => links.length),
      6,
    );
    assert.equal(await page.$('a a'), null);
    assert.equal(
      await page.$eval(
        '.desktop-download-backups span',
        (el) => el.textContent,
      ),
      language === 'en' ? 'Alternative downloads' : '备用线路',
    );
    const links = await page.$$eval('article:first-child a', (nodes) =>
      nodes.map((a) => a.href),
    );
    assert.equal(new URL(links[0]).search, '?origin=1');
    assert.equal(new URL(links[1]).host, 'download.meta-api.vip');
    assert.equal(new URL(links[2]).host, 'github.com');
    // Keyboard navigation reaches the main action and both independent backups.
    await page.focus('article:first-child .desktop-download-action');
    for (const link of links) {
      assert.equal(
        await page.evaluate(() => document.activeElement.href),
        link,
      );
      await page.keyboard.press('Tab');
    }
    // Each link actually delivers its own attachment and leaves the page intact.
    for (let i = 0; i < links.length; i++) {
      const filename = new URL(links[i]).pathname.split('/').at(-1);
      const path = join(downloadDir, filename);
      const anchors = await page.$$('article:first-child a');
      await anchors[i].click();
      let contents;
      for (let attempt = 0; attempt < 60; attempt++) {
        try {
          contents = await readFile(path, 'utf8');
          break;
        } catch {
          /* await browser download */
        }
        await new Promise((resolve) => setTimeout(resolve, 100));
      }
      assert.equal(contents, `fixture:${links[i]}`);
      await rm(path);
      assert.equal(page.url(), `${baseURL}/download`);
    }
    assert.deepEqual(downloads, links);
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth > innerWidth,
      ),
      false,
    );
    if (screenshotDir)
      await page.screenshot({
        path: join(screenshotDir, `download-${width}-${language}.png`),
        fullPage: true,
      });
    await page.reload({ waitUntil: 'networkidle0' });
    await ready();
    catalogMode = 'error';
    await page.reload({ waitUntil: 'networkidle0' });
    await page.waitForSelector('.desktop-download-empty button');
    assert.equal(await page.$('article.desktop-download-card'), null);
    catalogMode = 'ready';
    await page.click('.desktop-download-empty button');
    await ready();
    catalogMode = 'custom';
    await page.reload({ waitUntil: 'networkidle0' });
    await ready();
    assert.equal(await page.$('.desktop-download-backups'), null);
    assert.equal(
      await page.$eval('.desktop-download-action', (a) => new URL(a.href).host),
      'custom.example.com',
    );
    await page.click('.desktop-download-products a:last-child');
    await page.waitForSelector('.mcode-checksum');
    assert.equal(page.url(), `${baseURL}/download?product=mcode`);
    assert.equal(await page.$('#android'), null);
    assert.equal((await guideSteps()).length, 4);
    assert.match((await guideSteps())[2], /Shift/);
    assert.equal(
      await page.$eval('.desktop-guide kbd', (el) => el.textContent),
      'Shift',
    );
    const instructions = await manualSteps();
    assert.equal(instructions.length, 4);
    assert.match(instructions[0], /Claude Code.*Codex CLI/);
    assert.match(instructions[1], /Git.*(基准分支|base branch)/);
    assert.match(instructions[2], /Shift.*(普通点击|normal click)/);
    assert.match(instructions[3], /Git (工作树|worktree)/);
    assert.match(instructions[3], /分别打开各个会话|Open each thread/);
    assert.match(
      await page.$eval('.desktop-manual blockquote', (n) => n.textContent),
      /搜索框|search field/,
    );
    await page.focus('.desktop-guide-jump');
    await page.keyboard.press('Enter');
    await page.waitForFunction(
      () =>
        location.hash === '#desktop-manual' &&
        document.querySelector('#desktop-manual').getBoundingClientRect().top <
          innerHeight,
    );
    assert.ok(
      await page.$eval(
        '#desktop-manual',
        (n) => n.getBoundingClientRect().top >= 64,
      ),
    );
    assert.deepEqual(
      await page.$$eval('.desktop-download-action', (nodes) =>
        nodes.map((n) => n.href),
      ),
      mcodeCatalog.packages.map((item) => item.directUrl),
    );
    await page.reload({ waitUntil: 'networkidle0' });
    await page.waitForSelector('.mcode-checksum');
    await page.click('.mcode-checksum summary');
    assert.equal(
      await page.$eval('.mcode-checksum code', (n) => n.innerText),
      mcodeCatalog.packages[0].sha256,
    );
    assert.equal(
      await page.evaluate(
        () => document.documentElement.scrollWidth > innerWidth,
      ),
      false,
    );
    const installer = mcodeCatalog.packages[0];
    const file = join(downloadDir, installer.filename);
    await page.focus('.desktop-download-action');
    await page.keyboard.press('Enter');
    for (let i = 0; i < 60; i++) {
      if (await readFile(file, 'utf8').catch(() => null)) break;
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    assert.equal(
      await readFile(file, 'utf8'),
      `fixture:${installer.directUrl}`,
    );
    await rm(file);
    await page.click('.desktop-download-products a:first-child');
    await page.waitForSelector('#android');
    await ready();
    assert.equal(await page.$('.mcode-checksum'), null);
    mcodeStatus = 503;
    await page.goBack();
    await page.waitForSelector('.mcode-fallback');
    assert.match((await guideSteps())[1], /Git/);
    assert.equal((await manualSteps()).length, 4);
    assert.equal(await page.$('.desktop-download-action'), null);
    mcodeStatus = 200;
    await page.click('.desktop-download-empty button');
    await page.waitForSelector('.mcode-checksum');
    assert.deepEqual(errors, []);
    await page.close();
  }
  console.log(
    'desktop download browser: links, attachments, keyboard, mobile, language, refresh, error retry and custom URLs passed',
  );
} finally {
  await browser.close();
  await rm(downloadDir, { recursive: true, force: true });
}
