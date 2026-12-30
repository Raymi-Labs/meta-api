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
import puppeteer from 'puppeteer-core';
import { startBuiltPreview } from './built-preview.mjs';

async function main() {
  const previewServer = await startBuiltPreview();
  const base = previewServer.base.replace(/\/$/, '');

  const browser = await puppeteer.launch({
    executablePath:
      process.env.CHROME_PATH ||
      process.env.PUPPETEER_EXECUTABLE_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    headless: true,
    args: process.env.CI ? ['--no-sandbox'] : [],
  });

  const baseStatus = {
    system_name: 'Meta API',
    footer_html: '',
    logo: '/yuanheng-logo.png',
    chats: '[]',
    server_address: base,
    quota_per_unit: 500000,
    price: 1,
    usd_exchange_rate: 7,
    quota_display_type: 'USD',
    setup: true,
    email_verification: true,
    github_oauth: true,
    github_client_id: 'gh-client-fixture',
    custom_oauth_providers: [
      {
        id: 1,
        name: 'Google',
        slug: 'google',
        icon: 'si:google',
        client_id: 'google-client-fixture',
        authorization_endpoint: 'https://accounts.google.com/o/oauth2/v2/auth',
        scopes: 'openid profile email',
      },
    ],
    turnstile_check: true,
    turnstile_site_key: 'local-turnstile-sitekey',
    user_agreement_enabled: false,
    privacy_policy_enabled: false,
  };

  async function createIsolatedPage({ autoVerifyTurnstile = true } = {}) {
    const page = await browser.newPage();
    await page.setViewport({ width: 1280, height: 900 });
    const requests = [];
    const state = {
      status: { ...baseStatus },
      resetPasswordShouldSucceed: false,
      oauthStateShouldSucceed: false,
      registerShouldSucceed: false,
    };

    await page.evaluateOnNewDocument((autoVerify) => {
      localStorage.clear();
      localStorage.setItem('site-language', 'zh');
      window.__turnstileEvents = {
        renders: 0,
        resets: 0,
        tokenSeq: 0,
        callbacks: [],
      };
      window.__triggerTurnstileVerify = () => {
        const cb =
          window.__turnstileEvents.callbacks[
            window.__turnstileEvents.callbacks.length - 1
          ];
        if (!cb) return '';
        window.__turnstileEvents.tokenSeq += 1;
        const tok = `mock-cf-token-${window.__turnstileEvents.tokenSeq}`;
        cb(tok);
        return tok;
      };
      window.turnstile = {
        render(container, options) {
          window.__turnstileEvents.renders += 1;
          const id = `w-${window.__turnstileEvents.renders}`;
          const el = document.createElement('div');
          el.dataset.turnstileWidget = id;
          el.style.cssText = 'width: 300px; height: 65px';
          el.textContent = 'Mock Turnstile';
          container.appendChild(el);
          window.__turnstileEvents.callbacks.push(options.callback);
          if (autoVerify) {
            setTimeout(() => {
              window.__turnstileEvents.tokenSeq += 1;
              options.callback?.(
                `mock-cf-token-${window.__turnstileEvents.tokenSeq}`,
              );
            }, 20);
          }
          return id;
        },
        reset() {
          window.__turnstileEvents.resets += 1;
          if (autoVerify) {
            const cb =
              window.__turnstileEvents.callbacks[
                window.__turnstileEvents.callbacks.length - 1
              ];
            setTimeout(() => {
              window.__turnstileEvents.tokenSeq += 1;
              cb?.(`mock-cf-token-${window.__turnstileEvents.tokenSeq}`);
            }, 20);
          }
        },
        remove() {},
        getResponse() {
          return '';
        },
        isExpired() {
          return false;
        },
      };
    }, autoVerifyTurnstile);

    await page.setRequestInterception(true);
    page.on('request', (req) => {
      const url = req.url();
      if (url.startsWith('https://challenges.cloudflare.com/')) {
        req.abort();
        return;
      }
      if (
        url.startsWith('https://github.com/') ||
        url.startsWith('https://accounts.google.com/')
      ) {
        requests.push({ method: req.method(), url });
        req.respond({
          status: 200,
          contentType: 'text/plain',
          body: 'oauth-redirect-intercepted',
        });
        return;
      }
      if (!url.startsWith(`${base}/api/`)) {
        req.continue();
        return;
      }
      const parsed = new URL(url);
      requests.push({
        method: req.method(),
        pathname: parsed.pathname,
        search: parsed.search,
        params: Object.fromEntries(parsed.searchParams.entries()),
        body: req.postData() || '',
      });

      const json = (payload) =>
        req.respond({
          status: 200,
          contentType: 'application/json',
          body: JSON.stringify(payload),
        });

      if (parsed.pathname === '/api/status') {
        return json({ success: true, message: '', data: state.status });
      }
      if (parsed.pathname === '/api/user/logout') {
        return json({ success: true, message: '' });
      }
      if (parsed.pathname === '/api/user/login') {
        return json({
          success: false,
          message: '用户名或密码错误',
        });
      }
      if (parsed.pathname === '/api/oauth/state') {
        if (state.oauthStateShouldSucceed) {
          return json({
            success: true,
            message: '',
            data: 'state-from-server',
          });
        }
        return json({
          success: false,
          message: 'Turnstile 校验失败，请刷新重试！',
        });
      }
      if (parsed.pathname === '/api/verification') {
        return json({ success: true, message: '' });
      }
      if (parsed.pathname === '/api/user/register') {
        if (state.registerShouldSucceed) {
          return json({ success: true, message: '' });
        }
        return json({ success: false, message: '验证码错误' });
      }
      if (parsed.pathname === '/api/reset_password') {
        if (state.resetPasswordShouldSucceed) {
          return json({ success: true, message: '' });
        }
        return json({
          success: false,
          message: 'Turnstile 校验失败，请刷新重试！',
        });
      }
      return json({ success: true, message: '', data: {} });
    });

    return { page, requests, state };
  }

  try {
    // The login widget sits between the privacy policy and Continue on both layouts.
    {
      const { page, state } = await createIsolatedPage();
      state.status.user_agreement_enabled = true;
      state.status.privacy_policy_enabled = true;
      await page.goto(`${base}/login`, { waitUntil: 'networkidle0' });
      await page.waitForSelector('[data-turnstile-widget]');
      for (const width of [1280, 375]) {
        await page.setViewport({ width, height: 900 });
        const inOrder = await page.evaluate(() => {
          const rect = (selector) =>
            document.querySelector(selector).getBoundingClientRect();
          const privacy = rect('.auth-consent a[href="/privacy-policy"]');
          const widget = rect('[data-turnstile-widget]');
          const submit = rect('.auth-submit');
          return privacy.bottom < widget.top && widget.bottom < submit.top;
        });
        assert.ok(inOrder, `misplaced login Turnstile at ${width}px`);
      }
      await page.close();
    }

    // Scenario 1: /login password login does NOT require Turnstile, while OAuth DOES require Turnstile and recovers on error.
    {
      const { page, requests } = await createIsolatedPage({
        autoVerifyTurnstile: false,
      });
      await page.goto(`${base}/login`, { waitUntil: 'networkidle0' });
      await page.waitForSelector('input[name="username"]');

      // Password login works immediately even before Turnstile verifies.
      await page.type('input[name="username"]', 'alice');
      await page.type('input[name="password"]', 'secret1234');
      await page.click('button[type="submit"]');
      await new Promise((r) => setTimeout(r, 150));

      const loginReqs = requests.filter(
        (r) => r.pathname === '/api/user/login',
      );
      assert.equal(
        loginReqs.length,
        1,
        'password login should fire without waiting for Turnstile',
      );
      assert.equal(
        loginReqs[0].search,
        '',
        'password login must not attach turnstile query',
      );

      // Clicking GitHub BEFORE Turnstile verifies must NOT request /api/oauth/state.
      await page.click('button[aria-label="使用 GitHub 继续"]');
      await new Promise((r) => setTimeout(r, 150));
      assert.equal(
        requests.filter((r) => r.pathname === '/api/oauth/state').length,
        0,
        'OAuth must wait for Turnstile token before requesting /api/oauth/state',
      );

      // Trigger Turnstile token, click GitHub; /api/oauth/state receives turnstile token and returns error -> button & widget must reset.
      const token = await page.evaluate(() =>
        window.__triggerTurnstileVerify(),
      );
      assert.ok(token);
      await page.click('button[aria-label="使用 GitHub 继续"]');
      await new Promise((r) => setTimeout(r, 250));

      const oauthStateReqs = requests.filter(
        (r) => r.pathname === '/api/oauth/state',
      );
      assert.equal(oauthStateReqs.length, 1);
      assert.equal(oauthStateReqs[0].params.turnstile, token);

      const afterFailure = await page.evaluate(() => ({
        resets: window.__turnstileEvents.resets,
        githubDisabled: document.querySelector(
          'button[aria-label="使用 GitHub 继续"]',
        )?.disabled,
      }));
      assert.equal(
        afterFailure.resets,
        1,
        'failed OAuth state must reset Turnstile widget',
      );
      assert.equal(
        afterFailure.githubDisabled,
        false,
        'failed OAuth state must re-enable GitHub button',
      );
      await page.close();
    }

    // Scenario 2: /register verification, register submit, and OAuth all pass Turnstile and reset widget after each call.
    {
      const { page, requests } = await createIsolatedPage({
        autoVerifyTurnstile: true,
      });
      await page.goto(`${base}/register?aff=INV42`, {
        waitUntil: 'networkidle0',
      });
      await page.waitForSelector('input[name="email"]');
      await new Promise((r) => setTimeout(r, 100));

      // OAuth click on /register passes both aff and turnstile, then resets widget on failure.
      await page.click('button[aria-label="使用 Google 继续"]');
      await new Promise((r) => setTimeout(r, 250));
      const oauthStateReqs = requests.filter(
        (r) => r.pathname === '/api/oauth/state',
      );
      assert.equal(oauthStateReqs.length, 1);
      assert.equal(oauthStateReqs[0].params.aff, 'INV42');
      assert.equal(oauthStateReqs[0].params.turnstile, 'mock-cf-token-1');

      // Wait for auto-reset verification token #2, send verification code, verify token & reset.
      await new Promise((r) => setTimeout(r, 100));
      await page.type('input[name="email"]', 'user+tag@example.com');
      const getCodeBtn = await page.evaluateHandle(() =>
        [...document.querySelectorAll('button')].find((b) =>
          b.textContent.includes('获取验证码'),
        ),
      );
      await getCodeBtn.click();
      await new Promise((r) => setTimeout(r, 200));
      const verifyReqs = requests.filter(
        (r) => r.pathname === '/api/verification',
      );
      assert.equal(verifyReqs.length, 1);
      assert.equal(verifyReqs[0].params.turnstile, 'mock-cf-token-2');
      assert.equal(verifyReqs[0].params.email, 'user+tag@example.com');

      // Wait for token #3, submit register form, verify token & reset on error.
      await new Promise((r) => setTimeout(r, 100));
      await page.type('input[name="username"]', 'newuser42');
      await page.type('input[name="password"]', 'Password123!');
      await page.type('input[name="password2"]', 'Password123!');
      await page.type('input[name="verification_code"]', '123456');
      await page.click('button[type="submit"]');
      await new Promise((r) => setTimeout(r, 200));

      const registerReqs = requests.filter(
        (r) => r.pathname === '/api/user/register',
      );
      assert.equal(registerReqs.length, 1);
      assert.equal(registerReqs[0].params.turnstile, 'mock-cf-token-3');
      const resets = await page.evaluate(() => window.__turnstileEvents.resets);
      assert.equal(
        resets,
        3,
        'OAuth, verification, and register must each reset Turnstile',
      );
      await page.close();
    }

    // Scenario 3: /reset retries cleanly after Turnstile failure without premature cooldown, then encodes email & resets on success.
    {
      const { page, requests, state } = await createIsolatedPage({
        autoVerifyTurnstile: true,
      });
      await page.goto(`${base}/reset`, { waitUntil: 'networkidle0' });
      await page.waitForSelector('input[name="email"]');
      await new Promise((r) => setTimeout(r, 100));

      await page.type('input[name="email"]', 'alice+reset@example.com');
      await page.click('button[type="submit"]');
      await new Promise((r) => setTimeout(r, 200));

      let resetReqs = requests.filter(
        (r) => r.pathname === '/api/reset_password',
      );
      assert.equal(resetReqs.length, 1);
      assert.equal(resetReqs[0].params.email, 'alice+reset@example.com');
      assert.equal(resetReqs[0].params.turnstile, 'mock-cf-token-1');

      const submitDisabledAfterFailure = await page.$eval(
        'button[type="submit"]',
        (btn) => btn.disabled,
      );
      assert.equal(
        submitDisabledAfterFailure,
        false,
        'failed password reset must not lock the submit button into cooldown',
      );

      // Retry immediately with fresh token #2 and succeed -> cooldown starts.
      state.resetPasswordShouldSucceed = true;
      await new Promise((r) => setTimeout(r, 100));
      await page.click('button[type="submit"]');
      await new Promise((r) => setTimeout(r, 200));

      resetReqs = requests.filter((r) => r.pathname === '/api/reset_password');
      assert.equal(resetReqs.length, 2);
      assert.equal(resetReqs[1].params.turnstile, 'mock-cf-token-2');
      const submitDisabledAfterSuccess = await page.$eval(
        'button[type="submit"]',
        (btn) => btn.disabled,
      );
      assert.equal(
        submitDisabledAfterSuccess,
        true,
        'successful password reset should start cooldown',
      );
      const resets = await page.evaluate(() => window.__turnstileEvents.resets);
      assert.equal(resets, 2);
      await page.close();
    }

    console.log('turnstile-auth browser checks passed');
  } finally {
    await browser.close();
    await previewServer.close();
  }
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
