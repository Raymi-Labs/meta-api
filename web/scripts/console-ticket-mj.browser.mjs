import test from 'node:test';
import assert from 'node:assert/strict';
import {
  withBrowserFixture,
  clickText,
  checkWidths,
} from './console-browser-fixture.mjs';
const entry = `
import React from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router-dom';
import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';
import Admin from '/src/pages/Ticket/TicketAdmin';
import Appeal from '/src/pages/Ticket/Appeal';
import Mj from '/src/pages/Midjourney';
import { API } from '/src/helpers/apiCore';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';
i18n
  .use(initReactI18next)
  .init({ lng: 'zh', resources: { zh: { translation: {} } } });
localStorage.setItem('user', JSON.stringify({ id: 1, role: 100 }));
const item = {
  subject: 'Example ticket',
  id: 1,
  user_id: 2,
  status: 'closed',
  category: 'appeal',
  created_at: 420,
};
window.calls = [];
API.get = async (url) => {
  window.calls.push(url);
  let data;
  if (url.endsWith('/session'))
    data = { user_id: 1, expires_at: Date.now() / 1000 + 900 };
  else if (url.endsWith('/attachments')) data = [];
  else if (url.endsWith('/1') && window.holdDetail) {
    window.holdDetail = false;
    await new Promise((resolve) => (window.releaseDetail = resolve));
    return { data: { success: false, message: 'stale detail' } };
  } else if (url.endsWith('/1'))
    data = {
      ticket: { ...item, status: 'open' },
      logs: [{ id: 1, request_id: 'req' }],
      messages: [],
    };
  else if (url.startsWith('/api/mj/')) {
    const id = new URL(url, location.href).searchParams.get('mj_id');
    if (id === 'error') throw Error('fixture lookup failed');
    if (id) {
      await new Promise((resolve) => (window.releaseLogs = resolve));
      data = { items: [{ id: 1, mj_id: 'stale-result' }], total: 500, page: 5 };
    } else data = { items: [], total: 0, page: 1 };
  } else data = { tickets: [item], total: 1 };
  return { data: { success: true, data } };
};
const root = createRoot(document.querySelector('#root'));
window.visit = (path) => {
  history.replaceState({}, '', path);
  const Component =
    path === '/appeal' ? Appeal : path === '/console/midjourney' ? Mj : Admin;
  root.render(
    <BrowserRouter key={path}>
      <Component />
    </BrowserRouter>,
  );
};
window.visit('/console/ticket-admin');
`;
test('ticket and drawing log workflows', () =>
  withBrowserFixture(entry, async (page) => {
    const widths = (name) =>
      checkWidths(
        page,
        process.env.WAVE4_SCREENSHOTS &&
          process.env.WAVE4_SCREENSHOTS + '/' + name,
      );
    async function reopenDuringLoad() {
      await page.evaluate(() => {
        window.holdDetail = true;
      });
      await clickText(page, 'span', 'Example ticket');
      await page.waitForFunction(() => !!window.releaseDetail);
      await page.click('.semi-modal-close');
      await page.waitForSelector('.semi-modal', { hidden: true });
      await clickText(page, 'span', 'Example ticket');
      await page.waitForSelector('.semi-modal input[type=file]');
      await page.evaluate(() => {
        window.releaseDetail();
        delete window.releaseDetail;
      });
      await page.evaluate(
        () => new Promise((resolve) => requestAnimationFrame(resolve)),
      );
      assert.ok(await page.$('.semi-modal input[type=file]'));
      assert.ok(
        !(await page.evaluate(() => document.body.innerText)).includes(
          'stale detail',
        ),
      );
    }
    await page.waitForSelector('.ticket-toolbar .semi-select');
    await widths('queue');
    await reopenDuringLoad();
    await page.waitForSelector('.semi-collapse-header');
    await page.click('.semi-collapse-header');
    await widths('ticket');
    await page.evaluate(() => window.visit('/appeal'));
    await page.waitForSelector('.usage-brand');
    assert.equal(await page.$('input'), null);
    await widths('appeal');
    await clickText(page, 'button', '创建申诉工单');
    await page.waitForSelector('#subject');
    await widths('appeal-create');
    await page.click('.semi-modal-close');
    await page.waitForSelector('#subject', { hidden: true });
    await reopenDuringLoad();
    await page.waitForSelector('.semi-modal input[type=file]');
    await widths('appeal-detail');
    await page.evaluate(() => window.visit('/console/midjourney'));
    await page.waitForSelector('.mj-logs-page .semi-banner');
    await widths('midjourney');
    await page.type('#mj_id', 'a&b=c');
    await clickText(page, 'button', '查询');
    await page.waitForFunction(() => !!window.releaseLogs);
    await clickText(page, 'button', '重置');
    await page.waitForFunction(
      () =>
        new URL(window.calls.at(-1), location.href).searchParams.get(
          'mj_id',
        ) === '',
    );
    const calls = await page.evaluate(() =>
      window.calls.filter((url) => url.startsWith('/api/mj/')),
    );
    assert.equal(
      new URL(calls.at(-2), 'http://fixture').searchParams.get('mj_id'),
      'a&b=c',
    );
    assert.equal(
      new URL(calls.at(-1), 'http://fixture').searchParams.get('p'),
      '1',
    );
    await page.evaluate(() => window.releaseLogs());
    assert.equal(await page.$eval('#mj_id', (el) => el.value), '');
    await page.waitForFunction(
      () => document.querySelector('#mj_id')?.value === '',
    );
    assert.ok(
      !(await page.evaluate(() => document.body.innerText)).includes(
        'stale-result',
      ),
    );
    await page.type('#mj_id', 'error');
    await clickText(page, 'button', '查询');
    await page.waitForFunction(() =>
      document.body.innerText.includes('fixture lookup failed'),
    );
    await clickText(page, 'button', '重置');
    await page.waitForFunction(
      () => document.querySelector('#mj_id')?.value === '',
    );
    console.log('Ticket and Midjourney responsive browser checks passed');
  }));
