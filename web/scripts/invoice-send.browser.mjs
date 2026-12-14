import assert from 'node:assert/strict';
import { mkdir, mkdtemp, writeFile, rm } from 'node:fs/promises';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createServer, loadConfigFromFile } from 'vite';
import puppeteer from 'puppeteer-core';

// Mount the real component, stub only API I/O. This test never sends email.
const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const fixtureDir = await mkdtemp(join(root, '.invoice-send-fixture-'));
const screenshotDir = process.env.INVOICE_SEND_SCREENSHOT_DIR || '';
let server;
let browser;
const errors = [];
const consoleErrors = [];
try {
  await writeFile(
    join(fixtureDir, 'index.html'),
    '<!doctype html><html><head><meta name="viewport" content="width=device-width, initial-scale=1"></head><body><div id="root"></div><script type="module" src="./fixture.jsx"></script></body></html>',
  );
  await writeFile(
    join(fixtureDir, 'invoice.pdf'),
    '%PDF-1.4\n% original issued invoice fixture\n%%EOF',
  );
  await writeFile(
    join(fixtureDir, 'manual-detail.pdf'),
    '%PDF-1.4\n% manual detail bill\n%%EOF',
  );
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
const scenario = new URLSearchParams(location.search).get('scenario');
const user = {id:1, role:100, username:'invoice-fixture'};
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const makeRecord = (id, extra = {}) => ({id,user_id:7,username:'test-user',title:'PDF 流程测试',email:'fixture@example.invalid',
status:'pending',invoice_type:'enterprise',invoice_file_name:'',detail_bill_file_name:'',service_confirmation_file_name:'',
need_detail_bill:true,need_service_confirmation:true,total_money:100,total_quota:500000,
created_at:1793060000,items:[{id:id*10,order_id:id,order_type:'topup',trade_no:'fixture-order-'+id,money:100,quota:500000,complete_time:1793060000}],
product_items:[{product_name:'AI API',quantity:1,unit:'项',unit_price:100,money:100,quota:500000}],...extra});
const records = new Map();
window.__setInvoiceReceipt = (id, receipt) => Object.assign(records.get(id), receipt);
const invoiced = {status:'invoiced',invoice_file_name:'invoice.pdf',detail_bill_file_name:'saved-detail.pdf',service_confirmation_file_name:'saved-service.pdf',invoice_sent_to:'fixture@example.invalid',reviewed_at:1793070000};
if (scenario === 'resend') records.set(42, makeRecord(42, {...invoiced, invoice_send_status:'sent'}));
else if (scenario === 'unknown') records.set(42, makeRecord(42, {...invoiced, invoice_send_status:'unknown', invoice_send_error:'发票邮件结果未知，请核实后再重发'}));
else records.set(42, makeRecord(42));
if (['sequential','reopen','race'].includes(scenario)) records.set(43, makeRecord(43, {title:'第二张发票',email:'second@example.invalid'}));
if (scenario === 'lastpage') for (let id = 43; id <= 52; id += 1) records.set(id, makeRecord(id, {title:'待审核发票 '+id}));
const pendingFilter = ['sequential','lastpage','race'].includes(scenario);
window.__silentListDelays = scenario === 'race' ? [1500] : scenario === 'rowresend' ? [2500] : [];
if (scenario === 'layout') {
  records.set(42, makeRecord(42, {title:'上海某某超长名称人工智能科技研究与应用服务有限公司华东区域运营中心', tax_number:'91310000MA1FL0000X', display_name:'一个很长的显示名称用于测试折行'}));
  records.set(43, makeRecord(43, {...invoiced, title:'已开票示例企业', invoice_send_status:'failed', invoice_send_error:'邮件服务器拒绝接收发票邮件（SMTP 550）', admin_remark:'客户要求重新发送到财务邮箱，确认后处理'}));
  records.set(44, makeRecord(44, {...invoiced, title:'后台发送中的发票', invoice_send_status:'queued', invoice_url:'https://example.invalid/invoice/44'}));
}
window.__invoiceCalls = [];
window.__invoiceFail = scenario === 'failure';
window.__renderDelay = scenario === 'unchecked' ? 1500 : 30;
window.__detailDelay = {};
window.__pollPlan = {
  automatic: {42:[{invoice_send_status:'sending'},{invoice_send_status:'sent',invoice_sent_at:1793070100}]},
  failure: {42:[{invoice_send_status:'sent'}]},
  unchecked: {42:[{invoice_send_status:'sent'}]},
  manual: {42:[{invoice_send_status:'sent'}]},
  reopen: {43:[{invoice_send_status:'sent'}]},
  resend: {42:[{invoice_send_status:'failed',invoice_send_error:'SMTP 拒绝测试'}]},
  unknown: {42:[{invoice_send_status:'sent'}]},
  sequential: {42:[{invoice_send_status:'sending'},{invoice_send_status:'failed',invoice_send_error:'SMTP 拒绝测试'}],43:[{invoice_send_status:'sent'}]},
  lastpage: {52:[{invoice_send_status:'sent'}]},
  race: {42:[{invoice_send_status:'sent'}],43:[{invoice_send_status:'sent'}]},
  rowresend: {42:[{invoice_send_status:'failed',invoice_send_error:'SMTP 首轮失败'}]},
}[scenario] || {};
window.__submitResult = scenario === 'legacy' ? {invoice_send_status:'failed',invoice_send_error:'旧服务失败测试'} : {invoice_send_status:'queued'};
const flags = (options = {}) => ({skipGlobalLoading:Boolean(options.skipGlobalLoading),skipErrorHandler:Boolean(options.skipErrorHandler),disableDuplicate:Boolean(options.disableDuplicate)});
API.get = async (url, options) => {
  window.__invoiceCalls.push({method:'get',url,options:flags(options),at:performance.now()});
  const match = url.match(/\\/invoices\\/(\\d+)$/);
  if (match) {
    const id = Number(match[1]);
    if (window.__detailDelay[id]) await sleep(window.__detailDelay[id]);
    const record = records.get(id);
    const plan = window.__pollPlan[id];
    if (record.status === 'invoiced' && plan?.length) Object.assign(record, plan.shift());
    return {data:{success:true,data:{...record}}};
  }
  if (url.includes('/invoices')) {
    const query = new URLSearchParams(url.split('?')[1] || '');
    const page = Number(query.get('p') || 1);
    const pageSize = Number(query.get('page_size') || 10);
    const matched = [...records.values()].filter((record) => !pendingFilter || record.status === 'pending');
    const items = matched.slice((page - 1) * pageSize, page * pageSize).map((record) => ({...record}));
    if (options?.skipGlobalLoading && window.__silentListDelays.length) await sleep(window.__silentListDelays.shift());
    window.__invoiceCalls.push({method:'listed',url,at:performance.now()});
    return {data:{success:true,data:{items,total:matched.length}}};
  }
  return {data:{success:true,data:{items:[],total:0}}};
};
API.post = async (url, body, options = {}) => {
  const id = Number(url.match(/invoices\\/(\\d+)/)[1]);
  if (url.endsWith('/render-pdf')) {
    window.__invoiceCalls.push({method:'render',url,id,kind:body.kind,html:body.html,timeout:options.timeout,options:flags(options),at:performance.now()});
    await sleep(window.__renderDelay);
    window.__invoiceCalls.push({method:'rendered',id,kind:body.kind,at:performance.now()});
    if (window.__invoiceFail) return {data:new Blob([JSON.stringify({success:false,message:'自动生成失败测试'})],{type:'application/json'})};
    return {data:new Blob(['%PDF-1.4\\n'+body.kind+'-'+id],{type:'application/pdf'})};
  }
  const fields = {};
  if (body instanceof FormData) {
    for (const [key,value] of body.entries()) fields[key] = value instanceof File ? {name:value.name,type:value.type,text:await value.text()} : value;
  } else Object.assign(fields, body);
  window.__invoiceCalls.push({method:'submit',url,id,fields,options:flags(options),at:performance.now()});
  const record = records.get(id);
  if (url.endsWith('/reject')) {
    Object.assign(record, {status:'rejected',admin_remark:fields.admin_remark});
    return {data:{success:true,data:{...record,items:null}}};
  }
  Object.assign(record, {status:'invoiced',invoice_file_name:'invoice.pdf',invoice_sent_to:fields.invoice_sent_to || record.email,invoice_send_error:'',...window.__submitResult});
  if (scenario === 'sequential' && id === 42) window.__detailDelay[42] = 1200;
  if (scenario === 'rowresend' && url.endsWith('/resend-email')) window.__pollPlan[42] = [{invoice_send_status:'sending'},{invoice_send_status:'unknown',invoice_send_error:'发票邮件结果未知，请核实后再重发'}];
  return {data:{success:true,data:{...record,items:null,product_items:null}}};
};
await i18n.changeLanguage('zh-CN');
const t = (key, options) => i18n.t(key, options);
createRoot(document.getElementById('root')).render(<UserContext.Provider value={[{user},()=>{}]}><TopupHistoryModal visible={true} onCancel={()=>{}} initialTab="invoices" t={t}/></UserContext.Provider>);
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
    // The interactive inspector keeps a separate server alive after Vite closes.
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
  const load = async (scenario, viewport = { width: 1500, height: 1100 }) => {
    const page = await browser.newPage();
    page.setDefaultTimeout(30000);
    await page.setViewport(viewport);
    page.on('pageerror', (error) => errors.push(error.message));
    page.on('console', (message) => {
      if (message.type() === 'error') consoleErrors.push(message.text());
    });
    await page.evaluateOnNewDocument(() => {
      localStorage.setItem(
        'user',
        JSON.stringify({ id: 1, role: 100, username: 'invoice-fixture' }),
      );
      localStorage.setItem('site-language', 'zh-CN');
      localStorage.setItem('i18nextLng', 'zh-CN');
      localStorage.setItem('quota_per_unit', '500000');
      localStorage.setItem(
        'status',
        JSON.stringify({
          quota_per_unit: 500000,
          price: 1,
          invoice_service_fee_rate: 0,
        }),
      );
    });
    await page.setRequestInterception(true);
    page.on('request', (request) => {
      if (new URL(request.url()).origin === base) request.continue();
      else request.abort();
    });
    await page.goto(
      `${base}/${basename(fixtureDir)}/index.html?scenario=${scenario}`,
    );
    return page;
  };
  const open = async (scenario) => {
    const page = await load(scenario);
    await click(page, scenario === 'resend' ? '重新发送' : '通过');
    return page;
  };
  async function click(page, text, { scope = 'body', first = false } = {}) {
    await page.waitForFunction(
      (text, scope) =>
        [...document.querySelectorAll(`${scope} button`)].some(
          (button) => button.textContent.trim() === text && !button.disabled,
        ),
      {},
      text,
      scope,
    );
    await page.evaluate(
      (text, scope, first) => {
        const buttons = [
          ...document.querySelectorAll(`${scope} button`),
        ].filter(
          (button) => button.textContent.trim() === text && !button.disabled,
        );
        (first ? buttons[0] : buttons.at(-1)).click();
      },
      text,
      scope,
      first,
    );
  }
  const clickInRow = (page, id, text) =>
    click(page, text, { scope: `tr[data-row-key="${id}"]` });
  const upload = async (page, file = 'invoice.pdf', index = 0) => {
    await page.waitForSelector('.semi-modal-content input[type="file"]');
    const inputs = await page.$$('.semi-modal-content input[type="file"]');
    await inputs[index].uploadFile(join(fixtureDir, file));
  };
  const calls = (page) => page.evaluate(() => window.__invoiceCalls);
  const submits = async (page) =>
    (await calls(page)).filter((call) => call.method === 'submit');
  const waitSubmit = (page, count = 1) =>
    page.waitForFunction(
      (count) =>
        window.__invoiceCalls.filter((call) => call.method === 'submit')
          .length >= count,
      {},
      count,
    );
  const waitText = (page, text) =>
    page.waitForFunction(
      (text) => document.body.textContent.includes(text),
      {},
      text,
    );
  const reviewModalOpen = (page) =>
    page.evaluate(() =>
      [...document.querySelectorAll('.semi-modal-title')].some((title) =>
        title.textContent.includes('通过发票申请'),
      ),
    );
  const rowText = (page, id) =>
    page.$eval(`tr[data-row-key="${id}"]`, (row) => row.textContent);
  const listLoads = async (page) =>
    (await calls(page)).filter(
      (call) => call.method === 'get' && /\/invoices\?/.test(call.url),
    ).length;
  const settle = (page) =>
    page.waitForFunction(
      () => {
        const nodes = document.querySelectorAll(
          '.topup-history-modal .semi-modal-content',
        );
        return (
          nodes.length > 0 &&
          [...nodes].every(
            (node) =>
              Math.abs(node.getBoundingClientRect().width - node.offsetWidth) <
                0.5 && getComputedStyle(node).opacity === '1',
          )
        );
      },
      { polling: 100 },
    );
  const silentListCalls = async (page, after = 0) =>
    (await calls(page)).filter(
      (call) =>
        call.method === 'get' &&
        /\/invoices\?/.test(call.url) &&
        call.options.skipGlobalLoading &&
        call.at > after,
    );
  const waitSilentList = (page, after, count = 1) =>
    page.waitForFunction(
      (after, count) =>
        window.__invoiceCalls.filter(
          (call) =>
            call.method === 'get' &&
            /\/invoices\?/.test(call.url) &&
            call.options.skipGlobalLoading &&
            call.at > after,
        ).length >= count,
      {},
      after,
      count,
    );
  const rowIds = (page) =>
    page.$$eval('.semi-tabs-pane-active tr[data-row-key]', (rows) =>
      rows.map((row) => row.getAttribute('data-row-key')),
    );
  const paginationInfo = (page) =>
    page.$eval(
      '.semi-tabs-pane-active .semi-table-pagination-info',
      (node) => node.textContent,
    );
  const headerWidths = (page) =>
    page.$$eval(
      '.topup-history-modal .semi-tabs-pane-active .semi-table-thead th',
      (cells) =>
        cells.map((cell) => ({
          text: cell.textContent.trim(),
          width: Math.round(cell.getBoundingClientRect().width),
        })),
    );

  const automatic = await open('automatic');
  await automatic.waitForFunction(() =>
    window.__invoiceCalls.some((call) => call.method === 'render'),
  );
  await upload(automatic);
  await click(automatic, '确定');
  await waitSubmit(automatic);
  const autoCalls = await calls(automatic);
  const autoRenders = autoCalls.filter((call) => call.method === 'render');
  assert.deepEqual(
    autoRenders.map((call) => call.kind),
    ['detail_bill', 'service_confirmation'],
  );
  const autoSubmit = autoCalls.find((call) => call.method === 'submit');
  assert.ok(
    autoRenders.every((call) => call.at < autoSubmit.at),
    'PDF preparation starts when the approval dialog opens',
  );
  assert.equal(
    autoCalls.filter(
      (call) => call.method === 'get' && call.url.endsWith('/42'),
    ).length,
    1,
  );
  for (const call of autoRenders) {
    assert.match(call.html, /data:image\/png;base64,/);
    assert.match(call.html, /@page/);
    assert.equal(call.timeout, 60000);
    assert.equal(call.options.skipGlobalLoading, true);
  }
  assert.equal(autoSubmit.url, '/api/user/invoices/42/approve');
  assert.equal(autoSubmit.fields.invoice_file.name, 'invoice.pdf');
  assert.equal(
    autoSubmit.fields.detail_bill_file.text,
    '%PDF-1.4\ndetail_bill-42',
  );
  assert.equal(
    autoSubmit.fields.service_confirmation_file.text,
    '%PDF-1.4\nservice_confirmation-42',
  );
  assert.equal(autoSubmit.fields.send_email, 'true');
  assert.equal(autoSubmit.fields.send_detail_bill, 'true');
  assert.equal(autoSubmit.fields.send_service_confirmation, 'true');
  assert.equal(autoSubmit.fields.async_email, 'true');
  assert.equal(autoSubmit.fields.invoice_sent_to, 'fixture@example.invalid');
  await automatic.waitForFunction(
    () =>
      ![...document.querySelectorAll('.semi-modal-title')].some((title) =>
        title.textContent.includes('通过发票申请'),
      ),
  );
  assert.match(await rowText(automatic, 42), /排队中|发送中/);
  await waitSilentList(automatic, autoSubmit.at);
  const loadsBeforeReceipt = await listLoads(automatic);
  await automatic.waitForFunction(() =>
    document
      .querySelector('tr[data-row-key="42"]')
      ?.textContent.includes('已发送'),
  );
  assert.equal(await listLoads(automatic), loadsBeforeReceipt);
  const pollCalls = (await calls(automatic)).filter(
    (call) =>
      call.method === 'get' &&
      call.url.endsWith('/42') &&
      call.at > autoSubmit.at,
  );
  assert.ok(pollCalls.length >= 2);
  for (const call of pollCalls) {
    assert.deepEqual(call.options, {
      skipGlobalLoading: true,
      skipErrorHandler: true,
      disableDuplicate: true,
    });
  }
  await automatic.close();

  const failure = await open('failure');
  await upload(failure);
  await click(failure, '确定');
  await waitText(failure, '自动生成失败测试');
  assert.equal((await submits(failure)).length, 0);
  assert.equal(
    await failure.$eval(
      '.semi-modal-content input[type="file"]',
      (input) => input.files[0].name,
    ),
    'invoice.pdf',
  );
  assert.equal(
    await failure.$$eval(
      'fieldset input[type="checkbox"]',
      (inputs) => inputs.filter((input) => input.checked).length,
    ),
    3,
  );
  assert.equal(await reviewModalOpen(failure), true);
  await failure.evaluate(() => {
    window.__invoiceFail = false;
  });
  await click(failure, '确定');
  await waitSubmit(failure);
  assert.equal(
    (await submits(failure))[0].fields.detail_bill_file.text,
    '%PDF-1.4\ndetail_bill-42',
  );
  await failure.close();

  const unchecked = await open('unchecked');
  await upload(unchecked);
  await unchecked.evaluate(() => {
    const inputs = [
      ...document.querySelectorAll('fieldset input[type="checkbox"]'),
    ];
    for (const input of inputs.slice(1)) input.click();
  });
  await click(unchecked, '确定');
  await waitSubmit(unchecked);
  const uncheckedCalls = await calls(unchecked);
  const uncheckedSubmit = uncheckedCalls.find(
    (call) => call.method === 'submit',
  );
  assert.equal(
    uncheckedCalls.filter((call) => call.method === 'rendered').length,
    0,
    'unchecked attachments are not awaited',
  );
  assert.equal(uncheckedSubmit.fields.send_detail_bill, 'false');
  assert.equal(uncheckedSubmit.fields.send_service_confirmation, 'false');
  assert.equal(uncheckedSubmit.fields.detail_bill_file, undefined);
  assert.equal(uncheckedSubmit.fields.service_confirmation_file, undefined);
  assert.equal(uncheckedSubmit.fields.async_email, 'true');
  await unchecked.close();

  const manual = await open('manual');
  await upload(manual);
  await upload(manual, 'manual-detail.pdf', 1);
  await click(manual, '确定');
  await waitSubmit(manual);
  const manualSubmit = (await submits(manual))[0];
  assert.equal(manualSubmit.fields.detail_bill_file.name, 'manual-detail.pdf');
  assert.equal(
    manualSubmit.fields.service_confirmation_file.text,
    '%PDF-1.4\nservice_confirmation-42',
  );
  await manual.close();

  const legacy = await open('legacy');
  await upload(legacy);
  await click(legacy, '确定');
  await waitSubmit(legacy);
  await waitText(legacy, '旧服务失败测试');
  assert.match(await rowText(legacy, 42), /发送失败/);
  const legacySubmit = (await submits(legacy))[0];
  await new Promise((resolve) => setTimeout(resolve, 1300));
  assert.equal(
    (await calls(legacy)).filter(
      (call) =>
        call.method === 'get' &&
        call.url.endsWith('/42') &&
        call.at > legacySubmit.at,
    ).length,
    0,
    'legacy direct results are not polled',
  );
  await legacy.evaluate(() => {
    window.__setInvoiceReceipt(42, {
      invoice_send_status: 'sent',
      invoice_sent_to: 'another-tab@example.invalid',
      invoice_send_error: '',
      invoice_sent_at: 1793070100,
    });
  });
  await click(legacy, '搜索', { scope: '.semi-tabs-pane-active' });
  await legacy.waitForFunction(() =>
    document
      .querySelector('tr[data-row-key="42"]')
      ?.textContent.includes('已发送'),
  );
  await legacy.waitForFunction(
    () => !document.body.textContent.includes('旧服务失败测试'),
    { timeout: 3000 },
  );
  assert.equal((await submits(legacy)).length, 1);
  await legacy.close();

  const reopen = await load('reopen');
  await clickInRow(reopen, 42, '通过');
  await reopen.waitForFunction(() =>
    window.__invoiceCalls.some((call) => call.method === 'render'),
  );
  await click(reopen, '取消');
  await clickInRow(reopen, 43, '通过');
  await reopen.waitForFunction(
    () =>
      document.querySelector(
        '.semi-modal-content input[placeholder="接收邮箱"]',
      )?.value === 'second@example.invalid',
  );
  await upload(reopen);
  await click(reopen, '确定');
  await waitSubmit(reopen);
  const reopenSubmit = (await submits(reopen))[0];
  assert.equal(reopenSubmit.url, '/api/user/invoices/43/approve');
  assert.equal(
    reopenSubmit.fields.detail_bill_file.text,
    '%PDF-1.4\ndetail_bill-43',
  );
  assert.equal(
    reopenSubmit.fields.service_confirmation_file.text,
    '%PDF-1.4\nservice_confirmation-43',
  );
  assert.equal(reopenSubmit.fields.invoice_sent_to, 'second@example.invalid');
  await reopen.close();

  const sequential = await load('sequential');
  await clickInRow(sequential, 42, '通过');
  await upload(sequential);
  await click(sequential, '确定');
  await waitSubmit(sequential);
  const firstSubmit = (await submits(sequential))[0];
  await clickInRow(sequential, 43, '通过');
  await sequential.waitForFunction(
    () =>
      document.querySelector(
        '.semi-modal-content input[placeholder="接收邮箱"]',
      )?.value === 'second@example.invalid',
  );
  await upload(sequential);
  await waitSilentList(sequential, firstSubmit.at);
  await sequential.waitForFunction(
    () =>
      !document.querySelector('.semi-tabs-pane-active tr[data-row-key="42"]'),
  );
  assert.deepEqual(await rowIds(sequential), ['43']);
  assert.match(await paginationInfo(sequential), /共 1 条/);
  for (const call of await silentListCalls(sequential, firstSubmit.at)) {
    assert.deepEqual(call.options, {
      skipGlobalLoading: true,
      skipErrorHandler: true,
      disableDuplicate: true,
    });
  }
  const loadsAfterFirst = await listLoads(sequential);
  await sequential.waitForFunction(() =>
    document
      .querySelector('.semi-toast-wrapper')
      ?.textContent.includes('SMTP 拒绝测试'),
  );
  assert.equal(await listLoads(sequential), loadsAfterFirst);
  assert.equal(await reviewModalOpen(sequential), true);
  assert.equal(
    await sequential.$eval(
      '.semi-modal-content input[placeholder="接收邮箱"]',
      (input) => input.value,
    ),
    'second@example.invalid',
  );
  assert.equal(
    await sequential.$eval(
      '.semi-modal-content input[type="file"]',
      (input) => input.files[0]?.name,
    ),
    'invoice.pdf',
  );
  assert.equal(
    await sequential.$$eval(
      '.topup-history-modal .semi-spin-spinning',
      (nodes) => nodes.length,
    ),
    0,
  );
  await click(sequential, '确定');
  await waitSubmit(sequential, 2);
  const secondSubmit = (await submits(sequential))[1];
  assert.equal(secondSubmit.url, '/api/user/invoices/43/approve');
  assert.equal(secondSubmit.fields.invoice_sent_to, 'second@example.invalid');
  assert.equal(
    secondSubmit.fields.detail_bill_file.text,
    '%PDF-1.4\ndetail_bill-43',
  );
  await sequential.waitForFunction(
    () => !document.querySelector('.semi-tabs-pane-active tr[data-row-key]'),
  );
  await click(sequential, '重新发送', { scope: '.semi-toast-wrapper' });
  await sequential.waitForFunction(() =>
    [...document.querySelectorAll('.semi-modal-title')].some((title) =>
      title.textContent.includes('重发发票邮件'),
    ),
  );
  await click(sequential, '重新发送', { scope: '.semi-modal-footer' });
  await waitSubmit(sequential, 3);
  const sequentialResend = (await submits(sequential))[2];
  assert.equal(sequentialResend.url, '/api/user/invoices/42/resend-email');
  assert.equal(sequentialResend.fields.async_email, 'true');
  await sequential.close();

  const lastPage = await load('lastpage');
  await lastPage.waitForSelector(
    '.semi-tabs-pane-active tr[data-row-key="42"]',
  );
  await lastPage.evaluate(() =>
    [...document.querySelectorAll('.semi-tabs-pane-active .semi-page-item')]
      .find((item) => item.textContent.trim() === '2')
      .click(),
  );
  await lastPage.waitForFunction(
    () =>
      document.querySelectorAll('.semi-tabs-pane-active tr[data-row-key]')
        .length === 1,
  );
  assert.deepEqual(await rowIds(lastPage), ['52']);
  await clickInRow(lastPage, 52, '通过');
  await upload(lastPage);
  await click(lastPage, '确定');
  await waitSubmit(lastPage);
  await lastPage.waitForFunction(
    () =>
      document.querySelectorAll('.semi-tabs-pane-active tr[data-row-key]')
        .length === 10,
  );
  assert.equal(
    await lastPage.$eval(
      '.semi-tabs-pane-active .semi-page-item-active',
      (node) => node.textContent.trim(),
    ),
    '1',
  );
  assert.match(await paginationInfo(lastPage), /共 10 条/);
  await lastPage.close();

  const race = await load('race');
  await clickInRow(race, 42, '通过');
  await upload(race);
  await click(race, '确定');
  await waitSubmit(race);
  await clickInRow(race, 43, '通过');
  await upload(race);
  await click(race, '确定');
  await waitSubmit(race, 2);
  await race.waitForFunction(
    () => !document.querySelector('.semi-tabs-pane-active tr[data-row-key]'),
  );
  await new Promise((resolve) => setTimeout(resolve, 1800));
  assert.equal(
    (await silentListCalls(race)).length,
    2,
    'each review triggers one silent list refresh',
  );
  assert.deepEqual(await rowIds(race), []);
  await race.close();

  const resend = await open('resend');
  await click(resend, '重新发送', { scope: '.semi-modal-footer' });
  await waitSubmit(resend);
  const resendCalls = await calls(resend);
  assert.equal(
    resendCalls.filter((call) => call.method === 'render').length,
    0,
  );
  const resendSubmit = resendCalls.find((call) => call.method === 'submit');
  assert.equal(resendSubmit.url, '/api/user/invoices/42/resend-email');
  assert.equal(resendSubmit.fields.send_detail_bill, 'true');
  assert.equal(resendSubmit.fields.send_service_confirmation, 'true');
  assert.equal(resendSubmit.fields.detail_bill_file, undefined);
  assert.equal(resendSubmit.fields.service_confirmation_file, undefined);
  assert.equal(resendSubmit.fields.async_email, 'true');
  assert.equal(resendSubmit.options.skipGlobalLoading, true);
  await resend.waitForFunction(() =>
    document
      .querySelector('tr[data-row-key="42"]')
      ?.textContent.includes('排队中'),
  );
  assert.equal(
    await resend.$$eval(
      'tr[data-row-key="42"] button',
      (buttons) =>
        buttons.find((button) => button.textContent.trim() === '重新发送')
          ?.disabled,
    ),
    true,
    'queued email cannot be resent',
  );
  await waitText(resend, 'SMTP 拒绝测试');
  await resend.waitForFunction(() =>
    [...document.querySelectorAll('tr[data-row-key="42"] button')].some(
      (button) => button.textContent.trim() === '重新发送' && !button.disabled,
    ),
  );
  await resend.evaluate(() => {
    window.__setInvoiceReceipt(42, {
      invoice_sent_to: 'another-tab@example.invalid',
    });
  });
  await click(resend, '重新发送', { scope: '.semi-toast-wrapper' });
  await resend.waitForFunction(() =>
    [...document.querySelectorAll('.semi-modal-title')].some((title) =>
      title.textContent.includes('重发发票邮件'),
    ),
  );
  const resendEmailInput =
    '.semi-modal-content input[placeholder="发票接收邮箱"]';
  await resend.waitForSelector(resendEmailInput);
  assert.equal(
    await resend.$eval(resendEmailInput, (input) => input.value),
    'another-tab@example.invalid',
    'resend notice fetches the latest recipient before opening',
  );
  await resend.close();

  const unknown = await load('unknown');
  await clickInRow(unknown, 42, '重新发送');
  await waitText(unknown, '上次发送结果不明');
  assert.equal((await submits(unknown)).length, 0);
  await click(unknown, '继续重发');
  await click(unknown, '重新发送', { scope: '.semi-modal-footer' });
  await waitSubmit(unknown);
  assert.equal(
    (await submits(unknown))[0].url,
    '/api/user/invoices/42/resend-email',
  );
  await unknown.close();

  const rowResend = await load('rowresend');
  await clickInRow(rowResend, 42, '通过');
  await upload(rowResend);
  await click(rowResend, '确定');
  await waitSubmit(rowResend);
  const rowApprove = (await submits(rowResend))[0];
  await rowResend.waitForFunction(() =>
    [...document.querySelectorAll('.semi-toast-wrapper .semi-toast')].some(
      (toast) =>
        toast.textContent.includes('SMTP 首轮失败') &&
        toast.textContent.includes('重新发送'),
    ),
  );
  await rowResend.waitForFunction(
    (after) =>
      window.__invoiceCalls.some(
        (call) => call.method === 'listed' && call.at > after,
      ),
    {},
    rowApprove.at,
  );
  const staleListedAt = (await calls(rowResend)).find(
    (call) => call.method === 'listed' && call.at > rowApprove.at,
  ).at;
  await new Promise((resolve) => setTimeout(resolve, 1500));
  assert.match(await rowText(rowResend, 42), /发送失败/);
  assert.equal(
    (await calls(rowResend)).filter(
      (call) =>
        call.method === 'get' &&
        call.url.endsWith('/42') &&
        call.at > staleListedAt,
    ).length,
    0,
    'stale silent list does not override the received receipt',
  );
  await clickInRow(rowResend, 42, '重新发送');
  await rowResend.waitForSelector(resendEmailInput);
  await rowResend.focus(resendEmailInput);
  await rowResend.$eval(resendEmailInput, (input) => input.select());
  await rowResend.keyboard.type('changed@example.invalid');
  await click(rowResend, '重新发送', { scope: '.semi-modal-footer' });
  await waitSubmit(rowResend, 2);
  const rowResendSubmit = (await submits(rowResend))[1];
  assert.equal(rowResendSubmit.url, '/api/user/invoices/42/resend-email');
  assert.equal(
    rowResendSubmit.fields.invoice_sent_to,
    'changed@example.invalid',
  );
  await rowResend.waitForFunction(
    () =>
      !document
        .querySelector('.semi-toast-wrapper')
        ?.textContent.includes('SMTP 首轮失败'),
  );
  assert.match(await rowText(rowResend, 42), /排队中|发送中/);
  assert.equal(
    await rowResend.$$eval(
      '.semi-toast-wrapper button',
      (buttons) =>
        buttons.filter((button) => button.textContent.trim() === '重新发送')
          .length,
    ),
    0,
    'stale notice is closed after a row resend',
  );
  await rowResend.waitForFunction(() =>
    document
      .querySelector('.semi-toast-wrapper')
      ?.textContent.includes('邮件结果不明'),
  );
  await click(rowResend, '重新发送', { scope: '.semi-toast-wrapper' });
  await waitText(rowResend, '上次发送结果不明');
  assert.equal((await submits(rowResend)).length, 2);
  await click(rowResend, '继续重发');
  await rowResend.waitForFunction(
    (selector) =>
      document.querySelector(selector)?.value === 'changed@example.invalid',
    {},
    resendEmailInput,
  );
  await rowResend.close();

  const compact = await load('layout', { width: 900, height: 900 });
  await compact.waitForSelector('tr[data-row-key="42"]');
  await settle(compact);
  const compactHeaders = await headerWidths(compact);
  assert.deepEqual(
    compactHeaders.map((cell) => cell.text),
    [
      '状态',
      '用户',
      '发票抬头',
      '申请金额',
      '操作',
      '其他信息',
      '接收方式',
      '订单',
    ],
  );
  assert.deepEqual(
    compactHeaders.slice(0, 5).map((cell) => cell.width),
    [88, 148, 204, 112, 240],
  );
  const compactFit = await compact.evaluate(() => {
    const body = document.querySelector(
      '.topup-history-modal .semi-tabs-pane-active .semi-table-body',
    );
    const action = document.querySelectorAll(
      '.topup-history-modal .semi-tabs-pane-active .semi-table-thead th',
    )[4];
    return {
      available: Math.round(body.getBoundingClientRect().width),
      actionRight: Math.round(
        action.getBoundingClientRect().right -
          body.getBoundingClientRect().left,
      ),
    };
  });
  assert.ok(
    compactFit.actionRight <= compactFit.available,
    `actions visible at 900px: ${JSON.stringify(compactFit)}`,
  );
  const actionRows = await compact.$$eval(
    'tr[data-row-key="42"] td:nth-child(5) .semi-space',
    (rows) =>
      rows.map((row) =>
        [...row.querySelectorAll('button')].map((button) =>
          button.textContent.trim(),
        ),
      ),
  );
  assert.deepEqual(actionRows, [
    ['通过', '驳回', '详情'],
    ['明细账单', '产品明细清单'],
  ]);
  const otherInfo = await compact.$eval(
    'tr[data-row-key="43"] td:nth-child(6)',
    (cell) => cell.textContent,
  );
  for (const text of ['查看 PDF', '发送失败', 'SMTP 550', '提交时间', '备注']) {
    assert.ok(otherInfo.includes(text), `other info contains ${text}`);
  }
  await compact.close();

  const desktop = await load('layout', { width: 1440, height: 900 });
  await desktop.waitForSelector('tr[data-row-key="42"]');
  await settle(desktop);
  assert.doesNotMatch(
    await desktop.$eval('table', (table) => table.innerText),
    /NaN/,
  );
  assert.deepEqual(
    (await headerWidths(desktop)).slice(0, 5).map((cell) => cell.width),
    [100, 170, 238, 135, 252],
  );
  if (screenshotDir) {
    await mkdir(screenshotDir, { recursive: true });
    await desktop.screenshot({
      path: join(screenshotDir, 'invoice-review-desktop-1440x900.png'),
    });
  }
  await desktop.close();

  const mobile = await load('layout', {
    width: 390,
    height: 844,
    isMobile: true,
    hasTouch: true,
    deviceScaleFactor: 2,
  });
  await mobile.waitForSelector('.payment-records-mobile details');
  await settle(mobile);
  await mobile.$eval('.payment-records-mobile details', (details) => {
    details.open = true;
  });
  const mobileCard = await mobile.$eval(
    '.payment-records-mobile details',
    (details) => ({
      summary: details.querySelector('summary').textContent,
      labels: [...details.querySelectorAll('dt')].map((node) =>
        node.textContent.trim(),
      ),
    }),
  );
  assert.equal(mobileCard.labels[0], '操作');
  assert.doesNotMatch(mobileCard.summary, /NaN/);
  assert.ok(mobileCard.summary.includes('2026'));
  assert.ok(!mobileCard.labels.includes('提交时间'));
  if (screenshotDir) {
    await mobile.screenshot({
      path: join(screenshotDir, 'invoice-review-mobile-390x844.png'),
    });
  }
  await mobile.close();

  const thirdPartyWarnings = consoleErrors.filter(
    (message) =>
      message.startsWith('Warning: findDOMNode is deprecated') ||
      message.startsWith('Warning: ReactDOM.render is no longer supported'),
  );
  console.log(
    'Console error kinds:',
    JSON.stringify([
      ...new Set(
        consoleErrors.map((message) => message.split('\n')[0].slice(0, 120)),
      ),
    ]),
  );
  const unexpectedConsoleErrors = consoleErrors.filter(
    (message) => !thirdPartyWarnings.includes(message),
  );
  console.log(
    `JS errors: ${errors.length}; console errors: ${unexpectedConsoleErrors.length}; Semi dev-only React warnings: ${thirdPartyWarnings.length}`,
  );
  assert.deepEqual(errors, []);
  assert.deepEqual(unexpectedConsoleErrors, []);
  console.log(
    'PASS: invoice review prepares PDFs on open, queues email asynchronously, silently refreshes filtered lists and totals after review (including last-page fallback and stale-response guards), polls receipts by ID without full-table refresh, keeps the next form isolated, guards queued resends, confirms unknown results, invalidates stale email notices after row resends, keeps received receipts over stale silent lists, and keeps the review column layout (mock API; no email sent).',
  );
} finally {
  await browser?.close();
  await server?.close();
  await rm(fixtureDir, { recursive: true, force: true });
}
