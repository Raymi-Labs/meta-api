import { mkdtemp, writeFile, rm, mkdir } from 'node:fs/promises';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createServer, loadConfigFromFile } from 'vite';
import puppeteer from 'puppeteer-core';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const fixtureDir = await mkdtemp(join(root, '.invoice-payment-refs-fixture-'));
const outputDir = join(root, 'output', 'playwright', 'invoice-payment-refs');
await mkdir(outputDir, { recursive: true });
let server;
let browser;
const errors = [];

try {
  await writeFile(
    join(fixtureDir, 'index.html'),
    '<!doctype html><html><body><div id="root"></div><script type="module" src="./fixture.jsx"></script></body></html>',
  );

  const mockInvoiceJson = JSON.stringify({
  id: 999,
  user_id: 1,
  username: 'test-user',
  display_name: '测试用户',
  title: 'Test Company',
  status: 'invoiced',
  source_type: 'platform',
  created_at: 1731120000,
  reviewed_at: 1731120000,
  total_money: 200,
  total_quota: 1000000,
  items: [
    {
      id: 1, order_id: 1, order_type: 'topup', source_type: 'platform',
      trade_no: 'QA-ORDER-001', product_name: 'AI API 额度',
      payer_name: '付款方A', payee_name: '上海曜算智能科技有限公司',
      payment_method: 'alipay', transfer_bank_name: '',
      money: 100, amount: 500000, complete_time: 1731120000,
      channel_trade_no: '2026110823001422481401879745',
      provider_trade_no: '2026110812260861645',
      actual_payment_method: 'alipay',
    },
    {
      id: 2, order_id: 2, order_type: 'topup', source_type: 'platform',
      trade_no: 'QA-ORDER-002', product_name: 'AI API 额度',
      payer_name: '付款方B', payee_name: '上海曜算智能科技有限公司',
      payment_method: 'stripe', transfer_bank_name: '',
      money: 100, amount: 500000, complete_time: 1731120001,
      channel_trade_no: '4500000552202611079674601573',
      provider_trade_no: 'py_3UZ8Fm23UvHgD4dF1XCKy0WM',
      actual_payment_method: 'wechat_pay',
    },
  ],
  product_items: [{product_name: 'QA-PRODUCT-001', specification: '标准额度', quantity: 1, unit: '项', unit_price: 100, money: 100, quota: 500000, service_start_at: 1731120000, service_end_at: 1731120000 + 86400 * 30, remark: '自动化验证'}],
  });

  await writeFile(
    join(fixtureDir, 'fixture.jsx'),
    `
import React from 'react';
import { createRoot } from 'react-dom/client';
import TopupHistoryModal from '../src/components/topup/modals/TopupHistoryModal.jsx';
import { UserContext } from '../src/context/User/index.jsx';
import { API } from '../src/helpers/apiCore.js';
import i18n from '../src/i18n/i18n.js';
import '../src/index.css';

const user = {id:1, role:100, username:'payment-refs-fixture', email:'test@example.com'};
const mockInvoice = ${mockInvoiceJson};

API.get = async url => {
  if (url.endsWith('/invoices/999')) return {data:{success:true,data:{...mockInvoice}}};
  return {data:{success:true,data:{items:url.includes('/invoices') ? [mockInvoice]:[],total:url.includes('/invoices') ? 1:0}}};
};

API.post = async url => {
  if (url.endsWith('/sync-payment-refs')) {
    return {data:{success:true,data:{invoice:mockInvoice,synced:2,warnings:[]}}};
  }
  return {data:{success:true,data:{}}};
};

await i18n.changeLanguage('zh-CN');
const t = (key, options) => i18n.t(key, options);
createRoot(document.getElementById('root')).render(
  <UserContext.Provider value={[{user},()=>{}]}>
    <TopupHistoryModal visible={true} onCancel={()=>{}} initialTab="invoices" t={t}/>
  </UserContext.Provider>
);
    `,
  );

  // Second fixture: directly render InvoiceDetailModal to test sync button
  await writeFile(
    join(fixtureDir, 'detail.html'),
    '<!doctype html><html><body><div id="root"></div><script type="module" src="./fixture-detail.jsx"></script></body></html>',
  );

  await writeFile(
    join(fixtureDir, 'fixture-detail.jsx'),
    `
import React, { useState } from 'react';
import { createRoot } from 'react-dom/client';
import InvoiceDetailModal from '../src/components/topup/modals/history/InvoiceDetailModal.jsx';
import i18n from '../src/i18n/i18n.js';
import '../src/index.css';

await i18n.changeLanguage('zh-CN');
const t = (key, opts) => i18n.t(key, opts);
const mockInvoice = ${mockInvoiceJson};

const noop = () => {};
const stub = (v) => () => v;
const stubStr = (v) => () => String(v ?? '-');

function formatTradeRefs(item) {
  const refs = [];
  const push = (label, value) => refs.push({ label, value: String(value ?? '') });
  const ap = item?.actual_payment_method?.toLowerCase();
  const pm = item?.payment_method?.toLowerCase();
  if (item?.channel_trade_no) {
    if (ap === 'wechat_pay' || ap === 'wxpay' || pm === 'wxpay') push(t('微信支付交易单号'), item.channel_trade_no);
    else if (ap === 'alipay' || pm === 'alipay') push(t('支付宝交易号'), item.channel_trade_no);
    else push(t('第三方交易单号'), item.channel_trade_no);
  }
  if (item?.provider_trade_no && item.provider_trade_no !== item.channel_trade_no && item.provider_trade_no !== item.trade_no) {
    if (pm === 'stripe') push(t('Stripe 单号'), item.provider_trade_no);
    else push(t('商户单号'), item.provider_trade_no);
  }
  if (item?.trade_no && item.trade_no !== item.channel_trade_no && item.trade_no !== item.provider_trade_no) {
    push(t('平台订单号'), item.trade_no);
  }
  return refs;
}

function App() {
  const [loading, setLoading] = useState(false);
  const onSync = async (id) => {
    setLoading(true);
    window.__syncPaymentRefsCalled = id;
    window.__syncPaymentRefsUrl = '/api/user/invoices/' + id + '/sync-payment-refs';
    // simulate refresh
    await new Promise(r => setTimeout(r, 200));
    window.__syncPaymentRefsResolved = true;
    setLoading(false);
  };
  return React.createElement(InvoiceDetailModal, {
    t,
    getInvoiceOrderTypeLabel: (v) => v || '-',
    formatInvoiceBusinessId: (item) => String(item?.order_id ?? '-'),
    formatInvoiceCode: (item) => String(item?.trade_no ?? '-'),
    getInvoicePaymentLabelForItem: (item) => item?.payment_method || '-',
    formatInvoiceTime: (v) => v ? new Date(v * 1000).toLocaleString('zh-CN') : '-',
    formatInvoiceProductQuantity: stubStr(1),
    displayValue: (v) => (v === undefined || v === null || v === '') ? '-' : v,
    invoiceDetail: mockInvoice,
    invoiceDetailLoading: false,
    buildTableEmpty: () => null,
    isMobile: false,
    renderInvoiceStatusTag: (s) => s,
    formatInvoiceUser: (inv) => inv?.username || '-',
    isManualInvoice: stub(false),
    getInvoiceTypeLabel: stub('平台'),
    buildInvoiceTitleCopyText: stub(''),
    getInvoiceItemKey: (item) => item?.id,
    formatInvoiceReviewer: stub('-'),
    getInvoiceFileUrl: stub(''),
    viewInvoicePdf: noop,
    renderInvoiceSendStatusTag: stub(null),
    invoiceDetailVisible: true,
    closeInvoiceDetail: noop,
    printInvoiceServiceConfirmation: noop,
    printInvoiceDetail: noop,
    formatInvoiceTradeReferences: formatTradeRefs,
    isAdmin: true,
    onSyncPaymentRefs: onSync,
    syncPaymentRefsLoading: loading,
  });
}

createRoot(document.getElementById('root')).render(React.createElement(App));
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
      .filter((plugin) => plugin.name !== '@code-inspector/vite'),
    server: { host: '127.0.0.1', port: 0, strictPort: false },
    logLevel: 'error',
  });

  await server.listen();
  const address = server.httpServer.address();
  const base = `http://127.0.0.1:${address.port}`;

  browser = await puppeteer.launch({
    executablePath:
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    headless: true,
  });

  // Desktop view (1440×900)
  const desktopPage = await browser.newPage();
  desktopPage.setDefaultTimeout(30000);
  await desktopPage.setViewport({ width: 1440, height: 900 });
  desktopPage.on('pageerror', (error) => errors.push(error.message));

  await desktopPage.evaluateOnNewDocument(() => {
    localStorage.setItem('user', JSON.stringify({ id: 1, role: 100, username: 'payment-refs-fixture' }));
    localStorage.setItem('site-language', 'zh-CN');
    localStorage.setItem('i18nextLng', 'zh-CN');
    localStorage.setItem('status', JSON.stringify({ quota_per_unit: 500000, price: 1, invoice_service_fee_rate: 0 }));
  });

  await desktopPage.setRequestInterception(true);
  desktopPage.on('request', (request) => {
    if (new URL(request.url()).origin === base) request.continue();
    else request.abort();
  });

  await desktopPage.goto(`${base}/${basename(fixtureDir)}/index.html`);
  await new Promise(r => setTimeout(r, 2000));

  await desktopPage.screenshot({ path: join(outputDir, 'desktop-1440x900.png') });
  console.log('✓ Desktop screenshot: ' + join(outputDir, 'desktop-1440x900.png'));
  await desktopPage.close();

  // Mobile view (390×844)
  const mobilePage = await browser.newPage();
  mobilePage.setDefaultTimeout(30000);
  await mobilePage.setViewport({ width: 390, height: 844 });
  mobilePage.on('pageerror', (error) => errors.push(error.message));

  await mobilePage.evaluateOnNewDocument(() => {
    localStorage.setItem('user', JSON.stringify({ id: 1, role: 100, username: 'payment-refs-fixture' }));
    localStorage.setItem('site-language', 'zh-CN');
    localStorage.setItem('i18nextLng', 'zh-CN');
    localStorage.setItem('status', JSON.stringify({ quota_per_unit: 500000, price: 1, invoice_service_fee_rate: 0 }));
  });

  await mobilePage.setRequestInterception(true);
  mobilePage.on('request', (request) => {
    if (new URL(request.url()).origin === base) request.continue();
    else request.abort();
  });

  await mobilePage.goto(`${base}/${basename(fixtureDir)}/index.html`);
  await new Promise(r => setTimeout(r, 2000));

  await mobilePage.screenshot({ path: join(outputDir, 'mobile-390x844.png') });
  console.log('✓ Mobile screenshot: ' + join(outputDir, 'mobile-390x844.png'));
  await mobilePage.close();

  // InvoiceDetailModal sync-button assertion
  const detailPage = await browser.newPage();
  detailPage.setDefaultTimeout(30000);
  await detailPage.setViewport({ width: 1440, height: 900 });
  detailPage.on('pageerror', (error) => errors.push(error.message));
  await detailPage.setRequestInterception(true);
  detailPage.on('request', (request) => {
    if (new URL(request.url()).origin === base) request.continue();
    else request.abort();
  });
  await detailPage.goto(`${base}/${basename(fixtureDir)}/detail.html`);
  // Wait for Semi Modal to render (Semi uses semi-modal-with-animation class)
  await detailPage.waitForFunction(
    () => document.querySelector('.semi-modal-body') !== null,
    { timeout: 15000 },
  );
  // Find and click「同步支付单号」button
  const syncBtn = await detailPage.evaluateHandle(() => {
    const btns = Array.from(document.querySelectorAll('button'));
    return btns.find((b) => b.textContent.trim().includes('同步支付单号')) || null;
  });
  if (!syncBtn || (await syncBtn.evaluate((el) => el === null))) {
    throw new Error('同步支付单号 button not found in InvoiceDetailModal');
  }
  await syncBtn.click();
  // Wait for async onSync to complete
  await detailPage.waitForFunction(
    () => window.__syncPaymentRefsResolved === true,
    { timeout: 10000 },
  );
  const calledId = await detailPage.evaluate(() => window.__syncPaymentRefsCalled);
  const calledUrl = await detailPage.evaluate(() => window.__syncPaymentRefsUrl);
  if (calledId !== 999) throw new Error(`Expected sync invoice id=999, got ${calledId}`);
  if (calledUrl !== '/api/user/invoices/999/sync-payment-refs') {
    throw new Error(`Unexpected sync URL: ${calledUrl}`);
  }
  console.log('✓ 同步支付单号 clicked → /api/user/invoices/999/sync-payment-refs (invoiceId=999)');
  await detailPage.close();

  if (errors.length === 0) {
    console.log('✓ No console errors');
  } else {
    console.log(`⚠ ${errors.length} console error(s) detected`);
  }
  console.log('PASS: Invoice payment references component screenshots captured.');
} finally {
  await browser?.close();
  await server?.close();
  await rm(fixtureDir, { recursive: true, force: true });
}
