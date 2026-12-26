import assert from 'node:assert/strict';
import test from 'node:test';
import {
  withBrowserFixture,
  clickText,
  checkWidths,
} from './console-browser-fixture.mjs';

const entry = `
import React from 'react';
import {Card} from '@douyinfe/semi-ui';
import {createRoot} from 'react-dom/client';
import {initReactI18next} from 'react-i18next';
import i18n from 'i18next';
import zhCN from '/src/i18n/locales/zh-CN.json';
import en from '/src/i18n/locales/en.json';
import {API} from '/src/helpers/apiCore';
import Settings from '/src/pages/Setting/Payment/SettingsPaymentGateway.jsx';
import {EPAY_CRYPTO_METHODS} from '/src/helpers/epayMethods';
import '@douyinfe/semi-ui/dist/css/semi.min.css';
import '/src/index.css';
await i18n.use(initReactI18next).init({lng:'zh-CN',resources:{'zh-CN':zhCN,en}});
window.translate=lang=>i18n.changeLanguage(lang);
window.methods=EPAY_CRYPTO_METHODS;
const state=window.fixture={configured:true,networks:EPAY_CRYPTO_METHODS.map(m=>({
 type:m.type,available:m.type!=='usdt.bep20',ready:m.type==='usdt.erc20',default_id:0
})),wallets:[],saved:0,limit:12};
const requests=window.requests=[];
const writes=window.writes=[];
let verified=false;
const ok=data=>({data:{success:true,data}});
API.get=async url=>{
 if(url==='/api/option/epay-wallet'){
   if(window.offline)throw Error('offline');
   return ok(structuredClone(state));
 }
 if(url==='/api/user/2fa/status')return ok({enabled:true});
 if(url==='/api/user/passkey')return ok({enabled:false});
 throw Error('unexpected read');
};
API.put=async (url,payload)=>{
 if(url!=='/api/option/')throw Error('unexpected save');
 writes.push(payload);return ok({});
};
API.post=async (url,payload)=>{
 if(url==='/api/verify'){
   verified=true;return ok({});
 }
 if(url!=='/api/option/epay-wallet')throw Error('unexpected endpoint');
 if(!verified)throw {response:{status:403,data:{code:'VERIFICATION_REQUIRED'}}};
 requests.push(payload);
 if(window.dropResponse)throw Error('timeout');
 if(payload.action==='add'){
  state.wallets.push({...payload,id:71,revision:1,enabled:false,tested:false,test:'none'});
  state.saved++;
 }else if(payload.action==='test'){
  state.wallets[0].test='waiting';
  return ok({id:71,checkout:'https://shop.invalid/pay/submit/2026122600000012345/'});
 }else if(payload.action==='activate'){
  state.wallets[0].enabled=true;state.networks[0].ready=true;state.networks[0].default_id=71;
 }
 return ok({id:71});
};
const options={PayAddress:'https://shop.invalid',ServerAddress:'https://console.invalid',EpayId:'123',
 PayMethods:JSON.stringify([{type:'alipay',name:'Local'},{type:'usdt.erc20',min_money:'8',min_crypto_amount:'3'}])};
createRoot(document.querySelector('#root')).render(<Card><Settings options={options}/></Card>);
`;

