import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import os from 'node:os';
import { fileURLToPath } from 'node:url';
import puppeteer from 'puppeteer-core';
import { createServer, loadConfigFromFile } from 'vite';
import { stop as stopEsbuild } from 'esbuild';

const root = fileURLToPath(new URL('..', import.meta.url));
// The production Tailwind config resolves its source globs from web/.
process.chdir(root);
const fixture = await fs.mkdtemp(path.join(root, '.channel-editor-wave5-qa-'));
const captures =
  process.env.WAVE5A_QA_DIR ||
  (await fs.mkdtemp(path.join(os.tmpdir(), 'wave5-5a-qa-')));
let server;
let browser;
const pageErrors = [];
const consoleErrors = [];
const consoleWarnings = [];

const channel = {
  id: 901,
  type: 1,
  name: 'Wave 5A fixture',
  base_url: 'https://saved.example/v1',
  key: 'saved-secret',
  models: 'gpt-4.1',
  group: 'default',
  status: 1,
  auto_ban: 1,
  priority: 0,
  weight: 0,
  tag: 'fixture-tag',
  model_mapping: JSON.stringify({ 'gpt-4.1': 'gpt-4.1-mini' }),
  status_code_mapping: JSON.stringify({ 400: 500 }),
  param_override: JSON.stringify({ temperature: 0.2 }),
  header_override: JSON.stringify({ 'X-Wave': 'fixture' }),
  setting: JSON.stringify({
    nonstream_response_header_timeout_sec: 120,
    stream_response_header_timeout_sec: 180,
    proxy: 'http://proxy.example:8080',
    max_concurrency: 4,
    rpm_limit: 30,
    quota_policy: {
      enabled: true,
      period: 'month',
      quota_limit: 2000000,
      count_limit: 20,
    },
    reasoning_catalog_limits: { 'gpt-4.1': ['low', 'high'] },
    future_extension: { keep: true, revision: 7 },
  }),
  settings: '{}',
};

