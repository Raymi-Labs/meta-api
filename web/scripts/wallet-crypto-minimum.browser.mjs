import assert from 'node:assert/strict';
import test from 'node:test';
import {
  withBrowserFixture,
  clickText,
  checkWidths,
} from './console-browser-fixture.mjs';

const entry = `
import React from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import { initReactI18next } from 'react-i18next';
import i18n from 'i18next';
import zhCN from '/src/i18n/locales/zh-CN.json';
import TopUp from '/src/components/topup/index.jsx';
import { UserContext } from '/src/context/User';
import { StatusContext } from '/src/context/Status';
import { API } from '/src/helpers/apiCore';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';

localStorage.setItem('quota_per_unit', '500000');
localStorage.setItem('quota_display_type', 'USD');
localStorage.setItem('status', JSON.stringify({ price: 7.3, usd_exchange_rate: 7.3 }));

await i18n.use(initReactI18next).init({
  lng: 'zh-CN',
  resources: { 'zh-CN': zhCN },
});

window.payOrders = [];
API.get = async (url) => {
  if (url === '/api/user/self') {
    return {
      data: {
        success: true,
        data: {
          id: 1,
          role: 1,
          username: 'tester',
          quota: 1000000,
          used_quota: 500000,
          aff_quota: 0,
          aff_history_quota: 0,
          aff_count: 0,
          transferable_quota: 1000000,
        },
      },
    };
  }
  if (url === '/api/user/topup/info') {
    return {
      data: {
        success: true,
        data: {
          enable_online_topup: true,
          enable_stripe_topup: false,
          enable_creem_topup: false,
          enable_waffo_topup: false,
          min_topup: 1,
          usd_exchange_rate: 7.3,
          amount_options: [1, 2, 5, 10, 50],
          discount: {},
          pay_methods: [
            { name: '支付宝', type: 'alipay', color: '#1677ff' },
            { name: 'USDT / TRC20', type: 'usdt.trc20', color: '#26A17B' },
            {
              name: 'USDC / Base',
              type: 'usdc.base',
              color: '#2775CA',
              min_crypto_amount: '5',
              min_money: '38',
            },
          ],
          creem_products: '[]',
        },
      },
    };
  }
  if (url === '/api/subscription/plans') {
    return {
      data: {
        success: true,
        data: [
          {
            plan: {
              id: 11,
              title: '入门月卡',
              price_amount: 20,
              currency: 'CNY',
              total_amount: 5000000,
              duration_unit: 'month',
              duration_value: 1,
              purchase_quantity_max: 6,
            },
          },
        ],
      },
    };
  }
  if (url === '/api/subscription/self') {
    return {
      data: {
        success: true,
        data: {
          billing_preference: 'subscription_first',
          subscriptions: [],
          active_quantity_by_plan: {},
          all_subscriptions: [],
          stripe_renewals: [],
          stripe_configured: false,
          pending_issuances: [],
        },
      },
    };
  }
  if (url === '/api/user/aff') {
    return { data: { success: true, data: 'TEST' } };
  }
  if (url === '/api/user/auto-topup') {
    return { data: { success: false } };
  }
  return { data: { success: true, data: {} } };
};

API.post = async (url, body) => {
  if (url === '/api/user/amount') {
    return {
      data: {
        message: 'success',
        data: Number((Number(body.amount) * 7.3).toFixed(2)),
        currency: 'CNY',
        estimated: true,
      },
    };
  }
  window.payOrders.push({ url, body });
  return {
    data: {
      message: 'success',
      url: location.origin + '/mock-epay',
      data: { type: body.payment_method },
    },
  };
};

function App() {
  const [userState, setUserState] = React.useState({
    user: { id: 1, role: 1, username: 'tester', quota: 1000000 },
  });
  const userDispatch = React.useCallback((action) => {
    if (action?.type === 'login') setUserState({ user: action.payload });
  }, []);
  const statusState = React.useMemo(
    () => ({
      status: {
        price: 7.3,
        min_topup: 1,
        usd_exchange_rate: 7.3,
        enable_online_topup: true,
        server_address: location.origin,
      },
    }),
    [],
  );
  return (
    <MemoryRouter initialEntries={['/console/topup']}>
      <StatusContext.Provider value={[statusState, () => {}]}>
        <UserContext.Provider value={[userState, userDispatch]}>
          <TopUp />
        </UserContext.Provider>
      </StatusContext.Provider>
    </MemoryRouter>
  );
}

createRoot(document.querySelector('#root')).render(<App />);
`;

