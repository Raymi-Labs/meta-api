import test from 'node:test';
import assert from 'node:assert/strict';
import {
  withTokenFixture,
  choice,
  sections,
  saveToken,
  openToken,
} from './token-browser-fixture.mjs';
import { checkWidths } from './console-browser-fixture.mjs';
test('token creation and group selection', () =>
  withTokenFixture(async (page) => {
    await page.waitForSelector(choice('default'));
    assert.deepEqual(await sections(page), [false, false]);
    assert.ok(await page.$('#model_limits'));
    await page.click(choice('default'));
    await page.waitForSelector('.token-editor__submit:not(:disabled)');
    await page.click('.token-editor__submit');
    await page.waitForFunction(() => document.activeElement.id === 'name');
    assert.deepEqual(await sections(page), [false, false]);
    assert.equal(await page.evaluate(() => window.qa.writes.length), 0);
    const rowText = (name) =>
      page.$eval(
        choice(name),
        (el) => el.closest('.token-group-picker__row').innerText,
      );
    assert.match(await rowText('default'), /与官方价格一致/);
    assert.match(await rowText('vip'), /62%/);
    assert.match(await rowText('free'), /100%/);
    assert.doesNotMatch(await rowText('unknown'), /官方/);
    assert.match(await rowText('free'), /<script>/);
    assert.equal(await page.evaluate(() => window.unsafe), undefined);
    assert.equal(await page.$(choice('failed')), null);
    await page.click('[aria-label="收藏当前分组 vip"]');
    const vendor = await page.waitForFunction(() =>
      [...document.querySelectorAll('.token-group-multi__vendor-button')].find(
        (el) => el.textContent.includes('Beta'),
      ),
    );
    await vendor.asElement().click();
    assert.equal(await page.$(choice('default')), null);
    assert.ok(await page.$('[aria-label="移除 default"]'));
    await page.click('.token-group-multi__models button');
    const search = '[aria-label="搜索分组"]';
    for (const term of ['vip', 'backup']) {
      await page.locator(search).fill(term);
      await page.waitForSelector(choice('vip'));
      assert.equal(await page.$(choice('default')), null);
    }
    await page.locator(search).fill('');
    await checkWidths(page);
    assert.equal(
      await page.$eval('.token-editor__auto-choice input', (el) => el.checked),
      true,
    );
    await page.type('#name', 'first');
    const first = await saveToken(page);
    assert.equal(first.auto_group_fallback, true);
    assert.equal(first.unlimited_quota, true);
    assert.equal(first.expired_time, -1);
    assert.equal(first.model_limits, '');
    assert.equal(first.routing_config, '');
    assert.equal(first.group, 'default');
    await page.waitForSelector('#name', { hidden: true });
    await openToken(page);
    assert.ok(await page.$('[aria-label="取消收藏 vip"]'));
    await page.click(choice('vip'));
    await page.$eval('.token-editor__auto-choice input', (el) => el.click());
    await page.type('#name', 'second');
    assert.equal((await saveToken(page)).auto_group_fallback, false);
    await page.waitForSelector('#name', { hidden: true });
    await page.evaluate(() => {
      window.qa.holdGroups = true;
      window.qa.open();
    });
    await page.waitForFunction(() => !!window.qa.releaseGroups);
    await page.evaluate(() => window.qa.switch(902));
    await page.waitForSelector(choice('user-902'));
    await page.evaluate(() => window.qa.releaseGroups());
    await page.waitForFunction(() =>
      document.querySelector('[aria-label="收藏当前分组 vip"]'),
    );
    assert.equal(await page.$(choice('user-901')), null);
    await page.evaluate(() => window.qa.close());
    await page.waitForSelector('#name', { hidden: true });
    await page.evaluate(() => {
      delete window.qa.releaseGroups;
      window.qa.holdGroups = true;
      window.qa.open();
    });
    await page.waitForFunction(() => !!window.qa.releaseGroups);
    await page.evaluate(() => window.qa.close());
    await page.waitForSelector('#name', { hidden: true });
    await openToken(page);
    await page.evaluate(() => window.qa.releaseGroups());
    await page.evaluate(
      () => new Promise((resolve) => requestAnimationFrame(resolve)),
    );
    assert.equal(await page.$(choice('obsolete-response')), null);
    await page.evaluate(() => window.qa.close());
    await page.waitForSelector('#name', { hidden: true });
    await page.evaluate(() => {
      Object.assign(window.qa.token, {
        group: 'failed',
        name: 'legacy',
        unlimited_quota: false,
        remain_quota: 1000,
        model_limits: '',
        channel_limits: '',
      });
    });
    await openToken(page, 99);
    assert.deepEqual(await sections(page), [true, false]);
    assert.ok(await page.$(choice('failed')));
    await page.evaluate(() => window.qa.close());
    await page.waitForSelector('#name', { hidden: true });
    await page.evaluate(() =>
      Object.assign(window.qa.token, {
        unlimited_quota: true,
        model_limits: 'legacy-model',
        model_limits_enabled: true,
        channel_limits: '77',
        channel_limits_enabled: true,
      }),
    );
    await openToken(page, 99);
    assert.deepEqual(await sections(page), [false, true]);
    const edited = await saveToken(page);
    assert.equal(edited.model_limits, 'legacy-model');
    assert.equal(edited.channel_limits, '77');
    await page.waitForSelector('#name', { hidden: true });
    await page.evaluate(() => {
      window.qa.health = false;
    });
    await openToken(page, 99, true);
    assert.ok(await page.$('input[name="token-group-choice"][type="radio"]'));
    assert.deepEqual(await sections(page), []);
    assert.ok(await page.$(choice('failed')));
    await page.evaluate(() => window.qa.close());
    await page.waitForSelector('#name', { hidden: true });
    await openToken(page);
    assert.ok(
      await page.$(choice('failed')),
      'disabled collection leaves zero-success groups available',
    );
    console.log(
      'Token creation, picker, sessions and edit restrictions passed',
    );
  }));
