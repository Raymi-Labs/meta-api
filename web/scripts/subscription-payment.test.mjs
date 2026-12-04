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
import { initReactI18next } from 'react-i18next';
import i18n from 'i18next';
import Card from '/src/components/topup/SubscriptionPlansCard';
import { API } from '/src/helpers/apiCore';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';
i18n
  .use(initReactI18next)
  .init({ lng: 'zh', resources: { zh: { translation: {} } } });
history.replaceState({}, '', '/console/topup');
const plan = {
  id: 1,
  title: 'Monthly',
  price_amount: 8,
  stripe_price_id: 'price',
  creem_product_id: 'product',
  max_stack_per_user: 2,
  purchase_quantity_max: 6,
};
const active = [1, 2].map((id) => ({
  subscription: {
    id,
    plan_id: 1,
    end_time: Math.floor(Date.now() / 1000) + 86400 * id,
    status: 'active',
  },
}));
window.orders = [];
API.post = async (url, body) => {
  if(url.endsWith("/cancel")) { window.cancelled = url; return {data:{success:true}}; }
  window.orders.push({ url, body });
  const target = window.valid
    ? location.origin + '/mock-checkout'
    : 'invalid:checkout';
  return {
    data: {
      message: 'success',
      url: target,
      data: url.includes('/epay/')
        ? { order: 'test' }
        : { pay_link: target, checkout_url: target },
    },
  };
};
createRoot(document.querySelector('#root')).render(
  <Card
    t={(key) => key}
    plans={[{ plan }, { plan: { ...plan, id: 2, title: 'Annual', max_purchase_per_user: 1 } }]}
    activeSubscriptions={active}
    allSubscriptions={[...active,{subscription:{id:7,plan_id:2,end_time:1,status:"expired"}}]}
    stripeRenewals={[{id:9,title:"Monthly"}]}
    enableStripeTopUp
    enableCreemTopUp
    enableOnlineTopUp
    payMethods={[{ type: 'alipay', name: 'Alipay' }]}
  />,
);
`;
test('subscription limits, renewal targets and payment navigation', () =>
  withBrowserFixture(entry, async (page) => {
    const fixtureUrl = await page.evaluate(
      () => performance.getEntriesByType('navigation')[0].name,
    );
    await page.setRequestInterception(true);
    const visits = [];
    page.on('request', (request) => {
      if (new URL(request.url()).pathname === '/mock-checkout') {
        visits.push({ method: request.method(), body: request.postData() });
        return request.respond({ status: 200, body: 'Mock checkout' });
      }
      return request.continue();
    });
    const button = (text) => clickText(page, 'button', text);
    const select = async (index, text) => {
      const selects = await page.$$('.semi-modal .semi-select');
      await selects[index].click();
      const option = await page.waitForFunction(
        (text) =>
          [...document.querySelectorAll('.semi-select-option')].find((el) =>
            el.textContent.trim().startsWith(text),
          ),
        {},
        text,
      );
      await option.evaluate((el) => el.click());
      await page.waitForFunction(
        (index, text) =>
          document
            .querySelectorAll('.semi-modal .semi-select')
            [index]?.textContent.includes(text),
        {},
        index,
        text,
      );
    };
    await page.waitForSelector('.subscription-card');
    assert.ok(
      await page.$$eval('button', (els) =>
        els.some((el) => el.disabled && el.textContent.trim() === '已达上限'),
      ),
    );
    await button('到期停止续费');
    await page.waitForFunction(
      () => window.cancelled === '/api/subscription/stripe/renewals/9/cancel',
    );
    await checkWidths(
      page,
      process.env.WAVE4_SCREENSHOTS && process.env.WAVE4_SCREENSHOTS + '/plans',
    );
    for (const [provider, label, method] of [
      ['stripe', 'Stripe · 单次支付', 'GET'],
      ['creem', 'Creem', 'GET'],
      ['epay', '支付', 'POST'],
    ]) {
      if (provider !== 'stripe') await page.goto(fixtureUrl);
      await button('立即订阅');
      await page.waitForSelector('.semi-modal .subscription-card');
      if (provider === 'stripe') {
        await checkWidths(
          page,
          process.env.WAVE4_SCREENSHOTS &&
            process.env.WAVE4_SCREENSHOTS + '/purchase',
        );
        assert.equal(
          await page.$$eval(
            '.semi-modal button',
            (els) => els.find((e) => e.textContent.includes('Stripe')).disabled,
          ),
          true,
        );
      }
      await select(1, '续费当前套餐');
      await select(2, '订阅 #2');
      if (provider === 'stripe') {
        await select(0, '2');
        assert.equal(
          await page.$$eval(
            '.semi-modal button',
            (els) => els.find((e) => e.textContent.includes('Creem')).disabled,
          ),
          true,
        );
      }
      await button(label);
      await page.waitForFunction(
        () =>
          window.orders.length === 1 &&
          document.body.innerText.includes('支付失败'),
      );
      const order = await page.evaluate(() => window.orders[0]);
      assert.equal(order.url, '/api/subscription/' + provider + '/pay');
      assert.equal(order.body.renew_target_subscription_id, 2);
      assert.equal(order.body.purchase_mode, 'renew');
      assert.equal(order.body.purchase_quantity, provider === 'stripe' ? 2 : 1);
      await page.evaluate(() => {
        window.valid = true;
      });
      await Promise.all([page.waitForNavigation(), button(label)]);
      assert.equal(new URL(page.url()).pathname, '/mock-checkout');
      assert.equal(visits.at(-1).method, method);
      if (method === 'POST') assert.equal(visits.at(-1).body, 'order=test');
    }
  }));