test('wallet keeps recharge page clean upfront and shows single-banner notice/warning with in-modal live adjust on click', () =>
  withBrowserFixture(entry, async (page) => {
    await page.waitForSelector('[data-wallet-payment-method]');

    const clickMethod = async (prefix) => {
      const btn = await page.waitForFunction(
        (prefix) =>
          Array.from(
            document.querySelectorAll('[data-wallet-payment-method]'),
          ).find((el) => el.textContent.includes(prefix)),
        {},
        prefix,
      );
      await btn.asElement().click();
    };
    const clickPreset = async (label) => {
      const btn = await page.waitForFunction(
        (label) =>
          Array.from(document.querySelectorAll('.wallet-preset')).find(
            (el) => el.querySelector('strong')?.textContent.trim() === label,
          ),
        {},
        label,
      );
      await btn.asElement().click();
    };

    // Main recharge page stays clean upfront: no method min badge, no inline crypto banner, no inline warning
    await clickMethod('USDT / TRC20');
    const mainPageState = await page.evaluate(() => ({
      hasBadge: !!document.querySelector('.wallet-method-min'),
      hasBadgeText:
        document.body.innerText.includes('≥ 5 USDT') ||
        document.body.innerText.includes('≥ 5 USDC'),
      hasInlineNotice: !!document.querySelector(
        '.wallet-recharge .wallet-crypto-notice',
      ),
      hasInlineWarning: !!document.querySelector('.wallet-warning'),
      rechargeDisabled: !!document.querySelector('.wallet-checkout button')
        ?.disabled,
    }));
    assert.deepEqual(mainPageState, {
      hasBadge: false,
      hasBadgeText: false,
      hasInlineNotice: false,
      hasInlineWarning: false,
      rechargeDisabled: false,
    });

    // 1) Soft warning: clicking 充值 opens modal with ONE merged warning banner + network reminder + in-modal live adjust
    await clickText(page, '.wallet-checkout button', '充值');
    await page.waitForSelector('.semi-modal');
    await page.waitForFunction(() =>
      document.querySelector('.semi-modal')?.innerText.includes('调整为 $5'),
    );
    const softModalState = await page.evaluate(() => {
      const modal = document.querySelector('.semi-modal');
      return {
        bannerCount: modal.querySelectorAll('.semi-banner').length,
        hasWarningText: modal.innerText.includes('最低交易金额为 5 USDT'),
        hasNetworkReminder: modal.innerText.includes(
          '请使用 TRON (TRC20) 网络支付 USDT',
        ),
        okDisabled: !!Array.from(modal.querySelectorAll('button')).find(
          (el) => el.textContent.trim() === '确定',
        )?.disabled,
      };
    });
    assert.deepEqual(softModalState, {
      bannerCount: 1,
      hasWarningText: true,
      hasNetworkReminder: true,
      okDisabled: false,
    });

    // Clicking 调整为 $5 keeps modal open, re-quotes live to ¥36.50, and transitions to single blue CryptoPaymentNotice
    await clickText(page, '.semi-modal button', '调整为 $5');
    await page.waitForFunction(() => {
      const modal = document.querySelector('.semi-modal');
      return (
        modal &&
        modal.innerText.includes('$5.00') &&
        modal.innerText.includes('¥36.50') &&
        !modal.innerText.includes('调整为 $5') &&
        modal.querySelectorAll('.semi-banner').length === 1 &&
        !!modal.querySelector('.wallet-crypto-notice')
      );
    });
    await page.evaluate(() => {
      document.querySelector('.semi-modal-close')?.click();
    });
    await page.waitForFunction(() => !document.querySelector('.semi-modal'));

    // 2) Hard block: $2 + USDC / Base (min_money: 38) keeps preset price clean & 充值 clickable; modal shows single danger banner & disables 确定
    await clickPreset('$2');
    await clickMethod('USDC / Base');
    await page.waitForFunction(() =>
      document
        .querySelector('.wallet-preset[aria-pressed="true"]')
        ?.innerText.includes('¥14.60'),
    );
    await checkWidths(page);

    await clickText(page, '.wallet-checkout button', '充值');
    await page.waitForSelector('.semi-modal');
    await page.waitForFunction(() =>
      document.querySelector('.semi-modal')?.innerText.includes('调整为 $6'),
    );
    const hardModalState = await page.evaluate(() => {
      const modal = document.querySelector('.semi-modal');
      return {
        bannerCount: modal.querySelectorAll('.semi-banner').length,
        hasDangerBanner: !!modal.querySelector('.semi-banner-danger'),
        hasMinMoney: modal.innerText.includes('最低实付 ¥38.00'),
        okDisabled: !!Array.from(modal.querySelectorAll('button')).find(
          (el) => el.textContent.trim() === '确定',
        )?.disabled,
      };
    });
    assert.deepEqual(hardModalState, {
      bannerCount: 1,
      hasDangerBanner: true,
      hasMinMoney: true,
      okDisabled: true,
    });

    // Clicking 调整为 $6 inside modal re-quotes live to ¥43.80, switches to blue CryptoPaymentNotice, and enables 确定
    await clickText(page, '.semi-modal button', '调整为 $6');
    await page.waitForFunction(() => {
      const modal = document.querySelector('.semi-modal');
      const okBtn = Array.from(modal?.querySelectorAll('button') || []).find(
        (el) => el.textContent.trim() === '确定',
      );
      return (
        modal &&
        modal.innerText.includes('$6.00') &&
        modal.innerText.includes('¥43.80') &&
        modal.innerText.includes('最低交易金额为 5 USDC') &&
        modal.querySelectorAll('.semi-banner').length === 1 &&
        !!modal.querySelector('.wallet-crypto-notice') &&
        okBtn &&
        !okBtn.disabled
      );
    });
    await page.evaluate(() => {
      document.querySelector('.semi-modal-close')?.click();
    });
    await page.waitForFunction(() => !document.querySelector('.semi-modal'));

    // 3) Subscription modal: ¥20 plan defaults to Alipay; selecting USDC / Base shows single danger banner until adjusted to 2
    await clickText(page, '.semi-tabs-tab', '订阅套餐');
    await clickText(page, 'button', '立即订阅');
    await page.waitForSelector('.semi-modal .subscription-card');
    const selects = await page.$$('.semi-modal .semi-select');
    await selects[2].click();
    const usdcOption = await page.waitForFunction(() =>
      Array.from(document.querySelectorAll('.semi-select-option')).find((el) =>
        el.textContent.includes('USDC / Base (≥ 5 USDC)'),
      ),
    );
    await usdcOption.asElement().click();
    await page.waitForFunction(() =>
      document.querySelector('.semi-modal')?.innerText.includes('¥38.00'),
    );
    const subBlockedState = await page.evaluate(() => {
      const modal = document.querySelector('.semi-modal');
      return {
        bannerCount: modal.querySelectorAll('.semi-banner').length,
        hasDangerBanner: !!modal.querySelector('.semi-banner-danger'),
        payDisabled: !!Array.from(modal.querySelectorAll('button')).find(
          (el) => el.textContent.trim() === '支付',
        )?.disabled,
      };
    });
    assert.deepEqual(subBlockedState, {
      bannerCount: 1,
      hasDangerBanner: true,
      payDisabled: true,
    });

    await clickText(page, '.semi-modal button', '调整为 2 份');
    await page.waitForFunction(() => {
      const modal = document.querySelector('.semi-modal');
      const payBtn = Array.from(modal?.querySelectorAll('button') || []).find(
        (el) => el.textContent.trim() === '支付',
      );
      return (
        modal &&
        modal.querySelectorAll('.semi-banner').length === 1 &&
        !!modal.querySelector('.wallet-crypto-notice') &&
        payBtn &&
        !payBtn.disabled
      );
    });
    await checkWidths(page);
  }));

