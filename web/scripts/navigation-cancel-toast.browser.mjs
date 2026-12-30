import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createServer, loadConfigFromFile } from 'vite';
import { stop } from 'esbuild';
import puppeteer from 'puppeteer-core';

const root = fileURLToPath(new URL('..', import.meta.url));
process.chdir(root);
const fixture = await fs.mkdtemp(path.join(root, '.nav-cancel-qa-'));
let server;
let browser;

const waitUntil = async (predicate, timeoutMs, message) => {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((r) => setTimeout(r, 25));
  }
  assert.fail(message);
};

try {
  await fs.writeFile(
    path.join(fixture, 'index.html'),
    '<html><meta name="viewport" content="width=device-width,initial-scale=1"><div id="root"></div><script type="module" src="./main.jsx"></script></html>',
  );
  await fs.writeFile(
    path.join(fixture, 'main.jsx'),
    `
import React from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter, Routes, Route } from 'react-router-dom';
import { Layout } from '@douyinfe/semi-ui';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import { UserContext } from '../src/context/User';
import { StatusContext } from '../src/context/Status';
import { ThemeProvider } from '../src/context/Theme';
import Sidebar from '../src/components/layout/SiderBar';
import PersonalOverview from '../src/pages/PersonalOverview';
import UpstreamAccounts from '../src/pages/UpstreamAccounts';
import { initialLocaleReady } from '../src/i18n/i18n';
import '../src/index.css';

await initialLocaleReady;

const adminUser = {
  id: 1,
  username: 'root',
  display_name: 'Root Admin',
  email: 'root@example.test',
  role: 100,
  is_root: true,
};

function App() {
  const [userState, setUserState] = React.useState({ user: adminUser });
  const [statusState, setStatusState] = React.useState({
    status: {
      system_name: '元衡',
      quota_per_unit: 500000,
      price: 1,
      usd_exchange_rate: 7.3,
      quota_display_type: 'USD',
    },
  });
  return (
    <React.StrictMode>
      <UserContext.Provider value={[userState, setUserState]}>
        <StatusContext.Provider value={[statusState, setStatusState]}>
          <ThemeProvider>
            <MemoryRouter initialEntries={['/console/overview']}>
              <div style={{ display: 'flex', minHeight: '100vh' }}>
                <Layout.Sider style={{ width: 220, flexShrink: 0 }}>
                  <Sidebar />
                </Layout.Sider>
                <div style={{ flex: 1, padding: 16 }}>
                  <Routes>
                    <Route path='/console/overview' element={<PersonalOverview />} />
                    <Route path='/console/upstream-accounts' element={<UpstreamAccounts />} />
                  </Routes>
                </div>
              </div>
            </MemoryRouter>
          </ThemeProvider>
        </StatusContext.Provider>
      </UserContext.Provider>
    </React.StrictMode>
  );
}

createRoot(document.getElementById('root')).render(<App />);
`,
  );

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
    server: { host: '127.0.0.1', port: 0, proxy: {}, open: false },
  });
  await server.listen();
  const origin = `http://127.0.0.1:${server.httpServer.address().port}`;

  browser = await puppeteer.launch({
    headless: true,
    executablePath:
      process.env.CHROME_PATH ||
      process.env.PUPPETEER_EXECUTABLE_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    args: process.env.CI ? ['--no-sandbox'] : [],
  });

  // Scenario 1: StrictMode PersonalOverview -> click 账户管理 while requests are in flight,
  // and OpenRouter tab abort -> immediate re-entry.
  const page = await browser.newPage();
  page.setDefaultTimeout(15000);
  await page.setViewport({ width: 1440, height: 960 });
  await page.evaluateOnNewDocument(() => {
    localStorage.setItem('site-language', 'zh-CN');
    localStorage.setItem(
      'user',
      JSON.stringify({ id: 1, username: 'root', role: 100, is_root: true }),
    );
    localStorage.setItem('quota_per_unit', '500000');
    localStorage.setItem('quota_display_type', 'USD');
    localStorage.setItem('price', '1');
  });

  const pageErrors = [];
  const abortedRequests = new Set();
  const heldByPath = new Map();
  let holdOpenRouter = false;

  const trackHeld = (pathname, req) => {
    if (!heldByPath.has(pathname)) heldByPath.set(pathname, []);
    heldByPath.get(pathname).push(req);
  };
  const liveHeldFor = (pathname) =>
    (heldByPath.get(pathname) || []).filter((r) => !abortedRequests.has(r));

  page.on('pageerror', (e) => pageErrors.push(e.message));
  page.on('requestfailed', (req) => {
    if (
      req.url().includes('/api/') &&
      req.failure()?.errorText === 'net::ERR_ABORTED'
    ) {
      abortedRequests.add(req);
    }
  });

  await page.setRequestInterception(true);
  page.on('request', async (req) => {
    const u = new URL(req.url());
    if (u.protocol === 'data:' || u.protocol === 'blob:') return req.continue();
    if (u.origin !== origin) return req.abort();
    if (!u.pathname.startsWith('/api/')) return req.continue();

    if (
      u.pathname === '/api/data/self/activity' ||
      u.pathname === '/api/data/self/month' ||
      u.pathname === '/api/data/self/tokens'
    ) {
      trackHeld(u.pathname, req);
      return;
    }

    if (u.pathname === '/api/user/self') {
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          data: {
            id: 1,
            username: 'root',
            display_name: 'Root Admin',
            email: 'root@example.test',
            role: 100,
            is_root: true,
          },
        }),
      });
    }

    if (u.pathname === '/api/upstream_accounts') {
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          data: [
            {
              id: 1,
              name: '主站-NewAPI',
              account_type: 'newapi',
              base_url: 'https://main-newapi.example.com',
              enabled: true,
              status: 'ready',
              resource_display_mode: 'wallet',
              wallet_balance_usd: 120.5,
              wallet_used_total_usd: 10,
            },
            {
              id: 2,
              name: 'OR-Primary',
              account_type: 'openrouter',
              base_url: 'https://openrouter.ai',
              enabled: true,
              status: 'ready',
              access_token_masked: 'or-***1',
            },
          ],
        }),
      });
    }

    if (u.pathname === '/api/upstream_accounts/settings') {
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          data: { default_balance_alert_threshold_usd: 50 },
        }),
      });
    }

    if (u.pathname === '/api/upstream_accounts/unconfigured') {
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          data: { channel_scope: 'all', items: [], ignored: [] },
        }),
      });
    }

    if (u.pathname === '/api/crs/overview') {
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          sites: [],
          aggregate: null,
          observer: null,
        }),
      });
    }

    if (u.pathname === '/api/crs/accounts') {
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ success: true, data: [], total: 0 }),
      });
    }

    if (u.pathname === '/api/cpa/overview') {
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ success: true, sites: [], accounts: [] }),
      });
    }

    if (u.pathname === '/api/upstream_accounts/2/openrouter/finance') {
      if (holdOpenRouter) {
        trackHeld(u.pathname, req);
        return;
      }
      return req.respond({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          success: true,
          data: {
            credits: { total_credits: 50, total_usage: 10 },
            activity: [],
            site_activity: [],
            channel_activity: [],
            start_date: '2026-12-01',
            end_date: '2026-12-30',
            fetched_at: 1798600000,
          },
        }),
      });
    }

    return req.respond({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, data: {} }),
    });
  });

  await page.goto(`${origin}/${path.basename(fixture)}/index.html`, {
    waitUntil: 'domcontentloaded',
  });
  await page.waitForSelector('a[href="/console/upstream-accounts"]');

  // Wait for StrictMode double-mount to settle and ensure live (non-aborted)
  // requests for month, tokens, and activity are in flight right before navigation.
  const overviewPaths = [
    '/api/data/self/month',
    '/api/data/self/tokens',
    '/api/data/self/activity',
  ];
  await waitUntil(
    () => overviewPaths.every((p) => liveHeldFor(p).length > 0),
    8000,
    'PersonalOverview / UsageCalendar live requests did not start',
  );
  await new Promise((r) => setTimeout(r, 150));
  const liveOverviewRequests = overviewPaths.map((p) => {
    const live = liveHeldFor(p);
    assert.ok(live.length >= 1, `Expected live request for ${p} before click`);
    return { path: p, req: live.at(-1) };
  });
  for (const { path: p, req } of liveOverviewRequests) {
    assert.equal(
      abortedRequests.has(req),
      false,
      `${p} live request should not be aborted prior to clicking 账户管理`,
    );
  }

  // Click 账户管理 while those exact requests are still in flight.
  await page.click('a[href="/console/upstream-accounts"]');
  await page.waitForSelector('[data-upstream-account-card="1"]');
  await waitUntil(
    () => liveOverviewRequests.every(({ req }) => abortedRequests.has(req)),
    5000,
    'Expected live PersonalOverview/UsageCalendar requests to abort with net::ERR_ABORTED upon navigating to 账户管理',
  );
  await new Promise((r) => setTimeout(r, 250));

  const toastsAfterNav = await page.$$eval('.semi-toast', (els) =>
    els.map((e) => e.textContent.trim()),
  );
  assert.deepEqual(
    toastsAfterNav,
    [],
    `Navigating from PersonalOverview to 账户管理 must not pop error toasts, got: ${JSON.stringify(toastsAfterNav)}`,
  );

  // Switch to OpenRouter tab under React.StrictMode, hold the live request pending,
  // switch away to assert that exact live request aborts with net::ERR_ABORTED,
  // then immediately switch back and verify fresh data loads cleanly without banners/toasts.
  const openRouterPath = '/api/upstream_accounts/2/openrouter/finance';
  holdOpenRouter = true;
  const clickTab = async (label) => {
    const handle = await page.evaluateHandle(
      (text) =>
        Array.from(document.querySelectorAll('[role="tab"]')).find((el) =>
          el.textContent?.includes(text),
        ),
      label,
    );
    await handle.asElement().click();
  };
  await clickTab('OpenRouter');
  await waitUntil(
    () => liveHeldFor(openRouterPath).length > 0,
    8000,
    'OpenRouter finance live request did not start',
  );
  await new Promise((r) => setTimeout(r, 150));
  const liveOpenRouterReq = liveHeldFor(openRouterPath).at(-1);
  assert.ok(liveOpenRouterReq);
  assert.equal(abortedRequests.has(liveOpenRouterReq), false);

  holdOpenRouter = false;
  await clickTab('上游账户');
  await waitUntil(
    () => abortedRequests.has(liveOpenRouterReq),
    5000,
    'Expected live OpenRouter finance request to abort with net::ERR_ABORTED when leaving tab',
  );
  await clickTab('OpenRouter');
  await page.waitForFunction(() =>
    document.body.textContent.includes('$40.000000'),
  );
  await new Promise((r) => setTimeout(r, 200));

  const toastsAfterOR = await page.$$eval('.semi-toast', (els) =>
    els.map((e) => e.textContent.trim()),
  );
  const dangerBanners = await page.$$eval('.semi-banner-danger', (els) =>
    els.map((e) => e.textContent.trim()),
  );
  assert.deepEqual(toastsAfterOR, []);
  assert.deepEqual(dangerBanners, []);
  assert.deepEqual(pageErrors, []);

  // Scenario 2: Verify PersonalOverview / UsageCalendar still redirect to /login?expired=true on HTTP 401.
  const page401 = await browser.newPage();
  page401.setDefaultTimeout(15000);
  await page401.evaluateOnNewDocument(() => {
    localStorage.setItem('site-language', 'zh-CN');
    if (window.location.pathname !== '/login') {
      localStorage.setItem(
        'user',
        JSON.stringify({ id: 1, username: 'root', role: 100, is_root: true }),
      );
    }
  });
  let loginRedirectUrl = '';
  await page401.setRequestInterception(true);
  page401.on('request', async (req) => {
    const u = new URL(req.url());
    if (u.protocol === 'data:' || u.protocol === 'blob:') return req.continue();
    if (u.origin !== origin) return req.abort();
    if (u.pathname === '/login') {
      loginRedirectUrl = `${u.pathname}${u.search}`;
      return req.respond({
        status: 200,
        contentType: 'text/html',
        body: '<html><body>login-redirect-ok</body></html>',
      });
    }
    if (!u.pathname.startsWith('/api/')) return req.continue();
    if (u.pathname === '/api/data/self/month') {
      return req.respond({
        status: 401,
        contentType: 'application/json',
        body: JSON.stringify({ success: false, message: 'unauthorized' }),
      });
    }
    return req.respond({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        success: true,
        data: { id: 1, username: 'root', role: 100, is_root: true },
      }),
    });
  });
  await page401.goto(`${origin}/${path.basename(fixture)}/index.html`, {
    waitUntil: 'domcontentloaded',
  });
  await waitUntil(
    () => loginRedirectUrl === '/login?expired=true',
    8000,
    `Expected HTTP 401 on PersonalOverview to redirect to /login?expired=true, got: ${loginRedirectUrl}`,
  );
  const storedUserAfter401 = await page401.evaluate(() =>
    localStorage.getItem('user'),
  );
  assert.equal(
    storedUserAfter401,
    null,
    'HTTP 401 must clear stored user before redirecting to login',
  );

  console.log(
    JSON.stringify({
      passed: true,
      abortedAfterNav: liveOverviewRequests.map((x) => x.path),
      openRouterAborted: true,
      loginRedirectUrl,
      checks:
        'strict-mode,exact-request-abort-on-nav,no-cancel-toast,openrouter-exact-abort-and-reload,overview-401-login-redirect',
    }),
  );
} finally {
  await browser?.close();
  await server?.close();
  stop();
  await fs.rm(fixture, { recursive: true, force: true });
}