try {
  await fs.mkdir(captures, { recursive: true });
  await fs.writeFile(
    path.join(fixture, 'index.html'),
    '<html><head><meta name="viewport" content="width=device-width, initial-scale=1"></head><body><div id="root"></div><script type="module" src="./entry.jsx"></script></body></html>',
  );
  await fs.writeFile(
    path.join(fixture, 'entry.jsx'),
    `import React from 'react';
import { createRoot } from 'react-dom/client';
import i18n from 'i18next';
import { API } from '/src/helpers';
import EditChannelModal from '/src/components/table/channels/modals/EditChannelModal';
import EditTagModal from '/src/components/table/channels/modals/EditTagModal';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';
i18n.init({lng:'zh',resources:{zh:{translation:{}}}});
localStorage.setItem('user',JSON.stringify({id:1,role:100}));
localStorage.setItem('channel_models',JSON.stringify({1:['gpt-4.1','gpt-4o-mini']}));
window.calls=[];
const editChannel=${JSON.stringify(channel)};
API.get=async (url)=>{
  if(url==='/api/channel/901')return {data:{success:true,data:editChannel}};
  if(url==='/api/channel/models')return {data:{success:true,data:[{id:'gpt-4.1'},{id:'gpt-4o-mini'}]}};
  if(url==='/api/group/')return {data:{success:true,data:['default','OpenAI·优质']}};
  if(url==='/api/crs/sites')return {data:{success:true,data:[]}};
  if(url==='/api/channel/901/quota_usage')return {data:{success:true,data:{found:true,usage:{period:'month',used_quota:400000,used_count:3},policy:{period:'month',quota_limit:2000000,count_limit:20}}}};
  if(url.includes('/api/channel/tag/models'))return {data:{success:true,data:'gpt-4.1,gpt-4o-mini'}};
  if(url.includes('/api/channel/tag/quota_policy'))return {data:{success:true,data:{found:true,can_manage:true,quota_policy:JSON.parse(sessionStorage.getItem('tag-quota-policy')||'null')??{enabled:true,period:'month',quota_limit:50000000,count_limit:10}}}};
  if(url.includes('/api/channel/tag/quota_usage'))return {data:{success:true,data:{found:true,usage:{period:'month',used_quota:1000000,used_count:4},policy:{period:'month',quota_limit:50000000,count_limit:10}}}};
  return {data:{success:true,data:[]}};
};
API.post=async (url,body)=>{window.calls.push({method:'POST',url,body});if(url==='/api/channel/fetch_models')return {data:{success:true,data:['gpt-4.1','gpt-4o-mini'],source:'upstream'}};if(url==='/api/channel/')return {data:{success:true,data:{id:902}}};return {data:{success:true,data:[]}};};
API.put=async (url,body)=>{window.calls.push({method:'PUT',url,body});return {data:{success:true,data:body}};};
const params=new URLSearchParams(location.search);
const close=()=>{};
createRoot(document.getElementById('root')).render(params.get('view')==='tag'?<EditTagModal visible tag='fixture-tag' handleClose={close} refresh={close}/>:<EditChannelModal visible editingChannel={params.get('view')==='edit'?{id:901}:{}} handleClose={close} refresh={close}/>);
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
    server: {
      host: '127.0.0.1',
      port: 0,
      open: false,
      proxy: {},
      hmr: false,
      watch: null,
    },
    plugins: config.plugins
      .flat(Infinity)
      .filter((plugin) => plugin?.name !== '@code-inspector/vite'),
  });
  await server.listen();
  browser = await puppeteer.launch({
    headless: true,
    executablePath:
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  });
  const page = await browser.newPage();
  page.setDefaultTimeout(20000);
  page.on('pageerror', (error) => pageErrors.push(error.message));
  page.on('console', (message) => {
    if (message.type() !== 'error') return;
    if (/^Warning:/.test(message.text())) consoleWarnings.push(message.text());
    else consoleErrors.push(message.text());
  });
  const url = `http://127.0.0.1:${server.httpServer.address().port}/${path.basename(fixture)}/`;

  async function navigate(view) {
    await page.goto(`${url}?view=${view}`, { waitUntil: 'networkidle0' });
    try {
      await page.waitForSelector('.semi-sidesheet');
      await page.waitForSelector('.channel-editor-card');
    } catch (error) {
      console.log(
        'NAVIGATION FAILURE',
        view,
        await page.evaluate(() => document.body.innerText.slice(0, 1200)),
        pageErrors,
        consoleErrors,
      );
      throw error;
    }
    await new Promise((resolve) => setTimeout(resolve, 80));
  }
  async function setInput(field, value) {
    const selector = `input[id="${field}"],input[field="${field}"],textarea[id="${field}"],textarea[field="${field}"]`;
    const found = await page.$(selector);
    assert.ok(found, `missing input ${field}`);
    await page.$eval(
      selector,
      (element, next) => {
        const setter =
          Object.getOwnPropertyDescriptor(
            Object.getPrototypeOf(element),
            'value',
          )?.set ||
          Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')
            ?.set ||
          Object.getOwnPropertyDescriptor(
            HTMLTextAreaElement.prototype,
            'value',
          )?.set;
        setter.call(element, next);
        element.dispatchEvent(new Event('input', { bubbles: true }));
        element.dispatchEvent(new Event('change', { bubbles: true }));
        element.dispatchEvent(new Event('blur', { bubbles: true }));
      },
      String(value),
    );
  }
  async function typeInput(field, value) {
    const selector = `input[id="${field}"],input[field="${field}"]`;
    const input = await page.$(selector);
    assert.ok(input, `missing input ${field}`);
    await input.click();
    await page.keyboard.down('Control');
    await page.keyboard.press('A');
    await page.keyboard.up('Control');
    await page.keyboard.type(String(value));
    await input.evaluate((element) => element.blur());
  }
  async function clickButton(text) {
    await page.evaluate((label) => {
      const button = [...document.querySelectorAll('button')].find(
        (element) => element.textContent.trim() === label,
      );
      if (!button) throw new Error(`missing button: ${label}`);
      button.click();
    }, text);
  }
  async function setTheme(dark) {
    await page.evaluate((isDark) => {
      if (isDark) {
        document.body.setAttribute('theme-mode', 'dark');
        document.documentElement.classList.add('dark');
      } else {
        document.body.setAttribute('theme-mode', 'light');
        document.documentElement.classList.remove('dark');
      }
    }, dark);
  }
  async function disclosure(label) {
    return page.evaluate((text) => {
      const item = [...document.querySelectorAll('details')].find((details) =>
        details.querySelector('summary')?.innerText.includes(text),
      );
      return item
        ? { open: item.open, summary: item.querySelector('summary').innerText }
        : null;
    }, label);
  }
  async function openDisclosure(label) {
    await page.evaluate((text) => {
      const item = [...document.querySelectorAll('details')].find((details) =>
        details.querySelector('summary')?.innerText.includes(text),
      );
      if (!item) throw new Error(`missing disclosure ${text}`);
      if (!item.open) item.querySelector('summary').click();
    }, label);
    await page.waitForFunction(
      (text) =>
        [...document.querySelectorAll('details')].some(
          (details) =>
            details.querySelector('summary')?.innerText.includes(text) &&
            details.open,
        ),
      {},
      label,
    );
  }
  async function assertViewport(width, height, dark, filename) {
    await page.setViewport({ width, height });
    await setTheme(dark);
    await page.evaluate(
      () =>
        new Promise((resolve) =>
          requestAnimationFrame(() => requestAnimationFrame(resolve)),
        ),
    );
    const measurements = await page.evaluate(() => {
      const panel = document.querySelector('.semi-sidesheet');
      const footer = document.querySelector('.channel-editor-footer');
      const card = document.querySelector('.channel-editor-card');
      const background = (element) =>
        element ? getComputedStyle(element).backgroundColor : null;
      const header = card.querySelector('.channel-editor-section-head');
      const icon = header.querySelector('.channel-editor-section-icon');
      const arrows = footer.querySelector('.channel-editor-footer-arrows');
      const rules = card.querySelector(
        'label[for="reasoning-adaptation-rules"]',
      );
      const rect = (element) => element.getBoundingClientRect();
      return {
        horizontalHeader:
          rect(header.lastElementChild).left >= rect(icon).right + 9,
        rulesOnNewLine:
          !rules ||
          rect(rules).top >= rect(rules.previousElementSibling).bottom - 1,
        groupedArrows:
          !arrows ||
          (rect(arrows.firstElementChild).top ===
            rect(arrows.lastElementChild).top &&
            rect(arrows).width <= 76),
        docScrollWidth: document.documentElement.scrollWidth,
        docClientWidth: document.documentElement.clientWidth,
        panelScrollWidth: panel?.scrollWidth,
        panelClientWidth: panel?.clientWidth,
        panelBackground: background(panel),
        cardBackground: background(card),
        footerBackground: background(footer),
      };
    });
    assert.ok(
      measurements.docScrollWidth <= measurements.docClientWidth,
      `${filename}: document overflow ${JSON.stringify(measurements)}`,
    );
    assert.ok(
      measurements.panelScrollWidth <= measurements.panelClientWidth,
      `${filename}: panel overflow ${JSON.stringify(measurements)}`,
    );
    assert.ok(
      measurements.horizontalHeader &&
        measurements.rulesOnNewLine &&
        measurements.groupedArrows,
      `${filename}: ${JSON.stringify(measurements)}`,
    );
    if (filename.startsWith('tag-edit')) {
      const quota = await page.$$eval('details > summary', (summaries) => {
        const title = '周期配额（标签共享池）';
        const summary = summaries.find((node) =>
          node.textContent.includes(title),
        );
        const description = summary.querySelector(
          '.channel-editor-disclosure-description',
        );
        const status = summary.querySelector(
          '.channel-editor-disclosure-count',
        );
        const innerWidth =
          summary.clientWidth -
          parseFloat(getComputedStyle(summary).paddingLeft) -
          parseFloat(getComputedStyle(summary).paddingRight);
        const bounds = description.getBoundingClientRect();
        return {
          titleCount: summary.textContent.split(title).length - 1,
          status: status.textContent.trim(),
          descriptionWidth: bounds.width,
          innerWidth,
          statusBelow: status.getBoundingClientRect().top >= bounds.bottom,
        };
      });
      assert.equal(quota.titleCount, 1, filename);
      assert.equal(quota.status, '已配置 3 项', filename);
      if (width === 390) {
        assert.ok(
          quota.descriptionWidth >= quota.innerWidth - 1 && quota.statusBelow,
          `${filename}: ${JSON.stringify(quota)}`,
        );
      }
    }
    assert.equal(measurements.footerBackground, 'rgba(0, 0, 0, 0)');
    if (dark) {
      for (const key of [
        'panelBackground',
        'cardBackground',
        'footerBackground',
      ]) {
        assert.ok(
          measurements[key] && measurements[key] !== 'rgb(255, 255, 255)',
          `${filename}: ${key} stayed white (${measurements[key]})`,
        );
      }
    }
    await page.screenshot({
      path: path.join(captures, filename),
      fullPage: false,
    });
    return measurements;
  }
  async function chooseGroup() {
    const result = await page.evaluate(() => {
      const selects = [
        ...document.querySelectorAll(
          '.channel-editor-group-section .semi-select',
        ),
      ];
      for (const element of selects) {
        let fiberKey = Object.keys(element).find((key) =>
          key.startsWith('__reactFiber$'),
        );
        let fiber = fiberKey ? element[fiberKey] : null;
        while (fiber) {
          const props = fiber.memoizedProps;
          if (
            props?.multiple &&
            typeof props.onChange === 'function' &&
            props.optionList?.some((option) => option.value === 'default')
          ) {
            props.onChange(['default']);
            return {
              selected: true,
              component:
                fiber.type?.displayName || fiber.type?.name || 'Select',
            };
          }
          fiber = fiber.return;
        }
      }
      return { selected: false };
    });
    assert.ok(
      result.selected,
      `could not select the loaded default group: ${JSON.stringify(result)}`,
    );
    await page.waitForFunction(
      () => document.querySelector('input[id="name"]') !== null,
    );
  }
  await navigate('create');
  const createDefaults = await Promise.all(
    ['模型重定向', '高级设置', '周期配额限制', '渠道额外设置'].map(disclosure),
  );
  assert.ok(
    createDefaults.every((item) => item && !item.open),
    `new channel disclosures should start collapsed: ${JSON.stringify(createDefaults)}`,
  );
  assert.ok(
    await page.$eval(
      '.channel-editor-group-section',
      (section) => section.getBoundingClientRect().height > 0,
    ),
    'group selection stays expanded for new channels',
  );
  const extraSummaryBefore = (await disclosure('渠道额外设置')).summary;
  await assertViewport(1440, 900, false, 'channel-create-desktop-light.png');
  await assertViewport(1440, 900, true, 'channel-create-desktop-dark.png');
  await assertViewport(390, 844, false, 'channel-create-mobile-light.png');
  await assertViewport(390, 844, true, 'channel-create-mobile-dark.png');
  await setTheme(false);
  await setInput('name', 'Wave 5A created channel');
  await setInput('key', 'wave-5a-secret');
  await chooseGroup();
  const extraSummaryAfterGroup = (await disclosure('渠道额外设置')).summary;
  assert.equal(
    extraSummaryAfterGroup,
    extraSummaryBefore,
    'group selection does not affect the extra settings summary',
  );
  await openDisclosure('渠道额外设置');
  await typeInput('stream_response_header_timeout_sec', '45');
  await new Promise((resolve) => setTimeout(resolve, 100));
  const extraSummaryAfterTimeout = (await disclosure('渠道额外设置')).summary;
  assert.ok(
    extraSummaryAfterTimeout.includes('已配置 1 项'),
    'extra settings summary updates when the response timeout is entered',
  );
  await clickButton('提交');
  await page.waitForFunction(() =>
    window.calls.some(
      (call) => call.method === 'POST' && call.url === '/api/channel/',
    ),
  );
  const created = await page.evaluate(() =>
    window.calls.find(
      (call) => call.method === 'POST' && call.url === '/api/channel/',
    ),
  );
  assert.equal(created.body.mode, 'single');
  assert.equal(created.body.channel.name, 'Wave 5A created channel');
  assert.equal(created.body.channel.key, 'wave-5a-secret');
  assert.ok(String(created.body.channel.models).split(',').includes('gpt-4.1'));
  assert.ok(created.body.channel.groups.includes('default'));
  const createSetting = JSON.parse(created.body.channel.setting);
  assert.equal(createSetting.stream_response_header_timeout_sec, 45);

  await navigate('edit');
  for (const label of [
    '模型重定向',
    '高级设置',
    '周期配额限制',
    '渠道额外设置',
  ]) {
    const state = await disclosure(label);
    assert.ok(
      state?.open,
      `configured edit section should auto-open: ${label} (${JSON.stringify(state)})`,
    );
  }
  await assertViewport(1440, 900, false, 'channel-edit-desktop-light.png');
  await assertViewport(1440, 900, true, 'channel-edit-desktop-dark.png');
  await assertViewport(390, 844, false, 'channel-edit-mobile-light.png');
  await assertViewport(390, 844, true, 'channel-edit-mobile-dark.png');
  await setTheme(false);
  await openDisclosure('渠道推理档位上限');
  const limitsField = 'textarea[aria-label="渠道推理档位上限"]';
  await page.waitForSelector(limitsField, { visible: true });
  assert.deepEqual(JSON.parse(await page.$eval(limitsField, (e) => e.value)), {
    'gpt-4.1': ['low', 'high'],
  });
  await page.$eval(limitsField, (el) => {
    Object.getOwnPropertyDescriptor(
      HTMLTextAreaElement.prototype,
      'value',
    ).set.call(el, JSON.stringify({ 'gpt-4.1': ['low', 'high', 'ultra'] }));
    el.dispatchEvent(new Event('input', { bubbles: true }));
  });
  await clickButton('提交');
  await page.waitForFunction(() =>
    window.calls.some(
      (call) => call.method === 'PUT' && call.url === '/api/channel/',
    ),
  );
  const edited = await page.evaluate(() =>
    window.calls.find(
      (call) => call.method === 'PUT' && call.url === '/api/channel/',
    ),
  );
  assert.equal(edited.body.id, 901);
  const editSetting = JSON.parse(edited.body.setting);
  assert.deepEqual(editSetting.reasoning_catalog_limits, {
    'gpt-4.1': ['low', 'high', 'ultra'],
  });
  assert.equal(editSetting.stream_response_header_timeout_sec, 180);
  assert.equal(editSetting.nonstream_response_header_timeout_sec, 120);
  assert.deepEqual(editSetting.future_extension, { keep: true, revision: 7 });
  assert.equal(
    edited.body.model_mapping,
    JSON.stringify({ 'gpt-4.1': 'gpt-4.1-mini' }, null, 2),
  );

  await page.evaluate(() => {
    sessionStorage.setItem(
      'tag-quota-policy',
      JSON.stringify({
        enabled: false,
        period: 'month',
        quota_limit: 0,
        count_limit: 0,
      }),
    );
  });
  await navigate('tag');
  const quotaDisclosure = () =>
    page.evaluate(() => {
      const details = [...document.querySelectorAll('details')].find((item) =>
        item
          .querySelector('summary')
          ?.innerText.includes('周期配额（标签共享池）'),
      );
      return details
        ? {
            open: details.open,
            summary: details.querySelector('summary').innerText,
          }
        : null;
    });
  await page.waitForFunction(() =>
    [...document.querySelectorAll('details')].some((details) =>
      details
        .querySelector('summary')
        ?.innerText.includes('周期配额（标签共享池）'),
    ),
  );
  const disabledQuotaDisclosure = await quotaDisclosure();
  assert.equal(disabledQuotaDisclosure.open, false);
  assert.ok(disabledQuotaDisclosure.summary.includes('未配置'));
  await openDisclosure('周期配额（标签共享池）');
  await page.evaluate(() => {
    const details = [...document.querySelectorAll('details')].find((item) =>
      item
        .querySelector('summary')
        ?.innerText.includes('周期配额（标签共享池）'),
    );
    details?.querySelector('input[role="switch"]')?.click();
  });
  await page.waitForFunction(() =>
    [...document.querySelectorAll('details')].some(
      (details) =>
        details
          .querySelector('summary')
          ?.innerText.includes('周期配额（标签共享池）') &&
        details.querySelector('summary')?.innerText.includes('已配置 1 项'),
    ),
  );
  await setInput('quota_policy_quota_limit', 12.5);
  await page.waitForFunction(() =>
    [...document.querySelectorAll('details')].some(
      (details) =>
        details
          .querySelector('summary')
          ?.innerText.includes('周期配额（标签共享池）') &&
        details.querySelector('summary')?.innerText.includes('已配置 2 项'),
    ),
  );

  await page.evaluate(() => {
    sessionStorage.setItem(
      'tag-quota-policy',
      JSON.stringify({
        enabled: true,
        period: 'month',
        quota_limit: 50000000,
        count_limit: 10,
      }),
    );
  });
  await navigate('tag');
  await page.waitForFunction(() =>
    [...document.querySelectorAll('details')].some(
      (details) =>
        details.querySelector('summary')?.innerText.includes('模型配置') &&
        details.open,
    ),
  );
  await page.waitForFunction(() =>
    [...document.querySelectorAll('details')].some(
      (details) =>
        details
          .querySelector('summary')
          ?.innerText.includes('周期配额（标签共享池）') && details.open,
    ),
  );
  await assertViewport(1440, 900, false, 'tag-edit-desktop-light.png');
  await assertViewport(1440, 900, true, 'tag-edit-desktop-dark.png');
  await assertViewport(390, 844, false, 'tag-edit-mobile-light.png');
  await assertViewport(390, 844, true, 'tag-edit-mobile-dark.png');
  await setTheme(false);
  await setInput('base_url', 'https://tag-updated.example/api');
  await clickButton('保存');
  await page.waitForFunction(() =>
    window.calls.some(
      (call) => call.method === 'PUT' && call.url === '/api/channel/tag',
    ),
  );
  const tagEdit = await page.evaluate(() =>
    window.calls.find(
      (call) => call.method === 'PUT' && call.url === '/api/channel/tag',
    ),
  );
  assert.equal(tagEdit.body.tag, 'fixture-tag');
  assert.equal(tagEdit.body.new_tag, 'fixture-tag');
  assert.equal(tagEdit.body.base_url, 'https://tag-updated.example/api');
  assert.deepEqual(pageErrors, [], 'browser page errors');
  assert.deepEqual(consoleErrors, [], 'browser console errors');
  const screenshotFiles = await fs.readdir(captures);
  assert.ok(
    screenshotFiles.length >= 12,
    'all desktop/mobile light/dark screenshots were captured',
  );
  console.log(
    `PASS: create/edit/tag submissions, saved-config disclosure, 1440x900 and 390x844 light/dark, ${pageErrors.length} page errors, ${consoleErrors.length} console errors, ${consoleWarnings.length} React/dependency warnings; ${screenshotFiles.length} screenshots in ${captures}`,
  );
} finally {
  await browser?.close();
  await server?.close();
  stopEsbuild();
  await fs.rm(fixture, { recursive: true, force: true });
}