const tokensAndGroupRatioEntry = `
import React from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import { initReactI18next } from 'react-i18next';
import i18n from 'i18next';
import zhCN from '/src/i18n/locales/zh-CN.json';
import TopUp from '/src/components/topup/index.jsx';
import { UserContext } from '/src/context/User';
import { StatusContext } from '/src/context/Status';
import { API } from '/src/helpers/apiCore';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';

const mode = new URLSearchParams(location.search).get('mode') || 'tokens';
localStorage.setItem('quota_per_unit', '500000');
localStorage.setItem('quota_display_type', mode === 'tokens' ? 'TOKENS' : 'USD');
localStorage.setItem('status', JSON.stringify({ price: 7.3, usd_exchange_rate: 7.3 }));

await i18n.use(initReactI18next).init({
  lng: 'zh-CN',
  resources: { 'zh-CN': zhCN },
});

API.get = async (url) => {
  if (url === '/api/user/self') {
    return { data: { success: true, data: { id: 1, role: 1, username: 'tester', quota: 1000000 } } };
  }
  if (url === '/api/user/topup/info') {
    if (mode === 'tokens') {
      return {
        data: {
          success: true,
          data: {
            enable_online_topup: true,
            min_topup: 1,
            effective_min_topup: 500000,
            usd_exchange_rate: 7.3,
            amount_options: [500000, 2500000],
            discount: {},
            pay_methods: [
              { name: '支付宝', type: 'alipay', color: '#1677ff' },
              {
                name: 'USDT / TRC20',
                type: 'usdt.trc20',
                color: '#26A17B',
                min_topup: '5',
                effective_min_topup: '2500000',
                min_crypto_amount: '0',
              },
            ],
            creem_products: '[]',
          },
        },
      };
    }
    return {
      data: {
        success: true,
        data: {
          enable_online_topup: true,
          min_topup: 1,
          effective_min_topup: 1,
          usd_exchange_rate: 7.3,
          amount_options: [5, 10],
          discount: {},
          pay_methods: [
            {
              name: 'USDT / TRC20',
              type: 'usdt.trc20',
              color: '#26A17B',
              min_money: '36.50',
              min_crypto_amount: '5',
            },
            { name: '支付宝', type: 'alipay', color: '#1677ff' },
          ],
          creem_products: '[]',
        },
      },
    };
  }
  if (url === '/api/subscription/plans') return { data: { success: true, data: [] } };
  if (url === '/api/subscription/self') return { data: { success: true, data: {} } };
  if (url === '/api/user/aff') return { data: { success: true, data: 'TEST' } };
  if (url === '/api/user/auto-topup') return { data: { success: false } };
  return { data: { success: true, data: {} } };
};

API.post = async (url, body) => {
  if (url === '/api/user/amount') {
    if (mode === 'tokens') {
      return {
        data: {
          message: 'success',
          data: Number(((Number(body.amount) / 500000) * 7.3).toFixed(2)),
          currency: 'CNY',
          estimated: true,
        },
      };
    }
    // Simulate TopupGroupRatio = 0.8: amount=5 -> 5 * 7.3 * 0.8 = 29.20 < 36.50
    return {
      data: {
        message: 'success',
        data: Number((Number(body.amount) * 7.3 * 0.8).toFixed(2)),
        currency: 'CNY',
        estimated: true,
      },
    };
  }
  return { data: { message: 'success', url: location.origin + '/mock', data: {} } };
};

function App() {
  const [userState] = React.useState({ user: { id: 1, role: 1, username: 'tester', quota: 1000000 } });
  const statusState = React.useMemo(
    () => ({
      status: {
        price: 7.3,
        min_topup: 1,
        usd_exchange_rate: 7.3,
        enable_online_topup: true,
        server_address: location.origin,
      },
    }),
    [],
  );
  return (
    <MemoryRouter initialEntries={['/console/topup']}>
      <StatusContext.Provider value={[statusState, () => {}]}>
        <UserContext.Provider value={[userState, () => {}]}>
          <TopUp />
        </UserContext.Provider>
      </StatusContext.Provider>
    </MemoryRouter>
  );
}

createRoot(document.querySelector('#root')).render(<App />);
`;