test('hosted wallets require verification and separate network publication', async () =>
  withBrowserFixture(entry, async (page) => {
    page.setDefaultTimeout(9000);
    const panel = 'section[aria-label="收款钱包"]';
    await page.waitForSelector(panel);
    const button = (text) => clickText(page, panel + ' button', text);
    const waitText = (text) =>
      page.waitForFunction(
        (text) => document.body.innerText.includes(text),
        {},
        text,
      );
    const trc = '[aria-label*="USDT / TRC20"]';
    const blocked = () =>
      page.$eval(
        trc,
        (el) =>
          el.disabled ||
          el.classList.contains('semi-switch-disabled') ||
          el.getAttribute('aria-disabled') === 'true',
      );
    assert.equal(
      await page.$$eval(panel + ' select option', (els) => els.length),
      12,
    );
    assert.equal(await blocked(), true);
    await page.select(panel + ' select', 'usdt.bep20');
    assert.equal(
      await page.$$eval(
        panel + ' button',
        (els) => els.find((el) => el.innerText === '新增钱包')?.disabled,
      ),
      true,
    );
    await page.select(panel + ' select', 'usdt.trc20');
    await button('新增钱包');
    await page.type(panel + ' input[aria-label="名称"]', 'Test');
    await page.type(
      panel + ' input[aria-label="收款地址"]',
      'T' + 'A'.repeat(33),
    );
    await button('保存');
    await page.waitForSelector('.semi-modal input', { visible: true });
    assert.equal(await page.evaluate(() => window.requests.length), 0);
    await page.type('.semi-modal input', '123456');
    await page.keyboard.press('Enter');
    await waitText('待验收');
    await page.waitForSelector('.semi-modal-mask', { hidden: true });
    await page.waitForSelector('.semi-modal-wrap', { hidden: true });
    assert.equal(await page.evaluate(() => window.requests.length), 1);
    assert.equal(await blocked(), true);
    await button('创建测试单');
    await page.waitForSelector(panel + ' a');
    assert.equal(
      await page.$eval(panel + ' a', (a) => a.href),
      'https://shop.invalid/pay/submit/2026122600000012345/',
    );
    assert.equal(
      await page.evaluate(() =>
        document.body.innerText.includes('启用并设为默认'),
      ),
      false,
    );
    assert.equal(await page.evaluate(() => window.writes.length), 0);
    await page.setViewport({ width: 320, height: 800 });
    await page.waitForFunction(
      (selector) => {
        const el = document.querySelector(selector);
        return el.scrollWidth <= el.clientWidth;
      },
      {},
      panel,
    );
    await checkWidths(page, process.env.WALLET_SCREENSHOT_PREFIX);
    await page.evaluate(() =>
      Object.assign(window.fixture.wallets[0], { test: 'paid', tested: true }),
    );
    await button('刷新');
    await waitText('启用并设为默认');
    assert.equal(await page.$(panel + ' a'), null);
    assert.equal(await blocked(), true);
    await button('启用并设为默认');
    await clickText(page, '.semi-modal button', '确认启用');
    await waitText('默认钱包可用');
    assert.equal(await blocked(), false);
    assert.equal(await page.evaluate(() => window.writes.length), 0);
    assert.deepEqual(
      await page.evaluate(() => window.requests.map((x) => x.action)),
      ['add', 'test', 'activate'],
    );
    assert.deepEqual(await page.evaluate(() => window.requests[2]), {
      action: 'activate',
      id: 71,
      revision: 1,
      network: 'usdt.trc20',
      default_id: 0,
    });
    await page.waitForSelector('.semi-modal-wrap', { hidden: true });
    await page.click(trc);
    await page.waitForFunction(
      (s) => {
        const el = document.querySelector(s);
        return (
          el.checked ||
          el.getAttribute('aria-checked') === 'true' ||
          el.classList.contains('semi-switch-checked')
        );
      },
      {},
      trc,
    );
    await clickText(page, 'button', '更新支付设置');
    await page.waitForFunction(() =>
      window.writes.some((w) => w.key === 'PayMethods'),
    );
    const saved = await page.evaluate(() =>
      JSON.parse(window.writes.find((w) => w.key === 'PayMethods').value),
    );
    assert.deepEqual(saved.slice(0, 2), [
      { type: 'alipay', name: 'Local' },
      { type: 'usdt.erc20', min_money: '8', min_crypto_amount: '3' },
    ]);
    assert.equal(saved[2].type, 'usdt.trc20');
    assert.equal(saved[2].min_money, '8');
    assert.equal(saved[2].min_crypto_amount, '3');
    await page.evaluate(() => window.translate('en'));
    await waitText('Receiving wallet');
    await page.evaluate(() => window.translate('zh-CN'));
    await page.evaluate(() => (window.dropResponse = true));
    await button('创建测试单');
    await page.waitForFunction(() => window.requests.length === 4);
    await page.evaluate(() => (window.offline = true));
    await button('刷新');
    await page.waitForSelector(panel, { hidden: true });
    assert.equal(await page.evaluate(() => window.requests.length), 4);
    assert.equal(await blocked(), false); // a disabled service may never lock users into a network
    await page.evaluate(() => {
      window.offline = false;
      window.fixture.configured = false;
    });
    await clickText(page, 'button', '刷新');
    await waitText('未配置');
  }));
