import test from 'node:test';
import assert from 'node:assert/strict';
import {
  withTokenFixture,
  choice,
  saveToken,
  openToken,
} from './token-browser-fixture.mjs';
import { checkWidths, clickText } from './console-browser-fixture.mjs';

test('token routing and model tests', () =>
  withTokenFixture(async (page) => {
    const closeDropdown = () =>
      page.locator('.semi-modal-title, .semi-sidesheet-title').click();
    async function selectOption(selector, name, allowed) {
      await page.click(selector);
      const option = await page.waitForFunction(
        (name) =>
          [...document.querySelectorAll('.semi-select-option')].find(
            (el) =>
              el.getClientRects().length &&
              el.textContent.trim().startsWith(name),
          ),
        {},
        name,
      );
      if (allowed)
        assert.deepEqual(
          await option.evaluate((el) =>
            [...el.parentElement.querySelectorAll('.semi-select-option')]
              .map((item) => item.textContent.trim().split(' ')[0])
              .sort(),
          ),
          allowed,
        );
      await option.evaluate((el) => el.click());
      await page.waitForFunction(
        (selector, name) =>
          document.querySelector(selector)?.textContent.includes(name),
        {},
        selector,
        name,
      );
      await closeDropdown();
    }
    await page.waitForSelector(choice('default'));
    await page.click(choice('default'));
    await page.type('#name', 'single');
    const single = await saveToken(page);
    assert.equal(single.group, 'default');
    assert.equal(single.routing_config, '');
    await page.waitForSelector('#name', { hidden: true });
    const testGroup = async (group, model, count) => {
      await page.evaluate(() => window.qa.test());
      await page.waitForSelector('[aria-labelledby="token-test-group-label"]');
      await selectOption('[aria-labelledby="token-test-group-label"]', group);
      await page.waitForFunction(
        (model) =>
          document.querySelector('.semi-modal-body')?.innerText.includes(model),
        {},
        model,
      );
      await clickText(page, 'button', '开始测试');
      await page.waitForFunction(
        (n) => window.qa.tests.length === n,
        {},
        count,
      );
      assert.deepEqual(await page.evaluate(() => window.qa.tests.at(-1)), {
        model,
        group,
      });
    };
    await testGroup('default', 'model-a', 1);
    await openToken(page);
    await page.click(choice('default'));
    await page.click(choice('vip'));
    await page.click('[aria-label="下移 default"]');
    await page.click('[aria-label="上移 default"]');
    await page.click('[aria-label="上移 vip"]');
    await page.$eval('.token-editor__auto-choice input', (el) => el.click());
    await page.click('details.token-editor__section:last-of-type summary');
    await selectOption('#model_limits', 'model-a');
    await selectOption('#model_limits', 'model-b');
    await selectOption('[aria-labelledby$="-model-b"]', 'vip', ['vip']);
    await page.type('#name', 'routed');
    await checkWidths(page);
    const multi = await saveToken(page);
    assert.equal(multi.group, 'vip');
    const config = JSON.parse(multi.routing_config);
    assert.deepEqual(config.groups, ['vip', 'default']);
    assert.deepEqual(config.model_groups, { 'model-b': ['vip'] });
    assert.equal(!!config.auto_fallback, false);
    await page.waitForSelector('#name', { hidden: true });
    await testGroup('vip', 'model-a', 2);
    await openToken(page, 99);
    await page.waitForSelector('[aria-labelledby$="-model-b"] .semi-tag');
    await page.$eval('#name', (el) => el.select());
    await page.type('#name', 'retry-name');
    await page.$eval('.token-editor__auto-choice input', (el) => el.click());
    await page.evaluate(() => {
      window.qa.fail = true;
    });
    await saveToken(page);
    await page.waitForFunction(
      () => document.querySelector('.token-editor__submit')?.disabled === false,
    );
    assert.equal(await page.$eval('#name', (e) => e.value), 'retry-name');
    const retry = await saveToken(page);
    assert.equal(retry.name, 'retry-name');
    assert.equal(JSON.parse(retry.routing_config).auto_fallback, true);
    await page.waitForSelector('#name', { hidden: true });
    await openToken(page, 99);
    await page.evaluate(() => {
      window.qa.holdSave = true;
    });
    await saveToken(page);
    await page.evaluate(() => window.qa.open(100));
    await page.waitForFunction(
      () => document.querySelector('#name')?.value === 'second',
    );
    await page.$eval('#name', (el) => el.select());
    await page.type('#name', 'other draft');
    await page.evaluate(() => window.qa.releaseSave());
    assert.equal((await saveToken(page)).name, 'other draft');
    await page.waitForSelector('#name', { hidden: true });
    await page.evaluate(() =>
      Object.assign(window.qa.token, {
        group: 'auto',
        routing_config: '',
        model_limits: '',
        channel_limits: '',
      }),
    );
    await openToken(page, 99);
    assert.equal(await page.$eval(choice('auto'), (e) => e.checked), true);
    assert.equal((await saveToken(page)).group, 'auto');
    console.log(
      'Ordered routing, model groups, retry, session isolation and test targets passed',
    );
  }));