test('H1 TOKENS mode scales method min_topup consistently and blocks 500,000 in confirm modal until adjusted to 2,500,000', () =>
  withBrowserFixture(tokensAndGroupRatioEntry, async (page) => {
    await page.waitForSelector('[data-wallet-payment-method]');
    const usdtBtn = await page.waitForFunction(() =>
      Array.from(
        document.querySelectorAll('[data-wallet-payment-method]'),
      ).find((el) => el.textContent.includes('USDT / TRC20')),
    );
    await usdtBtn.asElement().click();
    await clickText(page, '.wallet-checkout button', '充值');
    await page.waitForSelector('.semi-modal');
    await page.waitForFunction(() =>
      document
        .querySelector('.semi-modal')
        ?.innerText.includes('最低充值额度为 2,500,000'),
    );
    const okDisabledBefore = await page.$$eval(
      '.semi-modal button',
      (els) => els.find((el) => el.textContent.trim() === '确定')?.disabled,
    );
    assert.equal(okDisabledBefore, true);

    await clickText(page, '.semi-modal button', '调整为 2,500,000');
    // H1: In-modal adjust updates live to 2,500,000 (not 1,250,000,000,000), re-quotes ¥36.50, and enables 确定
    await page.waitForFunction(() => {
      const modal = document.querySelector('.semi-modal');
      const okBtn = Array.from(modal?.querySelectorAll('button') || []).find(
        (el) => el.textContent.trim() === '确定',
      );
      return (
        modal &&
        modal.innerText.includes('2,500,000') &&
        !modal.innerText.includes('1,250,000,000,000') &&
        modal.innerText.includes('¥36.50') &&
        okBtn &&
        !okBtn.disabled
      );
    });
  }));

test('M1 auto-selected USDT switches to Alipay after 0.8 group quote arrives, while manual USDT selection adjusts in modal', () =>
  withBrowserFixture(tokensAndGroupRatioEntry, async (page) => {
    const baseUrl = page.url();
    await page.goto(baseUrl + '?mode=group_ratio');
    await page.waitForSelector('[data-wallet-payment-method]');
    // Wait for debounced 0.8 quote (29.20 < 36.50) to switch auto-selected method from USDT to Alipay
    await page.waitForFunction(() => {
      const alipay = Array.from(
        document.querySelectorAll('[data-wallet-payment-method]'),
      ).find((el) => el.textContent.includes('支付宝'));
      return alipay?.getAttribute('aria-pressed') === 'true';
    });

    // Manually clicking USDT keeps it selected; clicking 充值 opens modal with adjust to $7 (7 * 7.3 * 0.8 = 40.88 >= 36.50)
    const usdtBtn = await page.waitForFunction(() =>
      Array.from(
        document.querySelectorAll('[data-wallet-payment-method]'),
      ).find((el) => el.textContent.includes('USDT / TRC20')),
    );
    await usdtBtn.asElement().click();
    await page.waitForFunction(() => {
      const usdt = Array.from(
        document.querySelectorAll('[data-wallet-payment-method]'),
      ).find((el) => el.textContent.includes('USDT / TRC20'));
      return usdt?.getAttribute('aria-pressed') === 'true';
    });
    await clickText(page, '.wallet-checkout button', '充值');
    await page.waitForSelector('.semi-modal');
    await page.waitForFunction(() =>
      document.querySelector('.semi-modal')?.innerText.includes('调整为 $7'),
    );
    await clickText(page, '.semi-modal button', '调整为 $7');
    await page.waitForFunction(() => {
      const modal = document.querySelector('.semi-modal');
      const okBtn = Array.from(modal?.querySelectorAll('button') || []).find(
        (el) => el.textContent.trim() === '确定',
      );
      return (
        modal && modal.innerText.includes('¥40.88') && okBtn && !okBtn.disabled
      );
    });
  }));

