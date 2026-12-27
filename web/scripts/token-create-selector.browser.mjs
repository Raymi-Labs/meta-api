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

async function waitForDialog(page, root) {
  await page.waitForSelector(root + ' .token-group-multi', { visible: true });
  await page.$eval(root, async (dialog) => {
    // SideSheet slides in. Wait for its transition, ignoring looping spinners.
    await new Promise((resolve) =>
      requestAnimationFrame(() => requestAnimationFrame(resolve)),
    );
    await Promise.allSettled(
      dialog
        .getAnimations({ subtree: true })
        .filter((a) => a.effect.getTiming().iterations !== Infinity)
        .map((a) => a.finished),
    );
  });
}

async function checkPicker(page, width, height, edit, columns) {
  await page.setViewport({ width, height });
  await openToken(page, edit ? 99 : undefined);
  const root = edit ? '.token-edit-dialog' : '.token-create-dialog';
  await waitForDialog(page, root);
  const state = await page.$eval(root, (dialog) => {
    const find = (sel) => dialog.querySelector(sel);
    const rect = (sel) => find(sel).getBoundingClientRect().toJSON();
    const list = find('.token-group-multi__model-list');
    const controls = [
      '.semi-modal, .semi-sidesheet-inner',
      '.semi-modal-header, .semi-sidesheet-header',
      '.semi-modal-close, .semi-sidesheet-close',
      '.semi-modal-footer, .semi-sidesheet-footer',
      '.token-editor__submit',
    ];
    const containers = [
      '.semi-modal-body, .semi-sidesheet-body',
      '.token-group-multi',
      '.token-group-multi__shortcuts',
      '.token-group-picker__list',
    ];
    return {
      offscreen: controls.filter((selector) => {
        const b = rect(selector);
        return (
          !b.width ||
          !b.height ||
          b.left < -1 ||
          b.top < -1 ||
          b.right > innerWidth + 1 ||
          b.bottom > innerHeight + 1
        );
      }),
      overflow: containers.filter((selector) => {
        const el = find(selector);
        return el.scrollWidth > el.clientWidth + 1;
      }),
      pageOverflow: document.documentElement.scrollWidth > innerWidth,
      direction: getComputedStyle(list).flexDirection,
      models: rect('.token-group-multi__models'),
      groups: rect('.token-group-multi__groups'),
      order: rect('.token-group-multi__order'),
    };
  });
  const context = `${root} at ${width}×${height}`;
  assert.deepEqual(state.offscreen, [], context);
  assert.deepEqual(state.overflow, [], context);
  assert.equal(state.pageOverflow, false, context);
  assert.equal(state.direction, columns === 1 ? 'row' : 'column', context);
  const { models, groups, order } = state;
  assert.ok(groups.width >= 220, context);
  assert.ok(
    columns === 1
      ? models.bottom <= groups.top + 1
      : models.right <= groups.left + 1 &&
          Math.abs(models.top - groups.top) < 1,
    context,
  );
  assert.ok(
    columns === 3
      ? groups.right <= order.left + 1
      : Math.max(groups.bottom, models.bottom) <= order.top + 1,
    context,
  );
}

test('token picker keeps the vendor list and grid in sync across breakpoints', () =>
  withTokenFixture(async (page) => {
    await page.waitForSelector(choice('default'));
    await page.evaluate(() => window.qa.language('de'));
    for (const edit of [false, true]) {
      await checkPicker(page, 320, 568, edit, 1);
      await checkPicker(page, 360, 800, edit, 1);
      await checkPicker(page, 568, 320, edit, 1);
      await checkPicker(page, 599, 375, edit, 1);
      await checkPicker(page, 600, 375, edit, 2);
      await checkPicker(page, 667, 375, edit, 2);
      await checkPicker(page, 820, 900, edit, 2);
      await checkPicker(page, 1440, 960, edit, edit ? 2 : 3);
    }
    // Exercise actual container constraints independently of viewport width.
    const narrow = await page.addStyleTag({
      content: '.token-group-multi-wrap { max-width: 500px }',
    });
    await checkPicker(page, 1440, 960, false, 1);
    await narrow.evaluate((el) => el.remove());
    // Prevent even nested @container rules from matching, as in older WebViews.
    await page.addStyleTag({
      content: '.token-group-multi-wrap { container-type: normal !important }',
    });
    for (const edit of [false, true]) {
      await checkPicker(page, 360, 800, edit, 1);
      await checkPicker(page, 568, 320, edit, 1);
      await checkPicker(page, 667, 375, edit, 2);
      await checkPicker(page, 1440, 960, edit, edit ? 2 : 3);
    }
  }));

