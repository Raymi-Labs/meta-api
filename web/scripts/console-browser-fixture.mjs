import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import puppeteer from 'puppeteer-core';
import { createServer, loadConfigFromFile } from 'vite';
import { stop } from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));

export async function withBrowserFixture(entry, check) {
  const originalCwd = process.cwd();
  process.chdir(root);
  const dir = await fs.mkdtemp(path.join(root, '.console-qa-'));
  let server, browser;
  try {
    await fs.writeFile(
      path.join(dir, 'index.html'),
      '<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><div id="root"></div><script type="module" src="./entry.jsx"></script>',
    );
    await fs.writeFile(path.join(dir, 'entry.jsx'), entry);
    const { config } = await loadConfigFromFile(
      { command: 'serve', mode: 'development' },
      path.join(root, 'vite.config.js'),
    );
    server = await createServer({
      ...config,
      configFile: false,
      root,
      plugins: config.plugins
        .flat(Infinity)
        .filter((p) => p?.name !== '@code-inspector/vite'),
      server: {
        host: '127.0.0.1',
        port: 0,
        hmr: false,
        watch: null,
        open: false,
        proxy: {},
      },
    });
    await server.listen();
    browser = await puppeteer.launch({
      headless: true,
      executablePath:
        process.env.CHROME_PATH ||
        process.env.PUPPETEER_EXECUTABLE_PATH ||
        '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
      args: process.env.CI ? ['--no-sandbox'] : [],
    });
    const page = await browser.newPage();
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));
    await page.setViewport({ width: 1440, height: 960 });
    try {
      await page.goto(
        server.resolvedUrls.local[0] + path.basename(dir) + '/index.html',
      );
      await check(page);
      assert.deepEqual(errors, []);
    } catch (error) {
      console.error(
        errors,
        await page.evaluate(() => document.body.innerText.slice(-2000)),
      );
      throw error;
    }
  } finally {
    try {
      await browser?.close();
    } finally {
      try {
        await server?.close();
      } finally {
        await fs.rm(dir, { recursive: true, force: true });
        await stop();
        process.chdir(originalCwd);
      }
    }
  }
}

export async function checkWidths(page, screenshotPrefix) {
  for (const width of [390, 1440]) {
    await page.setViewport({ width, height: 900 });
    for (const theme of ['light', 'dark']) {
      await page.evaluate((theme) => {
        const dark = theme === 'dark';
        document.documentElement.classList.toggle('dark', dark);
        document.documentElement.style.colorScheme = theme;
        if (dark) document.body.setAttribute('theme-mode', 'dark');
        else document.body.removeAttribute('theme-mode');
      }, theme);
      await page.evaluate(
        () =>
          new Promise((resolve) =>
            requestAnimationFrame(() => requestAnimationFrame(resolve)),
          ),
      );
      await page.waitForFunction(
        () => document.documentElement.scrollWidth <= innerWidth,
        { timeout: 4000 },
      );
      if (screenshotPrefix)
        await page.screenshot({
          path: `${screenshotPrefix}-${width}-${theme}.png`,
        });
    }
  }
}

export const clickText = async (page, selector, text) => {
  const match = await page.waitForFunction(
    (selector, text) =>
      Array.from(document.querySelectorAll(selector)).find(
        (el) => el.getClientRects().length && el.textContent.trim() === text,
      ),
    {},
    selector,
    text,
  );
  await match.asElement().click();
};