const m3AndAdminEntry = `
import React from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import { initReactI18next } from 'react-i18next';
import i18n from 'i18next';
import zhCN from '/src/i18n/locales/zh-CN.json';
import TopUp from '/src/components/topup/index.jsx';
import SettingsPaymentGateway from '/src/pages/Setting/Payment/SettingsPaymentGateway.jsx';
import { UserContext } from '/src/context/User';
import { StatusContext } from '/src/context/Status';
import { API } from '/src/helpers/apiCore';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';

const mode = new URLSearchParams(location.search).get('mode') || 'm3';
localStorage.setItem('quota_per_unit', '500000');
localStorage.setItem('quota_display_type', 'USD');
localStorage.setItem('status', JSON.stringify({ price: 7.3, usd_exchange_rate: 7.3 }));

await i18n.use(initReactI18next).init({
  lng: 'zh-CN',
  resources: { 'zh-CN': zhCN },
});

window.optionUpdates = [];
API.put = async (url, body) => {
  window.optionUpdates.push({ url, body });
  return { data: { success: true } };
};
API.get = async (url) => {
  if (url === '/api/user/self') {
    return { data: { success: true, data: { id: 1, role: 1, username: 'tester', quota: 1000000 } } };
  }
  if (url === '/api/user/topup/info') {
    return {
      data: {
        success: true,
        data: {
          enable_online_topup: true,
          min_topup: 1,
          effective_min_topup: 1,
          usd_exchange_rate: 7.3,
          amount_options: [4, 5],
          discount: {},
          pay_methods: [
            {
              name: 'USDT / TRC20',
              type: 'usdt.trc20',
              color: '#26A17B',
              min_crypto_amount: '5',
              min_money: '30',
            },
          ],
          creem_products: '[]',
        },
      },
    };
  }
  if (url === '/api/subscription/plans') {
    return {
      data: {
        success: true,
        data: [
          {
            plan: {
              id: 21,
              title: '月卡',
              price_amount: 20,
              currency: 'CNY',
              total_amount: 5000000,
              duration_unit: 'month',
              duration_value: 1,
              max_stack_per_user: 1,
              purchase_quantity_max: 6,
            },
          },
        ],
      },
    };
  }
  if (url === '/api/subscription/self') {
    return {
      data: {
        success: true,
        data: {
          billing_preference: 'subscription_first',
          subscriptions: [
            {
              subscription: {
                id: 501,
                plan_id: 21,
                end_time: Math.floor(Date.now() / 1000) + 86400 * 10,
                status: 'active',
              },
            },
          ],
          active_quantity_by_plan: { 21: 1 },
          all_subscriptions: [
            {
              subscription: {
                id: 501,
                plan_id: 21,
                end_time: Math.floor(Date.now() / 1000) + 86400 * 10,
                status: 'active',
              },
            },
          ],
          stripe_renewals: [],
          stripe_configured: false,
          pending_issuances: [],
        },
      },
    };
  }
  if (url === '/api/user/aff') return { data: { success: true, data: 'TEST' } };
  if (url === '/api/user/auto-topup') return { data: { success: false } };
  return { data: { success: true, data: {} } };
};
API.post = async (url, body) => {
  if (url === '/api/user/amount') {
    // 4 -> 31.00 (>= min_money 30, < 5*7.3=36.50 reference)
    return {
      data: {
        message: 'success',
        data: Number(body.amount) === 4 ? 31 : Number((Number(body.amount) * 7.3).toFixed(2)),
        currency: 'CNY',
        estimated: true,
      },
    };
  }
  return { data: { message: 'success', url: location.origin + '/mock', data: {} } };
};

function App() {
  const [userState] = React.useState({ user: { id: 1, role: 1, username: 'tester', quota: 1000000 } });
  const statusState = React.useMemo(
    () => ({
      status: {
        price: 7.3,
        min_topup: 1,
        usd_exchange_rate: 7.3,
        enable_online_topup: true,
        server_address: location.origin,
      },
    }),
    [],
  );
  if (mode === 'admin') {
    const [savedMethods, setSavedMethods] = React.useState(
      JSON.stringify([{ name: '支付宝', type: 'alipay' }]),
    );
    const [reloadKey, setReloadKey] = React.useState(0);
    window.reloadAdminWithSaved = () => {
      const latest = window.optionUpdates
        .filter((item) => item.body?.key === 'PayMethods')
        .at(-1)?.body?.value;
      if (latest) setSavedMethods(latest);
      setReloadKey((k) => k + 1);
    };
    return (
      <div data-admin-reload={reloadKey}>
        <SettingsPaymentGateway
          key={reloadKey}
          options={{
            ServerAddress: 'https://example.com',
            PayAddress: 'https://epay.example.com',
            EpayId: '1001',
            Price: 7.3,
            MinTopUp: 1,
            USDExchangeRate: '7.3',
            PayMethods: savedMethods,
          }}
        />
      </div>
    );
  }
  return (
    <MemoryRouter initialEntries={['/console/topup']}>
      <StatusContext.Provider value={[statusState, () => {}]}>
        <UserContext.Provider value={[userState, () => {}]}>
          <TopUp />
        </UserContext.Provider>
      </StatusContext.Provider>
    </MemoryRouter>
  );
}

createRoot(document.querySelector('#root')).render(<App />);
`;

