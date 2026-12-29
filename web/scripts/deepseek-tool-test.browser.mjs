import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import puppeteer from 'puppeteer-core';
import { createServer, loadConfigFromFile } from 'vite';
import { stop as stopEsbuild } from 'esbuild';
const root = fileURLToPath(new URL('..', import.meta.url));
const fixture = await fs.mkdtemp(path.join(root, '.ds-tool-test-qa-'));
let server, browser;
try {
  await fs.writeFile(
    path.join(fixture, 'index.html'),
    '<!doctype html><html><body><div id="root"></div><script type="module" src="./entry.jsx"></script></body></html>',
  );
  await fs.writeFile(
    path.join(fixture, 'entry.jsx'),
    `import React from 'react';
import {createRoot} from 'react-dom/client';
import i18n from 'i18next';
import {API} from '/src/helpers';
import {UserContext} from '/src/context/User';
import {useChannelsData} from '/src/hooks/channels/useChannelsData';
import ModelTestModal from '/src/components/table/channels/modals/ModelTestModal';
import '/src/index.css';
import '@douyinfe/semi-ui/dist/css/semi.css';
import {initReactI18next} from 'react-i18next';
i18n.use(initReactI18next).init({lng:'zh',resources:{zh:{translation:{}}}});
const user={id:71,role:10,admin_permissions:['channel.read_own','channel.test_own']};
const channel={id:901,created_by:user.id,type:43,name:'DeepSeek',models:'deepseek-web-search,custom-fetch,deepseek-flash',status:1,group:'default'};
window.calls=[];
API.get=async url=>{
 if(url.startsWith('/api/channel/tag/channels?'))return {data:{success:true,data:[channel]}};
 if(!url.startsWith('/api/channel/test/'))return {data:{success:true,data:url.startsWith('/api/channel/?')?{items:[channel],total:1}:[]}};
 const name=new URL(url,location.origin).searchParams.get('model');
 window.calls.push('GET '+name);
 return {data:name==='deepseek-flash'?{success:true,time:0.2}:{success:false,test_kind:'deepseek_tool_confirmation',upstream_requests:0}};
};
API.post=async url=>{
 const name=new URL(url,location.origin).searchParams.get('model');
 window.calls.push('POST '+name);
 return {data:{success:name==='deepseek-web-search',time:0.36,test_kind:'deepseek_tool',message:name==='custom-fetch'?'HTTP 402 Payment Required':''}};
};
function Fixture(){const state=useChannelsData();window.testState=state;React.useEffect(()=>{state.setCurrentTestChannel(channel);state.setShowModelTestModal(true)},[]);return <ModelTestModal {...state}/>;}
createRoot(document.getElementById('root')).render(<UserContext.Provider value={[{user},()=>{}]}><Fixture/></UserContext.Provider>);`,
  );
  const { config } = await loadConfigFromFile(
    { command: 'serve', mode: 'development' },
    path.join(root, 'vite.config.js'),
  );
  server = await createServer({
    ...config,
    configFile: false,
    root,
    server: { host: '127.0.0.1', port: 0, open: false, proxy: {} },
    plugins: config.plugins
      .flat(Infinity)
      .filter((p) => p?.name !== '@code-inspector/vite'),
  });
  await server.listen();
  browser = await puppeteer.launch({
    headless: true,
    executablePath:
      process.env.CHROME_PATH ||
      '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  });
  const page = await browser.newPage();
  await page.setViewport({ width: 1440, height: 1000 });
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.setRequestInterception(true);
  page.on('request', (req) =>
    req.url().startsWith('http://127.0.0.1:') || req.url().startsWith('data:')
      ? req.continue()
      : req.abort(),
  );
  page.setDefaultTimeout(12000);
  await page.goto(
    `http://127.0.0.1:${server.httpServer.address().port}/${path.basename(fixture)}/`,
    { waitUntil: 'networkidle0' },
  );
  const rowText = (name, text) =>
    page.waitForFunction(
      (name, text) =>
        [...document.querySelectorAll('tr')].some(
          (r) => r.innerText.includes(name) && r.innerText.includes(text),
        ),
      {},
      name,
      text,
    );
  const clickRow = (name) =>
    page.evaluate(
      (name) =>
        [...document.querySelectorAll('tr')]
          .find((r) => r.innerText.includes(name))
          .querySelector('button')
          .click(),
      name,
    );
  const confirm = async (text) => {
    await page.waitForFunction(() =>
      document.body.innerText.includes('供应商可能按次收费'),
    );
    await page.evaluate((text) => {
      const dialog = [...document.querySelectorAll('.semi-modal')].find((d) =>
        d.innerText.includes('供应商可能按次收费'),
      );
      const button = [...dialog.querySelectorAll('button')].find(
        (b) => b.innerText.trim() === text,
      );
      if (!button) throw Error('confirmation button not found');
      button.click();
    }, text);
    await page.waitForFunction(
      () => !document.body.innerText.includes('供应商可能按次收费'),
    );
  };
  const calls = () => page.evaluate(() => window.calls);
  await rowText('deepseek-web-search', '未开始');
  await clickRow('deepseek-web-search');
  await page.waitForFunction(() =>
    document.body.innerText.includes('供应商可能按次收费'),
  );
  const dialogSize = await page.evaluate(async () => {
    const modal = document.querySelector('.semi-modal-confirm');
    await Promise.all(
      modal.getAnimations({ subtree: true }).map((a) => a.finished),
    );
    const { width, height } = modal.getBoundingClientRect();
    return { width, height, mode: document.compatMode };
  });
  if (process.env.TOOL_TEST_CAPTURE) {
    await page.screenshot({ path: process.env.TOOL_TEST_CAPTURE });
  }
  assert.ok(
    dialogSize.height < 500 && dialogSize.width > 250,
    JSON.stringify(dialogSize),
  );
  await confirm('取消');
  await rowText('deepseek-web-search', '未开始');
  assert.deepEqual(await calls(), ['GET deepseek-web-search']);
  await clickRow('deepseek-web-search');
  await confirm('测试');
  await rowText('deepseek-web-search', '成功');
  await clickRow('custom-fetch');
  await confirm('测试');
  await rowText('custom-fetch', 'HTTP 402');
  assert.deepEqual(
    (await calls()).filter((c) => c.startsWith('POST')),
    ['POST deepseek-web-search', 'POST custom-fetch'],
  );
  await page.evaluate(() =>
    [...document.querySelectorAll('button')]
      .find((b) => b.innerText.includes('批量测试'))
      .click(),
  );
  await rowText('deepseek-web-search', '已跳过');
  await rowText('custom-fetch', '已跳过');
  await rowText('deepseek-flash', '成功');
  assert.equal((await calls()).filter((c) => c.startsWith('POST')).length, 2);
  assert.equal(
    await page.evaluate(() =>
      document.body.innerText.includes('供应商可能按次收费'),
    ),
    false,
  );
  await page.waitForFunction(() => !window.testState.isBatchTesting);
  await page.evaluate(() =>
    window.testState.openTagTestModal({ tag: 'test' }, 'model'),
  );
  await page.waitForFunction(
    () => window.testState.tagTestChannels.length === 1,
  );
  await page.evaluate(() =>
    window.testState.setSelectedTagTestModel('custom-fetch'),
  );
  await page.waitForFunction(
    () => window.testState.selectedTagTestModel === 'custom-fetch',
  );
  const beforeTag = (await calls()).length;
  await page.evaluate(() => window.testState.runTagChannelsTest());
  assert.deepEqual((await calls()).slice(beforeTag), ['GET custom-fetch']);
  await page.waitForFunction(() => !window.testState.showTagTestModal);
  await page.setViewport({ width: 390, height: 844 });
  await clickRow('custom-fetch');
  await page.waitForSelector('.semi-modal-confirm');
  const fitsPhone = await page.$eval('.semi-modal-confirm', async (modal) => {
    await Promise.all(
      modal.getAnimations({ subtree: true }).map((a) => a.finished),
    );
    const { left, right } = modal.getBoundingClientRect();
    return left >= 0 && right <= innerWidth;
  });
  assert.ok(fitsPhone, 'Fee confirmation must fit on a phone');
  await confirm('取消');
  assert.equal((await calls()).filter((c) => c.startsWith('POST')).length, 2);
  assert.deepEqual(errors, []);
  console.log(
    'PASS: cancellation, explicit tool success, alias HTTP 402, batch and tag skip tools, normal chat still runs, phone confirmation fits',
  );
} finally {
  await browser?.close();
  await server?.close();
  stopEsbuild();
  await fs.rm(fixture, { recursive: true, force: true });
}