test('touch search, retry, ordering and expiry survive rotation and save', () =>
  withTokenFixture(async (page) => {
    const rotate = (width, height) =>
      page.setViewport({ width, height, isMobile: true, hasTouch: true });
    await rotate(320, 568);
    await page.waitForSelector('.token-group-multi__vendor-button');
    await page.evaluate(() => {
      window.qa.failCatalog = true;
      window.qa.switch(902);
    });
    const expectVisibleResult = async (selector) => {
      const el = await page.waitForSelector(
        '.token-group-multi__model-list ' + selector,
        { visible: true },
      );
      assert.ok(
        await el.evaluate((target) => {
          const list = target
            .closest('.token-group-multi__model-list')
            .getBoundingClientRect();
          const b = target.getBoundingClientRect();
          return (
            b.left >= list.left &&
            b.right <= list.right + 1 &&
            target.contains(
              document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2),
            )
          );
        }),
        selector,
      );
      return el;
    };
    await (await expectVisibleResult('[role="alert"] button')).tap();
    await page.waitForSelector('.token-group-multi__vendor-button');
    await page.type('#name', 'mobile');
    const expand = '.token-group-picker__expand';
    await page.tap(expand);
    await page.waitForSelector(expand + '[aria-expanded="true"]');
    assert.ok(
      await page.$eval(
        '.token-group-picker__description:not(.is-clamped)',
        (el) => el.scrollHeight <= el.clientHeight + 1,
      ),
    );
    await page.tap(expand);
    assert.equal(await page.$eval(choice('free'), (el) => el.checked), false);
    const search = page.locator('[aria-label="搜索厂商或模型"]');
    await search.fill('missing');
    await expectVisibleResult('p');
    await search.fill('long-model-id');
    await (
      await expectVisibleResult('.token-group-multi__vendor-button')
    ).tap();
    await page.waitForSelector(choice('unknown'));
    assert.ok(
      await page.$eval(
        '.token-group-multi',
        (e) => e.scrollWidth === e.clientWidth,
      ),
    );
    await search.fill('model-a');
    await (
      await expectVisibleResult('.token-group-multi__vendor-button')
    ).tap();
    await page.tap(choice('default'));
    await page.tap(choice('vip'));
    await page.tap('[aria-label="上移 vip"]');
    await page.tap('.token-editor__section:first-of-type summary');
    const date = '[x-field-id="expired_time"] input';
    await rotate(568, 320);
    await page.tap(date);
    const popup = await page.waitForSelector(
      '.semi-popover-wrapper-show .token-editor__expiry-popup',
      { visible: true },
    );
    assert.ok(
      await popup.evaluate(async (el) => {
        const wrapper = el.closest('.semi-popover-wrapper');
        await Promise.allSettled(
          wrapper.getAnimations().map((a) => a.finished),
        );
        el.scrollTop = el.scrollHeight;
        const rect = el.getBoundingClientRect();
        const time = el.querySelector('.semi-datepicker-switch-time');
        return (
          rect.top >= 0 &&
          rect.bottom <= innerHeight &&
          time.getBoundingClientRect().bottom <= rect.bottom + 1 &&
          el.innerText.includes(String(new Date().getFullYear()))
        );
      }),
    );
    // Dismiss the calendar outside its bounds without hitting a date.
    const box = await popup.boundingBox();
    await page.touchscreen.tap(box.x + box.width + 40, box.y + 20);
    await page.waitForSelector('.token-editor__expiry-popup', {
      hidden: true,
      timeout: 3000,
    });
    await rotate(320, 568);
    const shortcut = async (text) => {
      const button = await page.waitForFunction(
        (label) =>
          [...document.querySelectorAll('.token-editor__section button')].find(
            (b) => b.textContent === label,
          ),
        {},
        text,
      );
      await button.asElement().tap();
    };
    await shortcut('一天');
    await page.waitForFunction(
      (date) => !!document.querySelector(date).value,
      {},
      date,
    );
    await shortcut('永不过期');
    await page.waitForFunction(
      (date) => !document.querySelector(date).value,
      {},
      date,
    );
    await page.tap('.token-editor__submit:not(:disabled)');
    await page.waitForFunction(() => window.qa.writes.length);
    const [saved] = await page.evaluate(() => window.qa.writes);
    assert.equal(saved.name, 'mobile');
    assert.equal(saved.expired_time, -1);
    assert.equal(saved.group, 'vip');
    assert.deepEqual(JSON.parse(saved.routing_config).groups, [
      'vip',
      'default',
    ]);
    await page.waitForSelector('#name', { hidden: true });
    await openToken(page, 99);
    await waitForDialog(page, '.token-edit-dialog');
    await page.tap('.token-editor__section:first-of-type summary');
    await shortcut('一天');
    await page.waitForFunction(
      (date) => Date.parse(document.querySelector(date).value) > Date.now(),
      { timeout: 3000 },
      date,
    );
    const nextDay = await page.$eval(date, (el) => Date.parse(el.value) / 1000);
    assert.equal((await saveToken(page)).expired_time, nextDay);
  }));