test('M3 suppresses reference warning when explicit min_money is met, and subscription renew mode respects quantity limits', () =>
  withBrowserFixture(m3AndAdminEntry, async (page) => {
    await page.waitForSelector('[data-wallet-payment-method]');
    await page.waitForFunction(() =>
      document.body.innerText.includes('¥31.00'),
    );
    // Hard threshold 30 is met by ¥31.00, so NO soft warning on card or confirm modal
    assert.equal(await page.$('.wallet-warning'), null);
    await clickText(page, '.wallet-checkout button', '充值');
    await page.waitForSelector('.semi-modal');
    const modalText = await page.$eval('.semi-modal', (el) => el.innerText);
    assert.equal(modalText.includes('参考约'), false);
    assert.equal(modalText.includes('最低实付 ¥30.00'), true);
    await page.evaluate(() => {
      document.querySelector('.semi-modal-close')?.click();
    });
    await page.waitForFunction(() => !document.querySelector('.semi-modal'));

    // Subscription renew mode: stack_limit=1 blocks stack, switching to renew enables adjusting quantity to 2 (¥40 >= ¥30)
    await clickText(page, '.semi-tabs-tab', '订阅套餐');
    await clickText(page, 'button', '立即订阅');
    await page.waitForSelector('.semi-modal .subscription-card');
    const selects = await page.$$('.semi-modal .semi-select');
    // Stack mode is limitBlocked, so no adjust button should bypass stack limit
    assert.equal(
      await page.$$eval('.semi-modal button', (els) =>
        els.some((el) => el.textContent.includes('调整为 2 份')),
      ),
      false,
    );
    // Switch purchase mode to renew
    await selects[1].click();
    const renewOpt = await page.waitForFunction(() =>
      Array.from(document.querySelectorAll('.semi-select-option')).find((el) =>
        el.textContent.includes('续费当前套餐'),
      ),
    );
    await renewOpt.asElement().click();
    await page.waitForFunction(() =>
      document.querySelector('.semi-modal')?.innerText.includes('调整为 2 份'),
    );
    await clickText(page, '.semi-modal button', '调整为 2 份');
    await page.waitForFunction(
      () =>
        !Array.from(document.querySelectorAll('.semi-modal button')).find(
          (el) => el.textContent.trim() === '支付',
        )?.disabled,
    );
  }));

test('M6 disables admin threshold inputs until a stablecoin switch is enabled and supports 6-decimal crypto precision', () =>
  withBrowserFixture(m3AndAdminEntry, async (page) => {
    await page.goto(page.url() + '?mode=admin');
    await page.waitForFunction(() =>
      document.body.innerText.includes(
        '请先开启至少一个 USDT / USDC 网络开关后再配置门槛',
      ),
    );
    const inputsDisabledInitially = await page.$$eval(
      'input[placeholder*="默认 5"], input[placeholder*="留空仅提示"]',
      (els) => els.length === 2 && els.every((el) => el.disabled),
    );
    assert.equal(inputsDisabledInitially, true);

    // Enable USDT / TRC20 switch -> inputs become enabled
    const trcSwitch = await page.waitForSelector(
      '[aria-label="启用 USDT / TRC20"]',
    );
    await trcSwitch.click();
    await page.waitForFunction(() => {
      const els = Array.from(
        document.querySelectorAll(
          'input[placeholder*="默认 5"], input[placeholder*="留空仅提示"]',
        ),
      );
      return els.length === 2 && els.every((el) => !el.disabled);
    });

    // Type 6-decimal crypto amount (5.123456) and verify PayMethods textarea syncs exact value
    const cryptoInput = await page.$('input[placeholder*="默认 5"]');
    await cryptoInput.click();
    await cryptoInput.type('5.123456');
    await page.waitForFunction(() => {
      const textarea = Array.from(document.querySelectorAll('textarea')).find(
        (el) => el.value.includes('usdt.trc20'),
      );
      return textarea?.value.includes('"min_crypto_amount": "5.123456"');
    });

    // Save valid 6-decimal configuration via PUT /api/option/ and verify reload echoes 5.123456 intact
    await clickText(page, 'button', '更新支付设置');
    await page.waitForFunction(() =>
      window.optionUpdates.some(
        (item) =>
          item.body?.key === 'PayMethods' &&
          item.body?.value.includes('"min_crypto_amount":"5.123456"'),
      ),
    );
    await page.evaluate(() => window.reloadAdminWithSaved());
    await page.waitForSelector('[data-admin-reload="1"]');
    await page.waitForFunction(
      () =>
        document.querySelector('input[placeholder*="默认 5"]')?.value ===
        '5.123456',
    );

    // Verify 0.000001 also syncs cleanly without scientific notation (1e-6)
    const reloadedCryptoInput = await page.$('input[placeholder*="默认 5"]');
    await reloadedCryptoInput.evaluate((el) => {
      el.focus();
      el.select();
    });
    await page.keyboard.press('Backspace');
    await reloadedCryptoInput.type('0.000001');
    await page.waitForFunction(() => {
      const textarea = Array.from(document.querySelectorAll('textarea')).find(
        (el) => el.value.includes('usdt.trc20'),
      );
      return textarea?.value.includes('"min_crypto_amount": "0.000001"');
    });

    // Leading-dot input (.5) normalizes to 0.5 on blur and syncs to JSON
    await reloadedCryptoInput.evaluate((el) => {
      el.focus();
      el.select();
    });
    await page.keyboard.press('Backspace');
    await reloadedCryptoInput.type('.5');
    await reloadedCryptoInput.evaluate((el) => el.blur());
    await page.waitForFunction(() => {
      const input = document.querySelector('input[placeholder*="默认 5"]');
      const textarea = Array.from(document.querySelectorAll('textarea')).find(
        (el) => el.value.includes('usdt.trc20'),
      );
      return (
        input?.value === '0.5' &&
        textarea?.value.includes('"min_crypto_amount": "0.5"')
      );
    });

    // Manually entering 7-decimal min_crypto_amount in JSON blocks saving with specific error
    const beforeCount = await page.evaluate(() => window.optionUpdates.length);
    const jsonTextarea = await page.waitForFunction(() =>
      Array.from(document.querySelectorAll('textarea')).find((el) =>
        el.value.includes('usdt.trc20'),
      ),
    );
    await jsonTextarea.asElement().evaluate((el) => {
      el.focus();
      el.select();
    });
    await page.keyboard.press('Backspace');
    await jsonTextarea
      .asElement()
      .type(
        '[{"name":"USDT / TRC20","type":"usdt.trc20","min_crypto_amount":"5.1234567"}]',
      );
    await clickText(page, 'button', '更新支付设置');
    await page.waitForFunction(() =>
      document.body.innerText.includes('最多 6 位小数'),
    );
    assert.equal(
      await page.evaluate(() => window.optionUpdates.length),
      beforeCount,
    );

    // M3: Loading mixed per-network thresholds (USDT=5, USDC=8) and focusing+blurring without editing must NOT overwrite USDC=8
    await jsonTextarea.asElement().evaluate((el) => {
      el.focus();
      el.select();
    });
    await page.keyboard.press('Backspace');
    await jsonTextarea
      .asElement()
      .type(
        '[{"name":"USDT / TRC20","type":"usdt.trc20","min_crypto_amount":"5"},{"name":"USDC / Base","type":"usdc.base","min_crypto_amount":"8"}]',
      );
    await page.waitForFunction(() =>
      document.body.innerText.includes('部分网络在上方 JSON 中单独设置了门槛'),
    );
    const mixedInput = await page.$('input[placeholder*="默认 5"]');
    await mixedInput.focus();
    await mixedInput.evaluate((el) => el.blur());
    const afterBlurJson = await jsonTextarea
      .asElement()
      .evaluate((el) => el.value);
    assert.equal(afterBlurJson.includes('"min_crypto_amount":"5"'), true);
    assert.equal(afterBlurJson.includes('"min_crypto_amount":"8"'), true);
  }));

