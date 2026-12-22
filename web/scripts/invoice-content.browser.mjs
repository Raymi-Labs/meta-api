import assert from 'node:assert/strict';
import { mkdir, mkdtemp, writeFile, rm } from 'node:fs/promises';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createServer, loadConfigFromFile } from 'vite';
import puppeteer from 'puppeteer-core';

// Real application components with synthetic API data; zero financial or ticket DB writes.
const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const fixtureDir = await mkdtemp(join(root, '.invoice-content-fixture-'));
const screenshotDir = process.env.INVOICE_CONTENT_SCREENSHOT_DIR || '';
if (screenshotDir) {
  await mkdir(screenshotDir, { recursive: true });
}

let server;
let browser;
const pageErrors = [];
const consoleErrors = [];

try {
  await writeFile(
    join(fixtureDir, 'index.html'),
    '<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"></head><body><div id="root"></div><script type="module" src="./fixture.jsx"></script></body></html>',
  );

  await writeFile(
    join(fixtureDir, 'fixture.jsx'),
    `
import React, { useContext } from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import TopupHistoryModal from '../src/components/topup/modals/TopupHistoryModal.jsx';
import SettingsCreditLimit from '../src/pages/Setting/Operation/SettingsCreditLimit.jsx';
import PageLayout from '../src/components/layout/PageLayout.jsx';
import PublicHomeShell from '../src/components/layout/PublicHomeShell.jsx';
import { UserContext, UserProvider } from '../src/context/User/index.jsx';
import { StatusContext, StatusProvider } from '../src/context/Status/index.jsx';
import { ThemeProvider } from '../src/context/Theme/index.jsx';
import { API } from '../src/helpers/apiCore.js';
import i18n from '../src/i18n/i18n.js';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '../src/index.css';

const params = new URLSearchParams(location.search);
const view = params.get('view') || 'apply';
const bootDeferStatus = params.get('deferStatus') === '1';
const role = Number(params.get('role') || (view === 'review' ? 100 : 1));
const user = {
  id: role >= 10 ? 1 : 7,
  role,
  username: role >= 10 ? 'finance-admin' : 'enterprise-buyer',
  quota: 25000000,
};

window.__calls = [];
window.__copiedTexts = [];
Object.defineProperty(navigator, 'clipboard', {
  configurable: true,
  value: {
    writeText: async (text) => {
      window.__copiedTexts.push(String(text));
    },
  },
});
const origExecCommand = document.execCommand?.bind(document);
document.execCommand = (cmd, ...rest) => {
  if (cmd === 'copy') {
    const active = document.activeElement;
    const text =
      active && (active.tagName === 'TEXTAREA' || active.tagName === 'INPUT')
        ? active.value
        : String(window.getSelection?.() || '');
    window.__copiedTexts.push(String(text));
    return true;
  }
  return origExecCommand ? origExecCommand(cmd, ...rest) : false;
};

window.__statusOptions = [
  '*生产生活服务*技术服务费',
  '*生产生活服务*信息技术服务费',
  '*生产生活服务*软件服务费',
  '*研发和技术服务*算力技术服务费',
];
// Status modes: 'immediate' | 'defer' | 'fail'
window.__statusMode = bootDeferStatus ? 'defer' : 'immediate';
window.__statusFeeRate = 0;
window.__pendingStatusQueue = [];
window.__resolveStatusAt = (
  index = 0,
  overrideOptions = null,
  shouldFail = false,
  extraStatusFields = {},
) => {
  if (index < 0 || index >= window.__pendingStatusQueue.length) return false;
  const [target] = window.__pendingStatusQueue.splice(index, 1);
  if (!target) return false;
  if (shouldFail) {
    target.reject(new Error('Network Error: /api/status unavailable'));
    return true;
  }
  const opts = overrideOptions || [...window.__statusOptions];
  target.resolve({
    data: {
      success: true,
      data: {
        _qn: 'new-api',
        system_name: 'Meta API',
        setup: true,
        quota_per_unit: 500000,
        price: 1,
        invoice_service_fee_rate: window.__statusFeeRate || 0,
        invoice_content_options: opts,
        ...extraStatusFields,
      },
    },
  });
  return true;
};
window.__resolveNextStatus = (
  overrideOptions = null,
  shouldFail = false,
  extraStatusFields = {},
) => window.__resolveStatusAt(0, overrideOptions, shouldFail, extraStatusFields);

// Ticket modes: 'limit' | 'hourly_429' | 'ok'
window.__ticketMode = 'limit';
window.__nextTicketId = 88;
window.__invoicePostFailOnce = false;
window.__deferOptionPutKeys = [];
window.__failOptionPutKeys = [];
window.__pendingOptionPutQueue = [];

const eligibleOrders = [
  {
    id: 101,
    order_type: 'topup',
    record_type: 'topup',
    trade_no: 'ORD-20261217-101',
    money: 128,
    amount: 64000000,
    status: 'success',
    payment_method: 'alipay',
    complete_time: 1797400000,
  },
  {
    id: 102,
    order_type: 'subscription',
    record_type: 'subscription',
    trade_no: 'SUB-20261217-102',
    product_name: 'Pro 年度算力套餐',
    money: 299,
    amount: 0,
    status: 'success',
    payment_method: 'stripe',
    actual_payment_method: 'card',
    complete_time: 1797403600,
  },
];

const invoiceRecords = [
  {
    id: 501,
    user_id: 7,
    username: 'enterprise-buyer',
    display_name: '曜算企业客户A',
    source_type: 'system_order',
    invoice_type: 'special',
    invoice_content:
      '*研发和技术服务*人工智能大模型推理算力与分布式技术服务费',
    title_type: 'company',
    title: '上海智算未来人工智能科技研发有限公司',
    tax_number: '91310115MA1K999988',
    registered_address: '上海市浦东新区张江高科技园区科苑路 88 号',
    registered_phone: '021-50808888',
    bank_name: '招商银行上海张江支行',
    bank_account: '121908888810901',
    email: 'finance@zhisuan.example.invalid',
    phone: '13800138000',
    remark: '客户财务要求附采购合同编号 HT-2026-089',
    admin_remark: '已核验打款水单与一般纳税人资质，请按研发技术服务开具',
    status: 'pending',
    need_detail_bill: true,
    need_service_confirmation: true,
    total_money: 427,
    total_quota: 64000000,
    created_at: 1797410000,
    items: [
      {
        id: 5011,
        order_id: 101,
        order_type: 'topup',
        trade_no: 'ORD-20261217-101',
        payment_method: 'alipay',
        money: 128,
        amount: 64000000,
        complete_time: 1797400000,
      },
      {
        id: 5012,
        order_id: 102,
        order_type: 'subscription',
        trade_no: 'SUB-20261217-102',
        product_name: 'Pro 年度算力套餐',
        payment_method: 'stripe',
        actual_payment_method: 'card',
        money: 299,
        amount: 0,
        complete_time: 1797403600,
      },
    ],
    product_items: [
      {
        id: 9001,
        product_name: 'AI API 调用服务',
        specification: '企业算力包',
        quantity: 1,
        unit: '项',
        unit_price: 427,
        money: 427,
        quota: 64000000,
      },
    ],
  },
  {
    id: 502,
    user_id: 8,
    username: 'legacy-customer',
    display_name: '历史存量客户',
    source_type: 'system_order',
    invoice_type: 'normal',
    invoice_content: '',
    title_type: 'company',
    title: '杭州旧版存量科技有限公司',
    tax_number: '91330106MA27888877',
    email: 'ap@legacy.example.invalid',
    remark: '历史申请未采集开票类目字段',
    admin_remark: '',
    status: 'invoiced',
    invoice_file_name: 'invoice-502.pdf',
    invoice_send_status: 'sent',
    invoice_sent_to: 'ap@legacy.example.invalid',
    reviewed_at: 1797300000,
    need_detail_bill: true,
    need_service_confirmation: false,
    total_money: 88,
    total_quota: 44000000,
    created_at: 1797290000,
    items: [
      {
        id: 5021,
        order_id: 99,
        order_type: 'topup',
        trade_no: 'ORD-LEGACY-099',
        payment_method: 'wxpay',
        money: 88,
        amount: 44000000,
        complete_time: 1797280000,
      },
    ],
    product_items: [],
  },
];

let savedSettingsOptions = {
  QuotaForNewUser: '0',
  PreConsumedQuota: '500',
  QuotaForInviter: '2000',
  QuotaForInvitee: '1000',
  InviterCommissionEnabled: false,
  InviterRechargeCommissionRate: '0.1',
  InviterRechargeSecondLevelCommissionRate: '0.05',
  InviterCommissionDailyCap: '0',
  InvoiceServiceFeeRate: '0.01',
  InvoiceContentOptions: [
    '*生产生活服务*技术服务费',
    '*生产生活服务*信息技术服务费',
    '*生产生活服务*软件服务费',
  ].join('\\n'),
  'quota_setting.enable_free_model_pre_consume': true,
};

API.get = async (url, options = {}) => {
  window.__calls.push({
    method: 'GET',
    url,
    options: {
      disableDuplicate: Boolean(options.disableDuplicate),
      skipGlobalLoading: Boolean(options.skipGlobalLoading),
      skipErrorHandler: Boolean(options.skipErrorHandler),
    },
  });
  if (url === '/api/status') {
    if (window.__statusMode === 'fail') {
      throw new Error('GET /api/status failed');
    }
    if (window.__statusMode === 'defer') {
      return new Promise((resolve, reject) => {
        // Keep the mock pending even after abort to exercise clients that ignore the signal.
        window.__pendingStatusQueue.push({ resolve, reject, signal: options.signal });
      });
    }
    return {
      data: {
        success: true,
        data: {
          _qn: 'new-api',
          system_name: 'Meta API',
          setup: true,
          quota_per_unit: 500000,
          price: 1,
          invoice_service_fee_rate: window.__statusFeeRate || 0,
          invoice_content_options: [...window.__statusOptions],
        },
      },
    };
  }
  if (url === '/api/user/self') {
    return {
      data: {
        success: true,
        data: { ...user },
      },
    };
  }
  if (url === '/api/notice') {
    return {
      data: {
        success: true,
        data: '',
      },
    };
  }
  if (url.includes('/eligible-orders')) {
    return {
      data: {
        success: true,
        data: { items: eligibleOrders, total: eligibleOrders.length },
      },
    };
  }
  const detailMatch = url.match(/\\/invoices(?:\\/self)?\\/(\\d+)$/);
  if (detailMatch) {
    const id = Number(detailMatch[1]);
    const found = invoiceRecords.find((item) => item.id === id) || invoiceRecords[0];
    return { data: { success: true, data: { ...found } } };
  }
  if (url.includes('/invoices')) {
    return {
      data: {
        success: true,
        data: { items: invoiceRecords, total: invoiceRecords.length },
      },
    };
  }
  return { data: { success: true, data: { items: [], total: 0 } } };
};

API.post = async (url, body, options = {}) => {
  window.__calls.push({
    method: 'POST',
    url,
    body,
    options: {
      skipGlobalLoading: Boolean(options.skipGlobalLoading),
      skipErrorHandler: Boolean(options.skipErrorHandler),
    },
  });
  if (url === '/api/ticket') {
    if (window.__ticketMode === 'limit') {
      return {
        data: {
          success: false,
          message: '您有过多未关闭的工单，请先关闭一些后再创建',
        },
      };
    }
    if (window.__ticketMode === 'hourly_429') {
      const rateErr = new Error('Request failed with status code 429');
      rateErr.config = options;
      rateErr.response = {
        status: 429,
        data: {
          success: false,
          message: '每小时最多创建 3 个工单，请稍后再试',
        },
      };
      throw rateErr;
    }
    return {
      data: {
        success: true,
        message: '工单创建成功',
        data: { id: window.__nextTicketId++ },
      },
    };
  }
  if (url === '/api/user/invoices') {
    if (window.__invoicePostFailOnce) {
      window.__invoicePostFailOnce = false;
      return {
        data: {
          success: false,
          message: '所选开票类目无效或已停用，请刷新后重新选择',
        },
      };
    }
    const created = {
      id: 601,
      user_id: user.id,
      username: user.username,
      status: 'pending',
      source_type:
        Array.isArray(body.manual_transactions) &&
        body.manual_transactions.length > 0
          ? 'manual_transfer'
          : 'system_order',
      ...body,
      total_money:
        Array.isArray(body.manual_transactions) &&
        body.manual_transactions.length > 0
          ? body.manual_transactions.reduce((s, x) => s + Number(x.money || 0), 0)
          : 128,
      created_at: 1797420000,
      items: [],
      product_items: [],
    };
    return { data: { success: true, data: created } };
  }
  return { data: { success: true, data: {} } };
};

API.put = async (url, body) => {
  window.__calls.push({ method: 'PUT', url, body });
  if (
    url === '/api/option/' &&
    Array.isArray(window.__deferOptionPutKeys) &&
    window.__deferOptionPutKeys.includes(body?.key)
  ) {
    return new Promise((resolve, reject) => {
      window.__pendingOptionPutQueue.push({ key: body.key, resolve, reject });
    });
  }
  if (
    url === '/api/option/' &&
    Array.isArray(window.__failOptionPutKeys) &&
    window.__failOptionPutKeys.includes(body?.key)
  ) {
    return {
      data: {
        success: false,
        message: '新用户初始额度保存失败',
      },
    };
  }
  if (url === '/api/option/' && body?.key === 'InvoiceContentOptions') {
    savedSettingsOptions = {
      ...savedSettingsOptions,
      InvoiceContentOptions: body.value,
    };
    window.__statusOptions = body.value.split('\\n').filter(Boolean);
  } else if (url === '/api/option/' && body?.key) {
    savedSettingsOptions = {
      ...savedSettingsOptions,
      [body.key]: body.value,
    };
  }
  return { data: { success: true, message: '' } };
};

await i18n.changeLanguage('zh-CN');

function StatusContextProbe() {
  const ctx = useContext(StatusContext);
  const statusState = Array.isArray(ctx) ? ctx[0] : ctx?.state;
  React.useEffect(() => {
    window.__statusContextSnapshot = statusState?.status || null;
  }, [statusState?.status]);
  return null;
}

function SettingsFixture() {
  const [opts, setOpts] = React.useState(savedSettingsOptions);
  return (
    <StatusProvider>
      <StatusContextProbe />
      <div style={{ maxWidth: 1200, margin: '0 auto', padding: 16 }}>
        <SettingsCreditLimit
          options={opts}
          refresh={() => setOpts({ ...savedSettingsOptions })}
        />
      </div>
    </StatusProvider>
  );
}

createRoot(document.getElementById('root')).render(
  view === 'settings' ? (
    <SettingsFixture />
  ) : view === 'layout-race' ? (
    <StatusProvider>
      <StatusContextProbe />
      <UserProvider>
        <MemoryRouter initialEntries={['/__layout_race__']}>
          <ThemeProvider>
            <PageLayout />
            <TopupHistoryModal
              visible={true}
              initialTab="invoices"
              onCancel={() => {}}
              t={(key, options) => i18n.t(key, options)}
            />
          </ThemeProvider>
        </MemoryRouter>
      </UserProvider>
    </StatusProvider>
  ) : view === 'public-shell-race' ? (
    <StatusProvider>
      <StatusContextProbe />
      <UserProvider>
        <MemoryRouter initialEntries={['/legal/terms']}>
          <ThemeProvider>
            <PublicHomeShell />
          </ThemeProvider>
        </MemoryRouter>
      </UserProvider>
    </StatusProvider>
  ) : (
    <StatusProvider>
      <StatusContextProbe />
      <UserContext.Provider value={[{ user }, () => {}]}>
        <TopupHistoryModal
          visible={true}
          initialTab="invoices"
          onCancel={() => {}}
          t={(key, options) => i18n.t(key, options)}
        />
      </UserContext.Provider>
    </StatusProvider>
  ),
);
`,
  );

  const loaded = await loadConfigFromFile(
    { command: 'serve', mode: 'test' },
    join(root, 'vite.config.js'),
  );
  server = await createServer({
    ...loaded.config,
    configFile: false,
    root,
    plugins: loaded.config.plugins
      .flat()
      .filter((p) => p.name !== '@code-inspector/vite'),
    server: { host: '127.0.0.1', port: 0, strictPort: false },
    logLevel: 'error',
  });
  await server.listen();
  const base = `http://127.0.0.1:${server.httpServer.address().port}`;

  browser = await puppeteer.launch({
    executablePath:
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    headless: true,
  });

  const closeAllToasts = async (page) => {
    await page.evaluate(() => {
      document
        .querySelectorAll(
          '.semi-toast-close-button button, .semi-toast-close-button',
        )
        .forEach((btn) => btn.click());
    });
  };

  const saveShot = async (page, filename, focusSelector = '') => {
    if (!screenshotDir || !filename) return;
    await page.evaluate((sel) => {
      document
        .querySelectorAll(
          '.semi-toast-close-button button, .semi-toast-close-button',
        )
        .forEach((btn) => btn.click());
      if (sel) {
        const target = document.querySelector(sel);
        target?.scrollIntoView({ block: 'center', behavior: 'instant' });
      }
    }, focusSelector);
    await new Promise((r) => setTimeout(r, 150));
    await page.screenshot({
      path: join(screenshotDir, filename),
      fullPage: false,
    });
  };

  const assertNoHorizontalOverflow = async (page, label) => {
    const metrics = await page.evaluate(() => {
      const docOverflow =
        document.documentElement.scrollWidth - window.innerWidth;
      const modals = [...document.querySelectorAll('.semi-modal-content')].map(
        (el) => {
          const rect = el.getBoundingClientRect();
          return {
            left: rect.left,
            right: rect.right,
            width: rect.width,
            viewport: window.innerWidth,
          };
        },
      );
      return { docOverflow, modals, viewport: window.innerWidth };
    });
    assert.ok(
      metrics.docOverflow <= 1,
      `${label}: unexpected document horizontal overflow (${metrics.docOverflow}px at viewport ${metrics.viewport}px)`,
    );
    for (const modal of metrics.modals) {
      assert.ok(
        modal.left >= -1 && modal.right <= modal.viewport + 1,
        `${label}: modal exceeds viewport bounds (${JSON.stringify(modal)})`,
      );
    }
  };

  const openFixturePage = async ({
    view,
    role,
    viewport,
    extraQuery = '',
    initialStatusOptions = null,
  }) => {
    const page = await browser.newPage();
    page.setDefaultTimeout(30000);
    await page.setViewport(viewport);
    page.on('pageerror', (err) =>
      pageErrors.push(`${view}@${viewport.width}: ${err.message}`),
    );
    page.on('console', (msg) => {
      if (msg.type() === 'error') {
        consoleErrors.push(msg.text());
      }
    });
    await page.evaluateOnNewDocument(
      (roleValue, statusOptionsOverride) => {
        const uid = roleValue >= 10 ? 1 : 7;
        localStorage.setItem(
          'user',
          JSON.stringify({
            id: uid,
            role: roleValue,
            username: roleValue >= 10 ? 'finance-admin' : 'enterprise-buyer',
            quota: 25000000,
          }),
        );
        localStorage.setItem(
          `newapi:user-onboarding:regular:v1:user:${uid}`,
          'done',
        );
        localStorage.setItem(
          'status',
          JSON.stringify({
            _qn: 'new-api',
            system_name: 'Meta API',
            setup: true,
            quota_per_unit: 500000,
            price: 1,
            invoice_service_fee_rate: 0,
            invoice_content_options: statusOptionsOverride || [
              '*生产生活服务*技术服务费',
              '*生产生活服务*信息技术服务费',
              '*生产生活服务*软件服务费',
            ],
          }),
        );
        localStorage.setItem('site-language', 'zh-CN');
        localStorage.setItem('quota_per_unit', '500000');
      },
      role,
      initialStatusOptions,
    );
    await page.setRequestInterception(true);
    page.on('request', (req) =>
      new URL(req.url()).origin === base || req.url().startsWith('data:')
        ? req.continue()
        : req.abort(),
    );
    await page.goto(
      `${base}/${basename(fixtureDir)}/index.html?view=${encodeURIComponent(view)}&role=${role}${extraQuery}`,
      {
        waitUntil: extraQuery.includes('deferStatus=1')
          ? 'domcontentloaded'
          : 'networkidle0',
      },
    );
    return page;
  };

  const clickButton = async (page, text, scopeSelector = 'body') => {
    await page.waitForFunction(
      (txt, scope) => {
        const container = document.querySelector(scope) || document.body;
        return [...container.querySelectorAll('button')].some(
          (btn) => btn.textContent.trim() === txt && !btn.disabled,
        );
      },
      {},
      text,
      scopeSelector,
    );
    await page.evaluate(
      (txt, scope) => {
        const container = document.querySelector(scope) || document.body;
        [...container.querySelectorAll('button')]
          .filter((btn) => btn.textContent.trim() === txt && !btn.disabled)
          .at(-1)
          .click();
      },
      text,
      scopeSelector,
    );
  };

  const setInputValue = async (page, selector, value) => {
    await page.waitForSelector(selector);
    await page.$eval(
      selector,
      (el, val) => {
        const proto =
          el.tagName === 'TEXTAREA'
            ? HTMLTextAreaElement.prototype
            : HTMLInputElement.prototype;
        Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, val);
        el.dispatchEvent(new Event('input', { bubbles: true }));
        el.dispatchEvent(new Event('change', { bubbles: true }));
      },
      value,
    );
  };

  // Uses Blink's native editing engine (execCommand insertText), which respects native HTML maxlength!
  const realPasteOrTypeText = async (page, selector, text) => {
    await page.waitForSelector(selector);
    await page.evaluate((sel) => {
      const el = document.querySelector(sel);
      el.focus();
      el.setSelectionRange(0, el.value.length);
    }, selector);
    await page.keyboard.press('Backspace');
    await page.evaluate((txt) => {
      document.execCommand('insertText', false, txt);
    }, text);
  };

  const selectDropdownOption = async (
    page,
    selectSelector,
    targetText,
    exact = true,
  ) => {
    await page.waitForSelector(selectSelector);
    await page.waitForFunction(
      (sel) => {
        const trigger = document.querySelector(sel);
        if (!trigger) return false;
        if (trigger.getAttribute('aria-expanded') !== 'true') {
          trigger.click();
        }
        return trigger.getAttribute('aria-expanded') === 'true';
      },
      {},
      selectSelector,
    );
    await page.waitForFunction(
      (sel, txt, isExact) => {
        const trigger = document.querySelector(sel);
        const listId = trigger?.getAttribute('aria-controls');
        const container = listId ? document.getElementById(listId) : null;
        if (!container) return false;
        return [...container.querySelectorAll('[role="option"]')].some((o) =>
          isExact ? o.textContent.trim() === txt : o.textContent.includes(txt),
        );
      },
      {},
      selectSelector,
      targetText,
      exact,
    );
    await page.evaluate(
      (sel, txt, isExact) => {
        const trigger = document.querySelector(sel);
        const listId = trigger?.getAttribute('aria-controls');
        const container = listId ? document.getElementById(listId) : document;
        const found = [...container.querySelectorAll('[role="option"]')].find(
          (o) =>
            isExact
              ? o.textContent.trim() === txt
              : o.textContent.includes(txt),
        );
        found?.click();
      },
      selectSelector,
      targetText,
      exact,
    );
    await page.waitForFunction(
      (sel, txt, isExact) => {
        const current = document.querySelector(sel)?.textContent?.trim() || '';
        return isExact ? current === txt : current.includes(txt);
      },
      {},
      selectSelector,
      targetText,
      exact,
    );
  };

  const VIEWPORTS = [
    { name: 'desktop-1440', width: 1440, height: 900, mobile: false },
    { name: 'mobile-390', width: 390, height: 844, mobile: true },
  ];

  // =========================================================================
  // SCENARIO 1 & SCENARIO 2: Apply Modal + Dynamic /api/status + Ticket Modal
  // =========================================================================
  for (const vp of VIEWPORTS) {
    const page = await openFixturePage({
      view: 'apply',
      role: 1,
      viewport: { width: vp.width, height: vp.height },
    });

    await clickButton(page, '申请发票');
    await page.waitForSelector('[data-testid="invoice-content-select"]');
    await page.waitForSelector('.wallet-bill-apply table tbody tr');

    // 1a. Verify default selected option is '*生产生活服务*技术服务费'
    const defaultSelected = await page.$eval(
      '[data-testid="invoice-content-select"]',
      (el) => el.textContent.trim(),
    );
    assert.equal(defaultSelected, '*生产生活服务*技术服务费');

    // 1b. Verify opening modal triggered silent GET /api/status and picked up 4th dynamic option
    await page.waitForFunction(() =>
      window.__calls.some((c) => c.method === 'GET' && c.url === '/api/status'),
    );
    const statusCall = await page.evaluate(() =>
      window.__calls.find((c) => c.method === 'GET' && c.url === '/api/status'),
    );
    assert.deepEqual(statusCall.options, {
      disableDuplicate: true,
      skipGlobalLoading: true,
      skipErrorHandler: true,
    });

    // Open invoice-content dropdown, verify options list & zero custom/other entry
    await page.$eval('[data-testid="invoice-content-select"]', (el) =>
      el.click(),
    );
    await page.waitForSelector('[role="option"]');
    const dropdownState = await page.evaluate(() => {
      const options = [...document.querySelectorAll('[role="option"]')].map(
        (o) => o.textContent.trim(),
      );
      const editableInput = document.querySelector(
        '[data-testid="invoice-content-select"] input:not([readonly])',
      );
      return { options, hasEditableInput: Boolean(editableInput) };
    });
    assert.deepEqual(dropdownState.options, [
      '*生产生活服务*技术服务费',
      '*生产生活服务*信息技术服务费',
      '*生产生活服务*软件服务费',
      '*研发和技术服务*算力技术服务费',
    ]);
    assert.ok(!dropdownState.options.some((opt) => opt.includes('其他')));
    assert.equal(dropdownState.hasEditableInput, false);

    // Select dynamic option '*研发和技术服务*算力技术服务费'
    await page.evaluate(() => {
      [...document.querySelectorAll('[role="option"]')]
        .find((o) => o.textContent.trim() === '*研发和技术服务*算力技术服务费')
        .click();
    });

    // Select first order row and fill invoice draft
    await page.$eval(
      '.wallet-bill-apply table tbody tr input[type="checkbox"]',
      (cb) => cb.click(),
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
      '上海智算未来科技有限公司',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="企业抬头必填"]',
      '91310115MA1K999988',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="用于接收电子发票"]',
      'billing@zhisuan.example.invalid',
    );

    // Verify trigger button touch height >= 32px
    const triggerHeight = await page.evaluate(() => {
      const btn = [
        ...document.querySelectorAll('.wallet-bill-apply button'),
      ].find((b) => b.textContent.trim() === '提交新增类目申请');
      return btn ? btn.getBoundingClientRect().height : 0;
    });
    assert.ok(
      triggerHeight >= 32,
      `${vp.name}: expected trigger button height >= 32px, got ${triggerHeight}px`,
    );

    // 2a. Open embedded ticket modal
    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await page.waitForSelector('.invoice-category-ticket-modal');
    await assertNoHorizontalOverflow(page, `${vp.name} ticket-modal`);

    // Verify desiredCategory input has no truncating native maxlength attribute
    const desiredMaxLengthAttr = await page.$eval(
      '[data-testid="category-ticket-desired-input"]',
      (el) => el.getAttribute('maxlength'),
    );
    assert.equal(desiredMaxLengthAttr, null);

    // Verify read-only '发票问题' tag & compliance notice
    const ticketModalText = await page.$eval(
      '.invoice-category-ticket-modal',
      (el) => el.innerText,
    );
    assert.ok(ticketModalText.includes('发票问题'));
    assert.ok(
      ticketModalText.includes('当前已填写的发票资料与已选订单将完整保留'),
    );

    // 2b. Empty required field validation
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForSelector('[data-testid="category-ticket-error-banner"]');
    assert.ok(
      await page.$eval('[data-testid="category-ticket-error-banner"]', (el) =>
        el.innerText.includes('请填写期望开票类目'),
      ),
    );
    assert.equal(
      await page.evaluate(
        () => window.__calls.filter((c) => c.url === '/api/ticket').length,
      ),
      0,
    );

    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      '*现代服务*云平台训练服务费',
    );
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-scenario-input"]',
      '临时草稿场景说明',
    );

    // 2c-1. Explicit Cancel button clears sub-modal draft & errors while keeping parent apply draft intact!
    await clickButton(page, '取消', '.invoice-category-ticket-modal');
    await page.waitForFunction(
      () => !document.querySelector('.invoice-category-ticket-modal'),
    );
    assert.ok(await page.$('.wallet-bill-apply'));
    assert.equal(
      await page.$eval(
        '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
        (el) => el.value,
      ),
      '上海智算未来科技有限公司',
    );
    assert.equal(
      await page.$eval(
        '.wallet-bill-apply table tbody tr input[type="checkbox"]',
        (cb) => cb.checked,
      ),
      true,
    );
    // Reopen sub-modal -> assert sub-modal draft and error banner were cleared!
    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await page.waitForSelector('.invoice-category-ticket-modal');
    assert.equal(
      await page.$eval(
        '[data-testid="category-ticket-desired-input"]',
        (el) => el.value,
      ),
      '',
    );
    assert.equal(
      await page.$eval(
        '[data-testid="category-ticket-scenario-input"]',
        (el) => el.value,
      ),
      '',
    );
    assert.equal(
      await page.$('[data-testid="category-ticket-error-banner"]'),
      null,
    );

    // 2c-2. Missing scenario validation + Press Esc inside sub-modal: ONLY sub-modal closes
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      '*现代服务*云平台训练服务费',
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForSelector('[data-testid="category-ticket-error-banner"]');
    assert.ok(
      await page.$eval('[data-testid="category-ticket-error-banner"]', (el) =>
        el.innerText.includes('请填写报销或使用场景说明'),
      ),
    );
    await page.keyboard.press('Escape');
    await page.waitForFunction(
      () => !document.querySelector('.invoice-category-ticket-modal'),
    );
    assert.ok(await page.$('.wallet-bill-apply'));

    // 2d. Existing category detection: auto-selects without creating duplicate ticket
    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await page.waitForSelector('.invoice-category-ticket-modal');
    await setInputValue(
      page,
      '[data-testid="category-ticket-desired-input"]',
      '  *生产生活服务*软件服务费\u0007  ',
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForFunction(
      () => !document.querySelector('.invoice-category-ticket-modal'),
    );
    assert.equal(
      await page.$eval('[data-testid="invoice-content-select"]', (el) =>
        el.textContent.trim(),
      ),
      '*生产生活服务*软件服务费',
    );
    assert.equal(
      await page.evaluate(
        () => window.__calls.filter((c) => c.url === '/api/ticket').length,
      ),
      0,
    );

    // 2e. Hourly rate limit failure (HTTP 429): unified /console/tickets safe external link & ONLY 1 Toast!
    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await page.waitForSelector('.invoice-category-ticket-modal');
    await closeAllToasts(page);
    await page.waitForFunction(
      () => document.querySelectorAll('.semi-toast-content').length === 0,
    );
    await page.evaluate(() => {
      window.__ticketMode = 'hourly_429';
    });
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      '*研发和技术服务*大模型推理算力服务费',
    );
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-scenario-input"]',
      '公司采购合同要求开具大模型推理算力服务费类目。',
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForSelector('[data-testid="category-ticket-error-banner"]');
    const hourlyBanner = await page.$eval(
      '[data-testid="category-ticket-error-banner"]',
      (el) => {
        const link = el.querySelector('a');
        return {
          text: el.innerText,
          href: link?.getAttribute('href'),
          target: link?.getAttribute('target'),
          rel: link?.getAttribute('rel'),
        };
      },
    );
    assert.ok(hourlyBanner.text.includes('每小时最多创建 3 个工单'));
    assert.equal(hourlyBanner.href, '/console/tickets');
    assert.equal(hourlyBanner.target, '_blank');
    assert.equal(hourlyBanner.rel, 'noopener noreferrer');
    // Wait briefly to confirm no delayed second Toast from apiCore dynamic import
    await new Promise((r) => setTimeout(r, 120));
    const hourlyToastCount = await page.evaluate(
      () => document.querySelectorAll('.semi-toast-content').length,
    );
    assert.equal(
      hourlyToastCount,
      1,
      `${vp.name}: expected exactly 1 Toast on 429 failure, got ${hourlyToastCount}`,
    );
    // Input preserved on failure
    assert.equal(
      await page.$eval(
        '[data-testid="category-ticket-desired-input"]',
        (el) => el.value,
      ),
      '*研发和技术服务*大模型推理算力服务费',
    );

    // 2f. 5-open-ticket limit + control-char/emoji payload + screenshot
    await page.evaluate(() => {
      window.__ticketMode = 'limit';
    });
    const desiredWithEmojiAndCtrl = `*研发服务*大模型推理服务费🧾\u0007\t${'🚀'.repeat(80)}`;
    const scenarioWithEmojiAndCtrl = `集团财务报销要求列明算力明细\r\n\t合同编号：HT-2026-888\u0000\u0007\n${'🧾'.repeat(4200)}`;
    await setInputValue(
      page,
      '[data-testid="category-ticket-desired-input"]',
      desiredWithEmojiAndCtrl,
    );
    await setInputValue(
      page,
      '[data-testid="category-ticket-scenario-input"]',
      scenarioWithEmojiAndCtrl,
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForFunction(() =>
      document
        .querySelector('[data-testid="category-ticket-error-banner"]')
        ?.innerText.includes('未关闭的工单'),
    );

    // Inspect ticket POST payload (with emoji + control-char sanitization & rune bounds)
    const ctrlTicketPayload = await page.evaluate(
      () => window.__calls.filter((c) => c.url === '/api/ticket')[1].body,
    );
    assert.equal(ctrlTicketPayload.category, 'invoice');
    assert.ok(Array.from(ctrlTicketPayload.subject).length <= 100);
    assert.ok(!/[\u0000-\u001F\u007F-\u009F]/.test(ctrlTicketPayload.subject));
    assert.ok(Array.from(ctrlTicketPayload.body).length <= 5000);
    assert.ok(
      !/[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F-\u009F\r]/.test(
        ctrlTicketPayload.body,
      ),
    );
    assert.ok(ctrlTicketPayload.body.includes('\t合同编号：HT-2026-888'));
    assert.ok(ctrlTicketPayload.body.includes('【当前发票草稿上下文】'));
    assert.ok(
      ctrlTicketPayload.body.includes('- 发票抬头：上海智算未来科技有限公司'),
    );
    assert.ok(
      ctrlTicketPayload.body.includes(
        '- 当前已选类目：*生产生活服务*软件服务费',
      ),
    );
    assert.ok(ctrlTicketPayload.body.includes('1 笔 / ¥128.00'));

    // Capture screenshot of embedded ticket modal (clean readable input + compliance UI)
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      '*研发和技术服务*大模型推理算力服务费',
    );
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-scenario-input"]',
      '公司采购合同与财务报销制度要求开具“大模型推理算力服务费”类目，用于研发费用加计扣除归集。',
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForSelector('[data-testid="category-ticket-error-banner"]');
    await assertNoHorizontalOverflow(page, `${vp.name} ticket-modal-shot`);
    await saveShot(page, `${vp.name}-ticket-modal.png`);

    // 2g. Retry ticket submission -> succeeds with id=88, closes sub-modal, shows link banner, preserves draft!
    await page.evaluate(() => {
      window.__ticketMode = 'ok';
    });
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForFunction(
      () => !document.querySelector('.invoice-category-ticket-modal'),
    );
    await page.waitForSelector(
      '[data-testid="category-ticket-created-banner"]',
    );

    const createdBanner = await page.$eval(
      '[data-testid="category-ticket-created-banner"]',
      (el) => {
        const link = el.querySelector('a');
        return {
          text: el.innerText,
          href: link?.getAttribute('href'),
          target: link?.getAttribute('target'),
          rel: link?.getAttribute('rel'),
        };
      },
    );
    assert.ok(createdBanner.text.includes('#88'));
    assert.equal(createdBanner.href, '/console/tickets?id=88');
    assert.equal(createdBanner.target, '_blank');
    assert.equal(createdBanner.rel, 'noopener noreferrer');

    await assertNoHorizontalOverflow(page, `${vp.name} apply-modal-shot`);
    await saveShot(
      page,
      `${vp.name}-apply-modal.png`,
      '[data-testid="invoice-content-select"]',
    );

    // 2h. Real input/paste test: 80-char vs 81-char category NO false dedupe match + full 128-rune Emoji category!
    const cat80 = `*服务*${'甲'.repeat(76)}`;
    const cat81 = `${cat80}乙`;
    const exact128EmojiCategory = `*研发*${'🚀'.repeat(120)}算力服务`;
    assert.equal(Array.from(cat80).length, 80);
    assert.equal(Array.from(cat81).length, 81);
    assert.equal(Array.from(exact128EmojiCategory).length, 128);

    // Inject cat80 into active options via /api/status refresh by reopening or updating statusOptions
    await clickButton(page, '确定', '.wallet-bill-apply');
    await page.waitForFunction(
      () =>
        window.__calls.filter(
          (c) => c.method === 'POST' && c.url === '/api/user/invoices',
        ).length === 1,
    );
    const systemOrderInvoicePayload = await page.evaluate(
      () =>
        window.__calls.filter(
          (c) => c.method === 'POST' && c.url === '/api/user/invoices',
        )[0].body,
    );
    assert.equal(
      systemOrderInvoicePayload.invoice_content,
      '*生产生活服务*软件服务费',
    );
    assert.deepEqual(systemOrderInvoicePayload.orders, [
      { order_type: 'topup', id: 101 },
    ]);

    await page.waitForSelector('.invoice-detail-modal');
    await clickButton(page, '关闭', '.invoice-detail-modal');
    await page.waitForFunction(
      () => !document.querySelector('.invoice-detail-modal'),
    );

    // Configure server options to include cat80 AND a U+FEFF-wrapped server canonical option!
    const bomOption = '\uFEFF*生产生活服务*含BOM技术服务费\uFEFF';
    await page.evaluate(
      (c80, bomOpt) => {
        window.__statusOptions = ['*生产生活服务*技术服务费', c80, bomOpt];
      },
      cat80,
      bomOption,
    );

    await clickButton(page, '申请发票');
    await page.waitForSelector('[data-testid="invoice-content-select"]');
    await page.waitForFunction(
      (c80) =>
        (
          window.__statusContextSnapshot?.invoice_content_options || []
        ).includes(c80),
      {},
      cat80,
    );

    const ticketCallsBefore81 = await page.evaluate(
      () => window.__calls.filter((c) => c.url === '/api/ticket').length,
    );
    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await page.waitForSelector('.invoice-category-ticket-modal');
    // Real browser insertText of 81-char category (must NOT truncate to 80 or false-match cat80!)
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      cat81,
    );
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-scenario-input"]',
      '81字类目不应被截断误命中80字类目',
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForFunction(
      () => !document.querySelector('.invoice-category-ticket-modal'),
    );
    const ticketCallsAfter81 = await page.evaluate(
      () => window.__calls.filter((c) => c.url === '/api/ticket').length,
    );
    assert.equal(ticketCallsAfter81, ticketCallsBefore81 + 1);
    const cat81TicketBody = await page.evaluate(
      () => window.__calls.filter((c) => c.url === '/api/ticket').at(-1).body,
    );
    assert.ok(cat81TicketBody.body.includes(`【期望开票类目】\n${cat81}\n`));

    // Real browser insertText of 128-rune Emoji category (248 UTF-16 code units > 128!)
    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await page.waitForSelector('.invoice-category-ticket-modal');
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      exact128EmojiCategory,
    );
    const actualDomInputVal = await page.$eval(
      '[data-testid="category-ticket-desired-input"]',
      (el) => el.value,
    );
    assert.equal(actualDomInputVal, exact128EmojiCategory);
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-scenario-input"]',
      '128个Unicode码点含Emoji真实粘贴不截断验证',
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForFunction(
      () => !document.querySelector('.invoice-category-ticket-modal'),
    );
    const cat128TicketPayload = await page.evaluate(
      () => window.__calls.filter((c) => c.url === '/api/ticket').at(-1).body,
    );
    assert.equal(Array.from(cat128TicketPayload.subject).length, 100);
    assert.ok(
      cat128TicketPayload.body.includes(
        `【期望开票类目】\n${exact128EmojiCategory}\n`,
      ),
    );

    // Select U+FEFF-wrapped option & submit manual_transfer invoice -> verify exact U+FEFF preserved in POST payload!
    await selectDropdownOption(
      page,
      '[data-testid="invoice-content-select"]',
      '含BOM技术服务费',
      false,
    );

    // First .semi-select in .wallet-bill-apply MUST still be '付款凭证来源'
    await selectDropdownOption(
      page,
      '.wallet-bill-apply .semi-select',
      '转账',
      true,
    );
    await page.waitForSelector('.wallet-bill-apply input[type="number"]');

    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
      '上海转账测试有限公司',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="企业抬头必填"]',
      '91310000TRANSFER99',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="用于接收电子发票"]',
      'transfer@zhisuan.example.invalid',
    );
    await page.evaluate(() => {
      const card = [
        ...document.querySelectorAll('.wallet-bill-apply .semi-card'),
      ].find((c) => c.innerText.includes('银行转账明细'));
      const setVal = (input, val) => {
        Object.getOwnPropertyDescriptor(
          HTMLInputElement.prototype,
          'value',
        ).set.call(input, val);
        input.dispatchEvent(new Event('input', { bubbles: true }));
        input.dispatchEvent(new Event('change', { bubbles: true }));
      };
      const textInputs = [
        ...card.querySelectorAll('input:not([disabled]):not([type="number"])'),
      ].filter((inp) => !inp.closest('.semi-datepicker'));
      setVal(textInputs[0], 'BANK-20261217-0001');
      setVal(textInputs[1], '上海转账测试有限公司');
      setVal(textInputs[2], '招商银行上海分行');
      setVal(card.querySelector('input[type="number"]'), '50');
    });

    await clickButton(page, '确定', '.wallet-bill-apply');
    await page.waitForFunction(
      () =>
        window.__calls.filter(
          (c) => c.method === 'POST' && c.url === '/api/user/invoices',
        ).length === 2,
    );
    const manualInvoicePayload = await page.evaluate(
      () =>
        window.__calls.filter(
          (c) => c.method === 'POST' && c.url === '/api/user/invoices',
        )[1].body,
    );
    assert.equal(manualInvoicePayload.invoice_content, bomOption);
    assert.equal(manualInvoicePayload.manual_transactions.length, 1);
    assert.equal(manualInvoicePayload.manual_transactions[0].money, 50);

    await page.waitForSelector('.invoice-detail-modal');
    await clickButton(page, '关闭', '.invoice-detail-modal');
    await page.waitForFunction(
      () => !document.querySelector('.invoice-detail-modal'),
    );

    // =========================================================================
    // REGRESSION P1: User-selected category disabled by delayed /api/status
    // MUST clear selection (NOT silently switch to first option), show notice,
    // block submit, and preserve orders + draft fields!
    // =========================================================================
    // Open apply modal with /api/status DEFERRED
    await page.evaluate(() => {
      const initial = [
        '*生产生活服务*技术服务费',
        '*生产生活服务*信息技术服务费',
        '*生产生活服务*软件服务费',
      ];
      window.__statusOptions = initial;
      localStorage.setItem(
        'status',
        JSON.stringify({
          _qn: 'new-api',
          system_name: 'Meta API',
          quota_per_unit: 500000,
          price: 1,
          invoice_service_fee_rate: 0,
          invoice_content_options: initial,
        }),
      );
      window.__statusMode = 'defer';
      window.__pendingStatusQueue = [];
    });
    await clickButton(page, '申请发票');
    await page.waitForSelector('[data-testid="invoice-content-select"]');
    await page.waitForSelector('.wallet-bill-apply table tbody tr');
    await page.waitForFunction(() => window.__pendingStatusQueue.length === 1);

    // User manually selects '*生产生活服务*信息技术服务费'
    await selectDropdownOption(
      page,
      '[data-testid="invoice-content-select"]',
      '*生产生活服务*信息技术服务费',
      true,
    );
    assert.equal(
      await page.$eval('[data-testid="invoice-content-select"]', (el) =>
        el.textContent.trim(),
      ),
      '*生产生活服务*信息技术服务费',
    );

    // User selects order and fills draft fields including remark
    await page.$eval(
      '.wallet-bill-apply table tbody tr input[type="checkbox"]',
      (cb) => cb.click(),
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
      '上海防错票验证有限公司',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="企业抬头必填"]',
      '91310115P1CHECK888',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="用于接收电子发票"]',
      'p1check@zhisuan.example.invalid',
    );
    await page.evaluate(() => {
      const labels = [
        ...document.querySelectorAll('.wallet-bill-apply .text-xs'),
      ];
      const remarkLabel = labels.find((el) => el.textContent.trim() === '备注');
      const remarkInput = remarkLabel?.parentElement?.querySelector('input');
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        'value',
      ).set.call(remarkInput, '保留备注草稿不丢失');
      remarkInput.dispatchEvent(new Event('input', { bubbles: true }));
      remarkInput.dispatchEvent(new Event('change', { bubbles: true }));
    });

    // Release delayed /api/status WITHOUT '*生产生活服务*信息技术服务费'!
    await closeAllToasts(page);
    await page.evaluate(() => {
      window.__resolveNextStatus([
        '*生产生活服务*技术服务费',
        '*生产生活服务*软件服务费',
      ]);
    });

    // Assert: select cleared to placeholder, inline warning banner + Toast shown, submit blocked, draft intact!
    await page.waitForSelector(
      '[data-testid="invoice-content-invalidated-banner"]',
    );
    const p1State = await page.evaluate(() => {
      const selectEl = document.querySelector(
        '[data-testid="invoice-content-select"]',
      );
      const placeholderSpan = selectEl?.querySelector(
        '.semi-select-selection-placeholder',
      );
      const bannerText =
        document.querySelector(
          '[data-testid="invoice-content-invalidated-banner"]',
        )?.innerText || '';
      const toastTexts = [...document.querySelectorAll('.semi-toast-content')]
        .map((t) => t.innerText)
        .join('\n');
      const labels = [
        ...document.querySelectorAll('.wallet-bill-apply .text-xs'),
      ];
      const remarkLabel = labels.find((el) => el.textContent.trim() === '备注');
      const remarkVal =
        remarkLabel?.parentElement?.querySelector('input')?.value;
      return {
        selectText: selectEl?.textContent?.trim(),
        hasPlaceholderClass: Boolean(placeholderSpan),
        bannerText,
        toastTexts,
        orderChecked: document.querySelector(
          '.wallet-bill-apply table tbody tr input[type="checkbox"]',
        )?.checked,
        title: document.querySelector(
          '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
        )?.value,
        taxNumber: document.querySelector(
          '.wallet-bill-apply input[placeholder="企业抬头必填"]',
        )?.value,
        email: document.querySelector(
          '.wallet-bill-apply input[placeholder="用于接收电子发票"]',
        )?.value,
        remark: remarkVal,
      };
    });
    assert.equal(
      p1State.selectText,
      '请选择开票类目',
      `${vp.name} p1State should show a cleared category`,
    );
    assert.equal(p1State.hasPlaceholderClass, true);
    assert.ok(
      p1State.bannerText.includes('原选开票类目已停用，请重新选择开票类目'),
    );
    assert.ok(
      p1State.toastTexts.includes('原选开票类目已停用，请重新选择开票类目'),
    );
    assert.equal(p1State.orderChecked, true);
    assert.equal(p1State.title, '上海防错票验证有限公司');
    assert.equal(p1State.taxNumber, '91310115P1CHECK888');
    assert.equal(p1State.email, 'p1check@zhisuan.example.invalid');
    assert.equal(p1State.remark, '保留备注草稿不丢失');

    const invoicePostCountBeforeBlocked = await page.evaluate(
      () =>
        window.__calls.filter(
          (c) => c.method === 'POST' && c.url === '/api/user/invoices',
        ).length,
    );
    await clickButton(page, '确定', '.wallet-bill-apply');
    await new Promise((r) => setTimeout(r, 120));
    const invoicePostCountAfterBlocked = await page.evaluate(
      () =>
        window.__calls.filter(
          (c) => c.method === 'POST' && c.url === '/api/user/invoices',
        ).length,
    );
    assert.equal(invoicePostCountAfterBlocked, invoicePostCountBeforeBlocked);

    await clickButton(page, '取消', '.wallet-bill-apply');
    await page.waitForFunction(
      () => !document.querySelector('.wallet-bill-apply'),
    );

    // =========================================================================
    // REGRESSION P2-3: Submit category ticket while /api/status is in-flight:
    // (A) Waits for in-flight refresh & deduplicates with 0 POST /api/ticket
    // (B) Refresh failure keeps inputs & allows retry (which re-refreshes first)
    // =========================================================================
    const ticketCountBase = await page.evaluate(
      () => window.__calls.filter((c) => c.url === '/api/ticket').length,
    );

    // (A) In-flight refresh resolves with the desired category -> 0 POST /api/ticket
    await page.evaluate(() => {
      window.__statusMode = 'defer';
      window.__pendingStatusQueue = [];
    });
    await clickButton(page, '申请发票');
    await page.waitForSelector('[data-testid="invoice-content-select"]');
    await page.waitForFunction(() => window.__pendingStatusQueue.length === 1);

    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await page.waitForSelector('.invoice-category-ticket-modal');
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      '*现代服务*在途刷新新增类目费',
    );
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-scenario-input"]',
      '验证等待在途刷新完成后精确去重',
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    // Still waiting on pending /api/status -> 0 new ticket POSTs
    await new Promise((r) => setTimeout(r, 80));
    assert.equal(
      await page.evaluate(
        () => window.__calls.filter((c) => c.url === '/api/ticket').length,
      ),
      ticketCountBase,
    );
    // Release /api/status containing '*现代服务*在途刷新新增类目费'
    await page.evaluate(() => {
      window.__resolveNextStatus([
        '*生产生活服务*技术服务费',
        '*现代服务*在途刷新新增类目费',
      ]);
    });
    await page.waitForFunction(
      () => !document.querySelector('.invoice-category-ticket-modal'),
    );
    assert.equal(
      await page.$eval('[data-testid="invoice-content-select"]', (el) =>
        el.textContent.trim(),
      ),
      '*现代服务*在途刷新新增类目费',
    );
    assert.equal(
      await page.evaluate(
        () => window.__calls.filter((c) => c.url === '/api/ticket').length,
      ),
      ticketCountBase,
    );

    await clickButton(page, '取消', '.wallet-bill-apply');
    await page.waitForFunction(
      () => !document.querySelector('.wallet-bill-apply'),
    );

    // (B) In-flight refresh FAILS -> preserves inputs, 0 POST /api/ticket; Retry refreshes again & deduplicates!
    await page.evaluate(() => {
      window.__statusMode = 'defer';
      window.__pendingStatusQueue = [];
    });
    await clickButton(page, '申请发票');
    await page.waitForSelector('[data-testid="invoice-content-select"]');
    await page.waitForFunction(() => window.__pendingStatusQueue.length === 1);

    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
      '上海刷新失败重试保留草稿公司',
    );
    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await page.waitForSelector('.invoice-category-ticket-modal');
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      '*现代服务*重试后发现已存在类目费',
    );
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-scenario-input"]',
      '验证刷新失败不盲发工单且允许重试',
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await new Promise((r) => setTimeout(r, 60));
    // Reject the in-flight /api/status!
    await page.evaluate(() => {
      window.__resolveNextStatus(null, true);
    });
    await page.waitForSelector('[data-testid="category-ticket-error-banner"]');
    assert.ok(
      await page.$eval(
        '[data-testid="category-ticket-error-banner"]',
        (el) =>
          el.innerText.length > 0 &&
          Boolean(el.querySelector('a[href="/console/tickets"]')),
      ),
    );
    // 0 POST /api/ticket and both sub-modal & parent inputs intact
    assert.equal(
      await page.evaluate(
        () => window.__calls.filter((c) => c.url === '/api/ticket').length,
      ),
      ticketCountBase,
    );
    assert.equal(
      await page.$eval(
        '[data-testid="category-ticket-desired-input"]',
        (el) => el.value,
      ),
      '*现代服务*重试后发现已存在类目费',
    );
    assert.equal(
      await page.$eval(
        '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
        (el) => el.value,
      ),
      '上海刷新失败重试保留草稿公司',
    );

    // Recover /api/status with the category included and click retry!
    const statusGetCountBeforeRetry = await page.evaluate(
      () =>
        window.__calls.filter(
          (c) => c.method === 'GET' && c.url === '/api/status',
        ).length,
    );
    await page.evaluate(() => {
      window.__statusMode = 'immediate';
      window.__statusOptions = [
        '*生产生活服务*技术服务费',
        '*现代服务*重试后发现已存在类目费',
      ];
    });
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForFunction(
      () => !document.querySelector('.invoice-category-ticket-modal'),
    );
    const statusGetCountAfterRetry = await page.evaluate(
      () =>
        window.__calls.filter(
          (c) => c.method === 'GET' && c.url === '/api/status',
        ).length,
    );
    assert.equal(statusGetCountAfterRetry, statusGetCountBeforeRetry + 1);
    assert.equal(
      await page.$eval('[data-testid="invoice-content-select"]', (el) =>
        el.textContent.trim(),
      ),
      '*现代服务*重试后发现已存在类目费',
    );
    assert.equal(
      await page.evaluate(
        () => window.__calls.filter((c) => c.url === '/api/ticket').length,
      ),
      ticketCountBase,
    );

    await clickButton(page, '取消', '.wallet-bill-apply');
    await page.waitForFunction(
      () => !document.querySelector('.wallet-bill-apply'),
    );

    // =========================================================================
    // REGRESSION P2-5: Cross-tab newer localStorage.status MUST NOT be
    // overwritten by a late /api/status response!
    // =========================================================================
    await page.evaluate(() => {
      window.__statusMode = 'defer';
      window.__pendingStatusQueue = [];
    });
    await clickButton(page, '申请发票');
    await page.waitForSelector('[data-testid="invoice-content-select"]');
    await page.waitForFunction(() => window.__pendingStatusQueue.length === 1);

    // Simulate another tab writing newer status to shared localStorage.status while GET /api/status is in-flight
    await page.evaluate(() => {
      localStorage.setItem(
        'status',
        JSON.stringify({
          _qn: 'new-api',
          system_name: 'Meta API',
          quota_per_unit: 500000,
          price: 1,
          invoice_service_fee_rate: 0,
          invoice_content_options: [
            '*跨标签页最新*智能算力服务费',
            '*跨标签页最新*平台软件服务费',
          ],
        }),
      );
    });

    // Release STALE /api/status response with old options
    await page.evaluate(() => {
      window.__resolveNextStatus(['*过期旧响应*旧技术服务费']);
    });
    await new Promise((r) => setTimeout(r, 100));

    const crossTabResult = await page.evaluate(() => {
      const stored = JSON.parse(localStorage.getItem('status') || '{}');
      const selectedText = document
        .querySelector('[data-testid="invoice-content-select"]')
        ?.textContent?.trim();
      return {
        storedOptions: stored.invoice_content_options,
        selectedText,
      };
    });
    assert.deepEqual(crossTabResult.storedOptions, [
      '*跨标签页最新*智能算力服务费',
      '*跨标签页最新*平台软件服务费',
    ]);
    assert.equal(crossTabResult.selectedText, '*跨标签页最新*智能算力服务费');

    // A category added just before ticket submission must be selected even
    // before the browser delivers the corresponding storage event.
    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      '跨页新增技术服务费',
    );
    const countBefore = await page.evaluate(() => {
      const status = JSON.parse(localStorage.getItem('status'));
      status.invoice_content_options.push('跨页新增技术服务费');
      localStorage.setItem('status', JSON.stringify(status));
      return window.__calls.filter((c) => c.url === '/api/ticket').length;
    });
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForFunction(
      () =>
        !document.querySelector('.invoice-category-ticket-modal') &&
        document
          .querySelector('[data-testid="invoice-content-select"]')
          ?.textContent.trim() === '跨页新增技术服务费',
    );
    assert.equal(
      await page.evaluate(
        () => window.__calls.filter((c) => c.url === '/api/ticket').length,
      ),
      countBefore,
    );

    await clickButton(page, '取消', '.wallet-bill-apply');
    await page.waitForFunction(
      () => !document.querySelector('.wallet-bill-apply'),
    );

    // =========================================================================
    // ROUND 2 REGRESSION 1 [P1 · 原项 1a]:
    // Actively clicking the ALREADY-SELECTED default option in Semi <Select>,
    // then delayed /api/status deactivating it MUST clear select, show warning,
    // block submit, and make 0 POST /api/user/invoices calls!
    // =========================================================================
    await page.evaluate(() => {
      const initial = [
        '*生产生活服务*技术服务费',
        '*生产生活服务*信息技术服务费',
        '*生产生活服务*软件服务费',
      ];
      window.__statusOptions = initial;
      window.__statusFeeRate = 0;
      localStorage.setItem(
        'status',
        JSON.stringify({
          _qn: 'new-api',
          system_name: 'Meta API',
          setup: true,
          quota_per_unit: 500000,
          price: 1,
          invoice_service_fee_rate: 0,
          invoice_content_options: initial,
        }),
      );
      window.__statusMode = 'defer';
      window.__pendingStatusQueue = [];
      window.__calls = [];
    });
    await clickButton(page, '申请发票');
    await page.waitForSelector('[data-testid="invoice-content-select"]');
    await page.waitForSelector('.wallet-bill-apply table tbody tr');
    await page.waitForFunction(() => window.__pendingStatusQueue.length === 1);

    // User opens dropdown and actively clicks the ALREADY-SELECTED default option
    assert.equal(
      await page.$eval('[data-testid="invoice-content-select"]', (el) =>
        el.textContent.trim(),
      ),
      '*生产生活服务*技术服务费',
    );
    await selectDropdownOption(
      page,
      '[data-testid="invoice-content-select"]',
      '*生产生活服务*技术服务费',
      true,
    );

    // Select order & fill draft
    await page.$eval(
      '.wallet-bill-apply table tbody tr input[type="checkbox"]',
      (cb) => cb.click(),
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
      '上海默认项手选保护测试公司',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="企业抬头必填"]',
      '91310115DEFAULT1A8',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="用于接收电子发票"]',
      'default1a@zhisuan.example.invalid',
    );

    // Delayed /api/status deactivates '*生产生活服务*技术服务费'
    await closeAllToasts(page);
    await page.evaluate(() => {
      window.__resolveNextStatus([
        '*生产生活服务*信息技术服务费',
        '*生产生活服务*软件服务费',
      ]);
    });

    await page.waitForSelector(
      '[data-testid="invoice-content-invalidated-banner"]',
    );
    const r2Defect1State = await page.evaluate(() => {
      const selectEl = document.querySelector(
        '[data-testid="invoice-content-select"]',
      );
      return {
        selectText: selectEl?.textContent?.trim(),
        hasPlaceholder: Boolean(
          selectEl?.querySelector('.semi-select-selection-placeholder'),
        ),
        bannerText:
          document.querySelector(
            '[data-testid="invoice-content-invalidated-banner"]',
          )?.innerText || '',
      };
    });
    assert.equal(
      r2Defect1State.selectText,
      '请选择开票类目',
      `${vp.name} r2Defect1State should show a cleared category`,
    );
    assert.equal(r2Defect1State.hasPlaceholder, true);
    assert.ok(
      r2Defect1State.bannerText.includes(
        '原选开票类目已停用，请重新选择开票类目',
      ),
    );

    await clickButton(page, '确定', '.wallet-bill-apply');
    await new Promise((r) => setTimeout(r, 120));
    assert.equal(
      await page.evaluate(
        () =>
          window.__calls.filter(
            (c) => c.method === 'POST' && c.url === '/api/user/invoices',
          ).length,
      ),
      0,
      `${vp.name}: expected 0 POST /api/user/invoices after actively clicking default option that was then deactivated`,
    );

    await clickButton(page, '取消', '.wallet-bill-apply');
    await page.waitForFunction(
      () => !document.querySelector('.wallet-bill-apply'),
    );

    // =========================================================================
    // ROUND 2 REGRESSION 2 [P1 · 原项 1b]:
    // Fee secondary Modal.confirm open while delayed /api/status deactivates
    // the selected category -> clicking '确认并提交' MUST abort POST (0 calls)
    // and prompt user to re-select while preserving draft!
    // =========================================================================
    for (const source of ['response', 'other-tab', 'before-event']) {
      console.log(vp.name, 'fee confirmation', source);
      await closeAllToasts(page);
      await page.evaluate(() => {
        const initial = [
          '*生产生活服务*技术服务费',
          '*生产生活服务*信息技术服务费',
          '*生产生活服务*软件服务费',
        ];
        window.__statusOptions = initial;
        window.__statusFeeRate = 0.01;
        localStorage.setItem(
          'status',
          JSON.stringify({
            _qn: 'new-api',
            system_name: 'Meta API',
            setup: true,
            quota_per_unit: 500000,
            price: 1,
            invoice_service_fee_rate: 0.01,
            invoice_content_options: initial,
          }),
        );
        window.__statusMode = 'defer';
        window.__pendingStatusQueue = [];
        window.__calls = [];
      });
      await clickButton(page, '申请发票');
      await page.waitForSelector('[data-testid="invoice-content-select"]');
      await page.waitForSelector('.wallet-bill-apply table tbody tr');
      await page.waitForFunction(
        () => window.__pendingStatusQueue.length === 1,
      );

      await selectDropdownOption(
        page,
        '[data-testid="invoice-content-select"]',
        '*生产生活服务*信息技术服务费',
        true,
      );
      await page.$eval(
        '.wallet-bill-apply table tbody tr input[type="checkbox"]',
        (cb) => cb.click(),
      );
      await setInputValue(
        page,
        '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
        '上海手续费确认窗竞态防护公司',
      );
      await setInputValue(
        page,
        '.wallet-bill-apply input[placeholder="企业抬头必填"]',
        '91310115FEECONF1B9',
      );
      await setInputValue(
        page,
        '.wallet-bill-apply input[placeholder="用于接收电子发票"]',
        'fee1b@zhisuan.example.invalid',
      );
      await page.waitForFunction(() =>
        document
          .querySelector('.wallet-bill-apply')
          ?.innerText.includes('预计手续费'),
      );

      // Click '确定' on InvoiceApplyModal -> opens secondary fee Modal.confirm ('确认并提交')
      await clickButton(page, '确定', '.wallet-bill-apply');
      await page.waitForFunction(() =>
        [...document.querySelectorAll('button')].some(
          (b) => b.textContent.trim() === '确认并提交' && !b.disabled,
        ),
      );

      const disableCategory = () => {
        const status = JSON.parse(localStorage.getItem('status'));
        status.invoice_content_options = [
          '*生产生活服务*技术服务费',
          '*生产生活服务*软件服务费',
        ];
        localStorage.setItem('status', JSON.stringify(status));
      };
      if (source === 'response') {
        await page.evaluate(() => {
          window.__resolveNextStatus(
            ['*生产生活服务*技术服务费', '*生产生活服务*软件服务费'],
            false,
            { invoice_service_fee_rate: 0.01 },
          );
        });
      } else if (source === 'other-tab') {
        const writer = await browser.newPage();
        await writer.goto(base + '/src/helpers/siteStatusRequest.js');
        await writer.evaluate(disableCategory);
        await writer.close();
        await page.bringToFront();
      } else {
        // A same-document write changes the shared snapshot without delivering a storage event.
        await page.evaluate(disableCategory);
      }
      if (source !== 'before-event') {
        await page.waitForSelector(
          '[data-testid="invoice-content-invalidated-banner"]',
        );
        await closeAllToasts(page);
        await page.waitForFunction(
          () => document.querySelectorAll('.semi-toast-content').length === 0,
        );
      }
      // Click '确认并提交' in secondary Modal.confirm -> MUST abort POST and show warning Toast!
      await clickButton(page, '确认并提交');
      await page.waitForFunction(
        () =>
          ![...document.querySelectorAll('button')].some(
            (b) => b.textContent.trim() === '确认并提交',
          ),
      );
      await new Promise((r) => setTimeout(r, 120));

      const r2Defect2State = await page.evaluate(() => {
        const postCalls = window.__calls.filter(
          (c) => c.method === 'POST' && c.url === '/api/user/invoices',
        ).length;
        const toastTexts = [...document.querySelectorAll('.semi-toast-content')]
          .map((t) => t.innerText)
          .join('\n');
        const selectEl = document.querySelector(
          '[data-testid="invoice-content-select"]',
        );
        return {
          postCalls,
          toastTexts,
          applyModalStillOpen: Boolean(
            document.querySelector('.wallet-bill-apply'),
          ),
          selectText: selectEl?.textContent?.trim(),
          titlePreserved: document.querySelector(
            '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
          )?.value,
          orderStillChecked: document.querySelector(
            '.wallet-bill-apply table tbody tr input[type="checkbox"]',
          )?.checked,
        };
      });
      assert.equal(
        r2Defect2State.postCalls,
        0,
        `${vp.name}: expected 0 POST /api/user/invoices when category deactivated during fee Modal.confirm`,
      );
      assert.ok(
        r2Defect2State.toastTexts.includes(
          '原选开票类目已停用，请重新选择开票类目',
        ),
      );
      assert.equal(r2Defect2State.applyModalStillOpen, true);
      assert.equal(
        r2Defect2State.selectText,
        '请选择开票类目',
        `${vp.name} r2Defect2State ${source} should show a cleared category`,
      );
      assert.equal(
        r2Defect2State.titlePreserved,
        '上海手续费确认窗竞态防护公司',
      );
      assert.equal(r2Defect2State.orderStillChecked, true);

      await clickButton(page, '取消', '.wallet-bill-apply');
      await page.waitForFunction(
        () => !document.querySelector('.wallet-bill-apply'),
      );
    }
    // Refresh 2 supersedes a pending request and fails first. Retry must
    // deduplicate against Refresh 3 even if Refresh 1 ignores cancellation.
    // =========================================================================
    await page.evaluate(() => {
      const initial = ['*生产生活服务*技术服务费', '*生产生活服务*软件服务费'];
      window.__statusOptions = initial;
      window.__statusFeeRate = 0;
      localStorage.setItem(
        'status',
        JSON.stringify({
          _qn: 'new-api',
          system_name: 'Meta API',
          setup: true,
          quota_per_unit: 500000,
          price: 1,
          invoice_service_fee_rate: 0,
          invoice_content_options: initial,
        }),
      );
      window.__statusMode = 'defer';
      window.__pendingStatusQueue = [];
      window.__ticketMode = 'ok';
      window.__calls = [];
    });
    await clickButton(page, '申请发票');
    await page.waitForSelector('[data-testid="invoice-content-select"]');
    await page.waitForSelector('.wallet-bill-apply table tbody tr');
    await page.waitForFunction(() => window.__pendingStatusQueue.length === 1);

    // Fill parent invoice draft so parent '确定' can trigger a server rejection -> Refresh 2
    await page.$eval(
      '.wallet-bill-apply table tbody tr input[type="checkbox"]',
      (cb) => cb.click(),
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="请输入发票抬头"]',
      '上海双刷新代次去重验证公司',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="企业抬头必填"]',
      '91310115REFRESH3C8',
    );
    await setInputValue(
      page,
      '.wallet-bill-apply input[placeholder="用于接收电子发票"]',
      'refresh3@zhisuan.example.invalid',
    );

    // Open category ticket sub-modal and submit while Refresh 1 is in-flight
    await clickButton(page, '提交新增类目申请', '.wallet-bill-apply');
    await page.waitForSelector('.invoice-category-ticket-modal');
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-desired-input"]',
      '*现代服务*二代刷新命中去重类目费',
    );
    await realPasteOrTypeText(
      page,
      '[data-testid="category-ticket-scenario-input"]',
      '验证旧刷新stale返回后继续等待新刷新完成去重',
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await new Promise((r) => setTimeout(r, 60));

    // Trigger Refresh 2 while Refresh 1 is still pending (via failed invoice submit refresh path)
    await page.evaluate(() => {
      window.__invoicePostFailOnce = true;
    });
    await clickButton(page, '确定', '.wallet-bill-apply');
    await page.waitForFunction(() => window.__pendingStatusQueue.length === 2);

    // The replacement fails first. The original stays pending during failure and retry.
    await page.evaluate(() => window.__resolveStatusAt(1, null, true));
    await page.waitForSelector('[data-testid="category-ticket-error-banner"]', {
      timeout: 3000,
    });
    assert.equal(
      await page.evaluate(() => window.__pendingStatusQueue[0].signal?.aborted),
      true,
    );
    assert.equal(
      await page.$eval(
        '[data-testid="category-ticket-desired-input"]',
        (el) => el.value,
      ),
      '*现代服务*二代刷新命中去重类目费',
    );
    assert.equal(
      await page.evaluate(
        () => window.__calls.filter((c) => c.url === '/api/ticket').length,
      ),
      0,
    );
    await clickButton(page, '提交申请', '.invoice-category-ticket-modal');
    await page.waitForFunction(() => window.__pendingStatusQueue.length === 2);

    // The abandoned request finally resolves during retry.
    await page.evaluate(() => {
      window.__resolveStatusAt(0, [
        '*生产生活服务*技术服务费',
        '*生产生活服务*软件服务费',
      ]);
    });
    await new Promise((r) => setTimeout(r, 120));

    // Still waiting for the retry, with no ticket submitted.
    const midRefreshState = await page.evaluate(() => ({
      ticketPostCount: window.__calls.filter((c) => c.url === '/api/ticket')
        .length,
      pendingStatusCount: window.__pendingStatusQueue.length,
      ticketModalStillOpen: Boolean(
        document.querySelector('.invoice-category-ticket-modal'),
      ),
    }));
    assert.equal(
      midRefreshState.ticketPostCount,
      0,
      `${vp.name}: expected 0 premature POST /api/ticket after superseded Refresh 1 resolved stale`,
    );
    assert.equal(midRefreshState.pendingStatusCount, 1);
    assert.equal(midRefreshState.ticketModalStillOpen, true);

    // Release Refresh 3 (WITH '*现代服务*二代刷新命中去重类目费') -> deduplicates with 0 POST /api/ticket!
    await page.evaluate(() => {
      window.__resolveStatusAt(0, [
        '*生产生活服务*技术服务费',
        '*生产生活服务*软件服务费',
        '*现代服务*二代刷新命中去重类目费',
      ]);
    });
    await page.waitForFunction(
      () => !document.querySelector('.invoice-category-ticket-modal'),
    );
    assert.equal(
      await page.$eval('[data-testid="invoice-content-select"]', (el) =>
        el.textContent.trim(),
      ),
      '*现代服务*二代刷新命中去重类目费',
    );
    assert.equal(
      await page.evaluate(
        () => window.__calls.filter((c) => c.url === '/api/ticket').length,
      ),
      0,
      `${vp.name}: expected 0 POST /api/ticket after the retry found the target category`,
    );

    await page.close();
  }

  // =========================================================================
  // SCENARIO 3: Admin & Regular User InvoicesTab + InvoiceDetailModal
  // =========================================================================
  for (const vp of VIEWPORTS) {
    // 3a. Admin Review View
    const adminPage = await openFixturePage({
      view: 'review',
      role: 100,
      viewport: { width: vp.width, height: vp.height },
    });

    if (vp.mobile) {
      await adminPage.waitForSelector('.payment-records-mobile details');
      await adminPage.evaluate(() => {
        document
          .querySelectorAll('.payment-records-mobile details')
          .forEach((d) => (d.open = true));
      });
    } else {
      await adminPage.waitForSelector('.wallet-bills-dialog table tbody tr');
    }

    const adminListCheck = await adminPage.evaluate(() => {
      const text = document.querySelector('.wallet-bills-dialog').innerText;
      const amberTag = [...document.querySelectorAll('.semi-tag')].find((el) =>
        el.textContent.includes(
          '*研发和技术服务*人工智能大模型推理算力与分布式技术服务费',
        ),
      );
      const tagRect = amberTag?.getBoundingClientRect();
      const parentRect = amberTag?.parentElement?.getBoundingClientRect();
      const tagContent =
        amberTag?.querySelector('.semi-tag-content') || amberTag;
      const tagNotTruncated =
        Boolean(tagContent) &&
        tagContent.scrollWidth <= tagContent.clientWidth + 1 &&
        getComputedStyle(tagContent).whiteSpace === 'normal';
      return {
        hasCategoryTag: Boolean(amberTag),
        tagFitsParent:
          Boolean(tagRect && parentRect) &&
          tagRect.width <= parentRect.width + 1,
        tagNotTruncated,
        hasUserRemark: text.includes(
          '用户备注：客户财务要求附采购合同编号 HT-2026-089',
        ),
        hasAdminRemark: text.includes(
          '管理员备注：已核验打款水单与一般纳税人资质，请按研发技术服务开具',
        ),
      };
    });
    assert.equal(adminListCheck.hasCategoryTag, true);
    assert.equal(adminListCheck.tagFitsParent, true);
    assert.equal(adminListCheck.tagNotTruncated, true);
    assert.equal(adminListCheck.hasUserRemark, true);
    assert.equal(adminListCheck.hasAdminRemark, true);

    await assertNoHorizontalOverflow(adminPage, `${vp.name} admin-review`);
    await saveShot(adminPage, `${vp.name}-admin-review.png`);

    // Verify buildInvoiceTitleCopyText: new record has '开票类目：', legacy empty record omits it
    await adminPage.evaluate(() => {
      window.__copiedTexts = [];
      const copyTriggers = [
        ...document.querySelectorAll(
          '.wallet-bills-dialog .semi-typography-action-copy-icon [role="button"]',
        ),
      ];
      for (const trigger of copyTriggers) {
        trigger.click();
      }
    });
    await adminPage.waitForFunction(() => window.__copiedTexts.length >= 2);
    const copiedTexts = await adminPage.evaluate(() => window.__copiedTexts);
    const newRecordCopy = copiedTexts.find((txt) =>
      txt.includes('上海智算未来人工智能科技研发有限公司'),
    );
    const legacyRecordCopy = copiedTexts.find((txt) =>
      txt.includes('杭州旧版存量科技有限公司'),
    );
    assert.ok(
      newRecordCopy?.includes(
        '开票类目：*研发和技术服务*人工智能大模型推理算力与分布式技术服务费',
      ),
    );
    assert.ok(legacyRecordCopy && !legacyRecordCopy.includes('开票类目：'));

    // Open Detail Modal for new record (#501)
    await adminPage.evaluate(() => {
      const btns = [
        ...document.querySelectorAll('.wallet-bills-dialog button'),
      ].filter((b) => b.textContent.trim() === '详情');
      btns[0].click();
    });
    await adminPage.waitForSelector('.invoice-detail-modal');
    const detail501Text = await adminPage.$eval(
      '.invoice-detail-modal',
      (el) => el.innerText,
    );
    assert.ok(detail501Text.includes('开票类目'));
    assert.ok(
      detail501Text.includes(
        '*研发和技术服务*人工智能大模型推理算力与分布式技术服务费',
      ),
    );
    await adminPage.evaluate(() => {
      const card = [
        ...document.querySelectorAll('.invoice-detail-modal .rounded-lg'),
      ].find((el) => el.firstElementChild?.textContent?.trim() === '开票类目');
      card?.setAttribute('data-testid', 'invoice-detail-category-card');
    });
    await assertNoHorizontalOverflow(adminPage, `${vp.name} detail-modal-501`);
    await saveShot(
      adminPage,
      `${vp.name}-detail-modal.png`,
      vp.mobile ? '[data-testid="invoice-detail-category-card"]' : '',
    );

    await clickButton(adminPage, '关闭', '.invoice-detail-modal');
    await adminPage.waitForFunction(
      () => !document.querySelector('.invoice-detail-modal'),
    );

    // Open Detail Modal for historical empty record (#502) -> verify '-' compatibility
    await adminPage.evaluate(() => {
      const btns = [
        ...document.querySelectorAll('.wallet-bills-dialog button'),
      ].filter((b) => b.textContent.trim() === '详情');
      btns[1].click();
    });
    await adminPage.waitForSelector('.invoice-detail-modal');
    const legacyCategoryValue = await adminPage.evaluate(() => {
      const cards = [
        ...document.querySelectorAll('.invoice-detail-modal .rounded-lg'),
      ];
      const card = cards.find(
        (el) => el.firstElementChild?.textContent?.trim() === '开票类目',
      );
      return card ? card.innerText.replace('开票类目', '').trim() : '';
    });
    assert.equal(legacyCategoryValue, '-');
    await adminPage.close();

    // 3b. Regular User InvoicesTab View (remark column separated)
    const userPage = await openFixturePage({
      view: 'review',
      role: 1,
      viewport: { width: vp.width, height: vp.height },
    });
    if (vp.mobile) {
      await userPage.waitForSelector('.payment-records-mobile details');
      await userPage.evaluate(() => {
        document
          .querySelectorAll('.payment-records-mobile details')
          .forEach((d) => (d.open = true));
      });
    } else {
      await userPage.waitForSelector('.wallet-bills-dialog table tbody tr');
    }
    const userListText = await userPage.$eval(
      '.wallet-bills-dialog',
      (el) => el.innerText,
    );
    assert.ok(
      userListText.includes('用户备注：客户财务要求附采购合同编号 HT-2026-089'),
    );
    assert.ok(
      userListText.includes(
        '管理员备注：已核验打款水单与一般纳税人资质，请按研发技术服务开具',
      ),
    );
    await assertNoHorizontalOverflow(userPage, `${vp.name} user-invoices-list`);
    await userPage.close();
  }

  // =========================================================================
  // SCENARIO 4: SettingsCreditLimit (Operation Settings + Immediate Cache/Context Sync)
  // =========================================================================
  for (const vp of VIEWPORTS) {
    const settingsPage = await openFixturePage({
      view: 'settings',
      role: 100,
      viewport: { width: vp.width, height: vp.height },
    });
    await settingsPage.waitForSelector('textarea');

    // 4a. Empty options save is blocked without PUT /api/option/
    await setInputValue(settingsPage, 'textarea', '   \n\u0085  ');
    await clickButton(settingsPage, '保存额度设置');
    await settingsPage.waitForFunction(() =>
      document.body.innerText.includes('开票类目至少需要保留 1 项'),
    );
    assert.equal(
      await settingsPage.evaluate(
        () => window.__calls.filter((c) => c.method === 'PUT').length,
      ),
      0,
    );

    // 4b. '恢复默认类目' button restores the 3 default lines
    await clickButton(settingsPage, '恢复默认类目');
    const restoredValue = await settingsPage.$eval(
      'textarea',
      (el) => el.value,
    );
    assert.equal(
      restoredValue,
      [
        '*生产生活服务*技术服务费',
        '*生产生活服务*信息技术服务费',
        '*生产生活服务*软件服务费',
      ].join('\n'),
    );

    // 4c. REGRESSION P2-4: PUT /api/option/ succeeds + secondary GET /api/status FAILS ->
    // localStorage.status AND StatusContext STILL immediately update with parsed.options!
    await settingsPage.evaluate(() => {
      window.__statusMode = 'fail';
      window.__calls = [];
    });
    await setInputValue(
      settingsPage,
      'textarea',
      '\u0085  *生产生活服务*技术服务费  \n\n*研发和技术服务*直写缓存算力服务费\n*生产生活服务*技术服务费\n',
    );
    await clickButton(settingsPage, '保存额度设置');
    await settingsPage.waitForFunction(
      () =>
        window.__calls.some(
          (c) =>
            c.method === 'PUT' &&
            c.url === '/api/option/' &&
            c.body?.key === 'InvoiceContentOptions',
        ) &&
        window.__calls.some(
          (c) => c.method === 'GET' && c.url === '/api/status',
        ),
    );
    const putPassGetFailCheck = await settingsPage.evaluate(() => ({
      localStatus: JSON.parse(localStorage.getItem('status') || '{}'),
      contextStatus: window.__statusContextSnapshot,
    }));
    assert.equal(putPassGetFailCheck.localStatus.system_name, 'Meta API');
    assert.deepEqual(putPassGetFailCheck.localStatus.invoice_content_options, [
      '*生产生活服务*技术服务费',
      '*研发和技术服务*直写缓存算力服务费',
    ]);
    assert.deepEqual(
      putPassGetFailCheck.contextStatus?.invoice_content_options,
      ['*生产生活服务*技术服务费', '*研发和技术服务*直写缓存算力服务费'],
    );

    // 4c-2. ROUND 2 REGRESSION 4 [P2 · 原项 4]:
    // Simultaneously modify InvoiceContentOptions AND QuotaForNewUser;
    // InvoiceContentOptions PUT succeeds while QuotaForNewUser PUT is in-flight & then FAILS ->
    // localStorage.status & StatusContext MUST update immediately upon InvoiceContentOptions PUT success,
    // and failed QuotaForNewUser input MUST report error & preserve unsaved input!
    await settingsPage.evaluate(() => {
      window.__statusMode = 'fail';
      window.__deferOptionPutKeys = ['QuotaForNewUser'];
      window.__pendingOptionPutQueue = [];
      window.__calls = [];
    });
    await setInputValue(
      settingsPage,
      'textarea',
      '*生产生活服务*技术服务费\n*研发和技术服务*并发部分失败仍即时生效类目费',
    );
    await realPasteOrTypeText(settingsPage, 'input#QuotaForNewUser', '50000');
    await settingsPage.$eval('input#QuotaForNewUser', (el) => el.blur());
    await clickButton(settingsPage, '保存额度设置');

    // Wait until InvoiceContentOptions PUT has synced cache & StatusContext WHILE QuotaForNewUser PUT is STILL suspended in-flight!
    await settingsPage.waitForFunction(() => {
      const localOpts =
        JSON.parse(localStorage.getItem('status') || '{}')
          .invoice_content_options || [];
      const ctxOpts =
        window.__statusContextSnapshot?.invoice_content_options || [];
      return (
        window.__pendingOptionPutQueue.length === 1 &&
        localOpts.includes('*研发和技术服务*并发部分失败仍即时生效类目费') &&
        ctxOpts.includes('*研发和技术服务*并发部分失败仍即时生效类目费')
      );
    });

    // Assert WHILE QuotaForNewUser PUT is STILL IN-FLIGHT: cache & StatusContext are ALREADY updated!
    const whileInFlightState = await settingsPage.evaluate(() => ({
      localOptions: JSON.parse(localStorage.getItem('status') || '{}')
        .invoice_content_options,
      contextOptions:
        window.__statusContextSnapshot?.invoice_content_options || null,
    }));
    assert.deepEqual(whileInFlightState.localOptions, [
      '*生产生活服务*技术服务费',
      '*研发和技术服务*并发部分失败仍即时生效类目费',
    ]);
    assert.deepEqual(whileInFlightState.contextOptions, [
      '*生产生活服务*技术服务费',
      '*研发和技术服务*并发部分失败仍即时生效类目费',
    ]);

    // Now make QuotaForNewUser PUT FAIL -> error Toast shown, input preserved, cache & StatusContext remain updated!
    await settingsPage.evaluate(() => {
      const pending = window.__pendingOptionPutQueue.shift();
      pending?.resolve({
        data: {
          success: false,
          message: '新用户初始额度保存失败',
        },
      });
    });
    await settingsPage.waitForFunction(() =>
      document.body.innerText.includes('新用户初始额度保存失败'),
    );

    const afterPartialFailState = await settingsPage.evaluate(() => ({
      localOptions: JSON.parse(localStorage.getItem('status') || '{}')
        .invoice_content_options,
      contextOptions:
        window.__statusContextSnapshot?.invoice_content_options || null,
      quotaInputVal: document.querySelector('input#QuotaForNewUser')?.value,
    }));
    assert.deepEqual(afterPartialFailState.localOptions, [
      '*生产生活服务*技术服务费',
      '*研发和技术服务*并发部分失败仍即时生效类目费',
    ]);
    assert.deepEqual(afterPartialFailState.contextOptions, [
      '*生产生活服务*技术服务费',
      '*研发和技术服务*并发部分失败仍即时生效类目费',
    ]);
    assert.equal(afterPartialFailState.quotaInputVal, '50000');

    // Clear defer/fail mock flags so 4d saves all fields cleanly
    await settingsPage.evaluate(() => {
      window.__deferOptionPutKeys = [];
      window.__failOptionPutKeys = [];
    });
    await closeAllToasts(settingsPage);

    // 4d. Normal save with GET /api/status succeeding + desktop screenshot
    await settingsPage.evaluate(() => {
      window.__statusMode = 'immediate';
      window.__calls = [];
    });
    await setInputValue(
      settingsPage,
      'textarea',
      '  *生产生活服务*技术服务费  \n\n*生产生活服务*信息技术服务费\n*生产生活服务*软件服务费\n*研发和技术服务*算力技术服务费\n*生产生活服务*技术服务费  \n',
    );
    await clickButton(settingsPage, '保存额度设置');
    await settingsPage.waitForFunction(
      () =>
        window.__calls.some(
          (c) =>
            c.method === 'PUT' &&
            c.url === '/api/option/' &&
            c.body?.key === 'InvoiceContentOptions',
        ) &&
        window.__calls.some(
          (c) => c.method === 'GET' && c.url === '/api/status',
        ),
    );

    const putCall = await settingsPage.evaluate(() =>
      window.__calls.find(
        (c) =>
          c.method === 'PUT' &&
          c.url === '/api/option/' &&
          c.body?.key === 'InvoiceContentOptions',
      ),
    );
    assert.equal(
      putCall.body.value,
      [
        '*生产生活服务*技术服务费',
        '*生产生活服务*信息技术服务费',
        '*生产生活服务*软件服务费',
        '*研发和技术服务*算力技术服务费',
      ].join('\n'),
    );

    const updatedLocalStatus = await settingsPage.evaluate(() =>
      JSON.parse(localStorage.getItem('status') || '{}'),
    );
    assert.deepEqual(updatedLocalStatus.invoice_content_options, [
      '*生产生活服务*技术服务费',
      '*生产生活服务*信息技术服务费',
      '*生产生活服务*软件服务费',
      '*研发和技术服务*算力技术服务费',
    ]);

    await assertNoHorizontalOverflow(settingsPage, `${vp.name} settings`);
    if (!vp.mobile) {
      await saveShot(settingsPage, 'desktop-1440-settings.png');
    }
    await settingsPage.close();
  }

  // =========================================================================
  // ROUND 2 REGRESSION 5 [P2 · 原项 5]:
  // Real PageLayout & PublicHomeShell page-level delayed GET /api/status
  // MUST NOT overwrite newer localStorage.status, StatusContext, or an
  // already-open InvoiceApplyModal dropdown!
  // =========================================================================
  for (const vp of VIEWPORTS) {
    // 5a. Real PageLayout mount-time GET /api/status arrives LATE after modal/cross-tab updated status
    const layoutPage = await openFixturePage({
      view: 'layout-race',
      role: 1,
      viewport: { width: vp.width, height: vp.height },
      extraQuery: '&deferStatus=1',
      initialStatusOptions: ['*初始缓存*技术服务费', '*初始缓存*软件服务费'],
    });
    await layoutPage.waitForFunction(
      () => window.__pendingStatusQueue.length >= 1,
    );

    // Open InvoiceApplyModal -> fires modal-level GET /api/status (queue index 1)
    await clickButton(layoutPage, '申请发票');
    await layoutPage.waitForSelector('[data-testid="invoice-content-select"]');
    await layoutPage.waitForFunction(
      () => window.__pendingStatusQueue.length === 2,
    );

    // Resolve modal-level GET /api/status (index 1) FIRST with new categories,
    // AND simulate another tab writing an even newer snapshot into localStorage.status!
    await layoutPage.evaluate(() => {
      window.__resolveStatusAt(1, [
        '*最新生效*智算算力服务费',
        '*最新生效*企业软件服务费',
      ]);
    });
    await layoutPage.waitForFunction(
      () =>
        document
          .querySelector('[data-testid="invoice-content-select"]')
          ?.textContent?.trim() === '*最新生效*智算算力服务费',
    );

    // Expand the InvoiceApplyModal dropdown so it is actively open when PageLayout's late response arrives
    await layoutPage.$eval('[data-testid="invoice-content-select"]', (el) =>
      el.click(),
    );
    await layoutPage.waitForSelector('[role="option"]');

    // Now release PageLayout's mount-time GET /api/status (index 0) LATE with STALE categories!
    await layoutPage.evaluate(() => {
      window.__resolveStatusAt(0, ['*PageLayout迟到旧响应*旧技术服务费']);
    });
    await new Promise((r) => setTimeout(r, 150));

    const layoutRaceCheck = await layoutPage.evaluate(() => {
      const stored = JSON.parse(localStorage.getItem('status') || '{}');
      const selectText = document
        .querySelector('[data-testid="invoice-content-select"]')
        ?.textContent?.trim();
      const openDropdownOptions = [
        ...document.querySelectorAll('[role="option"]'),
      ].map((o) => o.textContent.trim());
      return {
        storedOptions: stored.invoice_content_options,
        contextOptions:
          window.__statusContextSnapshot?.invoice_content_options || null,
        selectText,
        openDropdownOptions,
      };
    });
    assert.deepEqual(layoutRaceCheck.storedOptions, [
      '*最新生效*智算算力服务费',
      '*最新生效*企业软件服务费',
    ]);
    assert.deepEqual(layoutRaceCheck.contextOptions, [
      '*最新生效*智算算力服务费',
      '*最新生效*企业软件服务费',
    ]);
    assert.equal(layoutRaceCheck.selectText, '*最新生效*智算算力服务费');
    assert.deepEqual(layoutRaceCheck.openDropdownOptions, [
      '*最新生效*智算算力服务费',
      '*最新生效*企业软件服务费',
    ]);
    await layoutPage.close();

    // 5b. Real PublicHomeShell mount-time GET /api/status arrives LATE after cross-tab localStorage update
    const publicPage = await openFixturePage({
      view: 'public-shell-race',
      role: 1,
      viewport: { width: vp.width, height: vp.height },
      extraQuery: '&deferStatus=1',
      initialStatusOptions: ['*公共壳层初始*旧服务费'],
    });
    await publicPage.waitForFunction(
      () => window.__pendingStatusQueue.length >= 1,
    );

    // Another tab updates shared localStorage.status while PublicHomeShell's GET /api/status is in-flight
    await publicPage.evaluate(() => {
      localStorage.setItem(
        'status',
        JSON.stringify({
          _qn: 'new-api',
          system_name: 'Meta API',
          setup: true,
          quota_per_unit: 500000,
          price: 1,
          invoice_service_fee_rate: 0,
          invoice_content_options: [
            '*公共壳层跨页最新*算力技术服务费',
            '*公共壳层跨页最新*软件平台服务费',
          ],
        }),
      );
    });

    // Release PublicHomeShell's stale mount-time GET /api/status
    await publicPage.evaluate(() => {
      window.__resolveStatusAt(0, ['*PublicHomeShell迟到旧响应*旧服务费']);
    });
    await new Promise((r) => setTimeout(r, 150));

    const publicRaceCheck = await publicPage.evaluate(() => ({
      storedOptions: JSON.parse(localStorage.getItem('status') || '{}')
        .invoice_content_options,
      contextOptions:
        window.__statusContextSnapshot?.invoice_content_options || null,
    }));
    assert.deepEqual(publicRaceCheck.storedOptions, [
      '*公共壳层跨页最新*算力技术服务费',
      '*公共壳层跨页最新*软件平台服务费',
    ]);
    assert.deepEqual(publicRaceCheck.contextOptions, [
      '*公共壳层跨页最新*算力技术服务费',
      '*公共壳层跨页最新*软件平台服务费',
    ]);
    await publicPage.close();
  }

  const semiDevWarnings = consoleErrors.filter(
    (msg) =>
      msg.startsWith('Warning: findDOMNode is deprecated') ||
      msg.startsWith('Warning: ReactDOM.render is no longer supported') ||
      (msg.startsWith('Warning: unmountComponentAtNode is deprecated') &&
        msg.includes('@douyinfe_semi-ui')) ||
      (msg.startsWith(
        'Warning: An update (setState, replaceState, or forceUpdate) was scheduled from inside an update function',
      ) &&
        msg.includes('@douyinfe_semi-ui')),
  );
  const expectedShowErrorLogs = consoleErrors.filter(
    (msg) =>
      msg === '开票类目至少需要保留 1 项' || msg === '新用户初始额度保存失败',
  );
  const unexpectedConsoleErrors = consoleErrors.filter(
    (msg) =>
      !semiDevWarnings.includes(msg) && !expectedShowErrorLogs.includes(msg),
  );
  console.log(
    `JS pageerror: ${pageErrors.length}; unexpected console.error: ${unexpectedConsoleErrors.length}; expected showError validation logs: ${expectedShowErrorLogs.length}; Semi dev-only React warnings: ${semiDevWarnings.length}`,
  );
  assert.deepEqual(pageErrors, []);
  assert.deepEqual(unexpectedConsoleErrors, []);
  console.log(
    'PASS: desktop 1440x900 & mobile 390x844 invoice content options, P1 deactivated-option protection, 128-rune/U+FEFF parity, in-flight status dedupe & retry, PUT immediate cache/context sync, cross-tab stale guard, unified ticket link, and cancel draft reset verified.',
  );
} finally {
  await browser?.close();
  await server?.close();
  await rm(fixtureDir, { recursive: true, force: true });
}