const halfCentAndMixedGatewayEntry = `
import React from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import { initReactI18next } from 'react-i18next';
import i18n from 'i18next';
import zhCN from '/src/i18n/locales/zh-CN.json';
import TopUp from '/src/components/topup/index.jsx';
import { UserContext } from '/src/context/User';
import { StatusContext } from '/src/context/Status';
import { API } from '/src/helpers/apiCore';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';

const mode = new URLSearchParams(location.search).get('mode') || 'sub_halfcent';
localStorage.setItem('quota_per_unit', '500000');
localStorage.setItem('quota_display_type', mode === 'mixed_tokens' ? 'TOKENS' : 'USD');
localStorage.setItem('status', JSON.stringify({ price: 7.3, usd_exchange_rate: 7.3 }));

await i18n.use(initReactI18next).init({
  lng: 'zh-CN',
  resources: { 'zh-CN': zhCN },
});

API.get = async (url) => {
  if (url === '/api/user/self') {
    return { data: { success: true, data: { id: 1, role: 1, username: 'tester', quota: 1000000 } } };
  }
  if (url === '/api/user/topup/info') {
    if (mode === 'mixed_tokens') {
      return {
        data: {
          success: true,
          data: {
            enable_online_topup: true,
            enable_waffo_topup: true,
            min_topup: 5,
            effective_min_topup: 2500000,
            waffo_min_topup: 1,
            usd_exchange_rate: 7.3,
            amount_options: [500000, 2500000],
            discount: {},
            pay_methods: [
              { name: 'USDT / TRC20', type: 'usdt.trc20', color: '#26A17B', min_money: '36.50' },
            ],
            waffo_pay_methods: [{ name: 'Waffo Card', color: '#1677ff' }],
            creem_products: '[]',
          },
        },
      };
    }
    return {
      data: {
        success: true,
        data: {
          enable_online_topup: true,
          enable_waffo_topup: true,
          min_topup: 1,
          effective_min_topup: 1,
          waffo_min_topup: 1,
          usd_exchange_rate: 7.3,
          amount_options: [5, 10],
          discount: {},
          pay_methods: [
            { name: 'USDT / TRC20', type: 'usdt.trc20', color: '#26A17B', min_money: '32.04' },
          ],
          waffo_pay_methods: [{ name: 'Waffo Card', color: '#1677ff' }],
          creem_products: '[]',
        },
      },
    };
  }
  if (url === '/api/subscription/plans') {
    return {
      data: {
        success: true,
        data: [
          {
            plan: {
              id: 31,
              title: '半分测试卡',
              price_amount: 32.035,
              currency: 'CNY',
              total_amount: 5000000,
              duration_unit: 'month',
              duration_value: 1,
              purchase_quantity_max: 6,
            },
          },
        ],
      },
    };
  }
  if (url === '/api/subscription/self') return { data: { success: true, data: {} } };
  if (url === '/api/user/aff') return { data: { success: true, data: 'TEST' } };
  if (url === '/api/user/auto-topup') return { data: { success: false } };
  return { data: { success: true, data: {} } };
};
API.post = async (url, body) => {
  if (url === '/api/user/waffo/amount') {
    const units =
      mode === 'mixed_tokens' ? Number(body.amount) / 500000 : Number(body.amount);
    return {
      data: {
        message: 'success',
        data: Number(units.toFixed(2)),
        currency: 'USD',
        estimated: true,
      },
    };
  }
  if (url === '/api/user/amount') {
    const units =
      mode === 'mixed_tokens' ? Number(body.amount) / 500000 : Number(body.amount);
    return {
      data: {
        message: 'success',
        data: Number((units * 7.3).toFixed(2)),
        currency: 'CNY',
        unit_price: '7.3',
        estimated: true,
      },
    };
  }
  return { data: { message: 'success', url: location.origin + '/mock', data: {} } };
};

function App() {
  const [userState] = React.useState({ user: { id: 1, role: 1, username: 'tester', quota: 1000000 } });
  const statusState = React.useMemo(
    () => ({
      status: {
        price: 7.3,
        min_topup: 1,
        usd_exchange_rate: 7.3,
        enable_online_topup: true,
        server_address: location.origin,
      },
    }),
    [],
  );
  return (
    <MemoryRouter initialEntries={['/console/topup']}>
      <StatusContext.Provider value={[statusState, () => {}]}>
        <UserContext.Provider value={[userState, () => {}]}>
          <TopUp />
        </UserContext.Provider>
      </StatusContext.Provider>
    </MemoryRouter>
  );
}

createRoot(document.querySelector('#root')).render(<App />);
`;

test('H2 half-cent subscription price 32.035 renders 32.04 on both plan card and modal, passes min_money 32.04, and M3 excludes Waffo', () =>
  withBrowserFixture(halfCentAndMixedGatewayEntry, async (page) => {
    await page.waitForSelector('.semi-tabs-tab');
    await clickText(page, '.semi-tabs-tab', '订阅套餐');
    await page.waitForFunction(() =>
      Array.from(
        document.querySelectorAll('.subscription-plans .subscription-card'),
      ).some(
        (el) =>
          el.innerText.includes('半分测试卡') && el.innerText.includes('32.04'),
      ),
    );
    await clickText(page, 'button', '立即订阅');
    await page.waitForSelector('.semi-modal .subscription-card');
    // 32.035 rounds to 32.04 -> meets min_money 32.04 -> pay button enabled, and Waffo is excluded
    const modalText = await page.$eval('.semi-modal', (el) => el.innerText);
    assert.equal(modalText.includes('32.04'), true);
    assert.equal(modalText.includes('Waffo'), false);
    const payDisabled = await page.$$eval(
      '.semi-modal button',
      (els) => els.find((el) => el.textContent.trim() === '支付')?.disabled,
    );
    assert.equal(payDisabled, false);
  }));

test('H1 & M4 mixed Epay + Waffo in TOKENS mode auto-switches to Waffo at 500,000 ($1.00) while blocking non-multiple 750,000', () =>
  withBrowserFixture(halfCentAndMixedGatewayEntry, async (page) => {
    await page.goto(page.url() + '?mode=mixed_tokens');
    await page.waitForSelector('[data-wallet-payment-method]');
    // Initial preset is 2,500,000 with Epay USDT / TRC20 selected
    await page.waitForFunction(() =>
      Array.from(
        document.querySelectorAll('[data-wallet-payment-method]'),
      ).some(
        (el) =>
          el.textContent.includes('USDT / TRC20') &&
          el.getAttribute('aria-pressed') === 'true',
      ),
    );
    // Clicking 500,000 preset (1 unit, below Epay 2,500,000) auto-switches from Epay to Waffo and shows $1.00 quote
    const preset500k = await page.waitForFunction(() =>
      Array.from(document.querySelectorAll('.wallet-preset')).find(
        (el) => el.querySelector('strong')?.textContent.trim() === '500,000',
      ),
    );
    await preset500k.asElement().click();
    await page.waitForFunction(() =>
      Array.from(
        document.querySelectorAll('[data-wallet-payment-method]'),
      ).some(
        (el) =>
          el.textContent.includes('Waffo Card') &&
          el.getAttribute('aria-pressed') === 'true',
      ),
    );
    await page.waitForFunction(() => {
      const checkout = document.querySelector('.wallet-checkout');
      return (
        checkout?.innerText.includes('$1.00') &&
        !document.querySelector('.wallet-warning') &&
        !checkout?.querySelector('button')?.disabled
      );
    });

    // Entering non-multiple 750,000 in custom input and clicking 充值 opens modal with integer multiple block + in-modal adjust to 1,000,000
    const customBtn = await page.waitForSelector('.wallet-custom');
    await customBtn.click();
    const customInput = await page.waitForSelector('.wallet-custom input');
    await customInput.evaluate((el) => {
      el.focus();
      el.select();
    });
    await page.keyboard.press('Backspace');
    await customInput.type('750000');
    await clickText(page, '.wallet-checkout button', '充值');
    await page.waitForSelector('.semi-modal');
    await page.waitForFunction(() =>
      document
        .querySelector('.semi-modal')
        ?.innerText.includes('500,000 的整数倍'),
    );
    const blockedNonMultiple = await page.$$eval(
      '.semi-modal button',
      (els) => els.find((el) => el.textContent.trim() === '确定')?.disabled,
    );
    assert.equal(blockedNonMultiple, true);
    await clickText(page, '.semi-modal button', '调整为 1,000,000');
    await page.waitForFunction(() => {
      const modal = document.querySelector('.semi-modal');
      const okBtn = Array.from(modal?.querySelectorAll('button') || []).find(
        (el) => el.textContent.trim() === '确定',
      );
      return (
        modal &&
        modal.innerText.includes('1,000,000') &&
        modal.innerText.includes('$2.00') &&
        okBtn &&
        !okBtn.disabled
      );
    });
  }));
