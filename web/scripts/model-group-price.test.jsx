import assert from 'node:assert/strict';
import { test } from 'bun:test';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import ModelGroupPrice from '../src/pages/ModelDetail/ModelGroupPrice';

const renderPrice = (
  amount,
  { key = 'completion', currency = 'CNY', tokenUnit = 'M', officialTier } = {},
) =>
  renderToStaticMarkup(
    <ModelGroupPrice
      item={{
        key,
        label: '补全价格',
        value: '原价格',
        suffix: `/ 1${tokenUnit} Tokens`,
      }}
      pricing={{ unitPricesUSD: { [key]: amount } }}
      model={{ quota_type: 0, official_pricing: { currency } }}
      officialTier={
        officialTier === undefined
          ? {
              unit: 'million_tokens',
              input: 66.53,
              output: 66.53,
              cache_read: 66.53,
              cache_write: 66.53,
            }
          : officialTier
      }
      data={{
        t: (text, values) => text.replace('{{percent}}', values?.percent ?? ''),
        currency,
        tokenUnit,
        siteDisplayType: 'USD',
        displayPrice: { toAmount: (value) => value },
      }}
    />,
  );

test('group prices suppress the reported floating point tails in actual markup', () => {
  for (const [amount, expected, badge] of [
    [54.39999999999976, '54.4', '较官方低 18.2%'],
    [20.39999999999991, '20.4', '较官方低 69.3%'],
    [373.9999999999984, '374', '较官方高 462.2%'],
  ]) {
    const html = renderPrice(amount);
    assert.ok(html.includes(`<strong>¥${expected}</strong>`), html);
    assert.ok(html.includes('¥66.53'), html);
    assert.ok(html.includes(badge), html);
  }
});

test('input, output and cache prices share formatting in both currencies and units', () => {
  for (const key of [
    'input',
    'completion',
    'cache',
    'create-cache',
    'tiered-p',
    'tiered-c',
    'tiered-cr',
    'tiered-cc',
  ]) {
    for (const [currency, symbol] of [
      ['USD', '$'],
      ['CNY', '¥'],
    ]) {
      for (const [tokenUnit, divisor] of [
        ['M', 1],
        ['K', 1000],
      ]) {
        const html = renderPrice(54.39999999999976 / divisor, {
          key,
          currency,
          tokenUnit,
        });
        assert.ok(
          html.includes(`<strong>${symbol}${54.4 / divisor}</strong>`),
          html,
        );
      }
    }
  }
});

test('tiny nonzero prices and zero survive display normalization', () => {
  for (const [amount, expected] of [
    [0, '0'],
    [1e-9, '0.000000001'],
    [0.00000123456789, '0.00000123456789'],
  ]) {
    const html = renderPrice(amount);
    assert.ok(html.includes(`<strong>¥${expected}</strong>`), html);
    assert.ok(
      html.includes(amount === 0 ? '较官方低 100%' : '较官方低 99.9%'),
      html,
    );
  }
});

test('unavailable comparison keeps the existing price item', () => {
  const html = renderPrice(54.4, { officialTier: null });
  assert.ok(html.includes('<strong>原价格</strong>'), html);
  assert.ok(!html.includes('model-group-discount'), html);
});

test('a missing official field keeps price and exposes an accessible explanation control', () => {
  const html = renderPrice(54.4, {
    officialTier: { unit: 'million_tokens', input: 10 },
  });
  assert.ok(html.includes('<strong>原价格</strong>'), html);
  assert.ok(html.includes('aria-label="官方参考价: 补全价格"'), html);
  assert.ok(!html.includes('官方未提供该项单价'), html);
  assert.ok(!html.includes('model-group-discount'), html);
});

test('video resolution price keeps recharge amount, seconds and duration apart from official token prices', () => {
  const html = renderToStaticMarkup(
    <ModelGroupPrice
      item={{
        key: 'video-resolution-0',
        label: '768P',
        resolution: '768P',
        value: '¥0.4000',
        suffix: ' / 秒',
        duration: '4–15 秒',
      }}
      pricing={{ unitPricesUSD: { 'video-resolution-0': 2 } }}
      model={{
        billing_mode: 'tiered_expr',
        official_pricing: { currency: 'USD' },
      }}
      officialTier={{ unit: 'million_tokens', input: 50, output: 100 }}
      data={{
        t: (text) => text,
        currency: 'CNY',
        displayPrice: { toAmount: (n) => n * 0.2 },
        tokenUnit: 'M',
      }}
    />,
  );
  assert.ok(html.includes('768P'));
  assert.ok(html.includes('¥0.4000'));
  assert.ok(html.includes(' / 秒'));
  assert.ok(html.includes('4–15 秒'));
  assert.ok(!html.includes('较官方'));
  assert.ok(!html.includes('<del'));
});

test('zero price retains currency and numeric format alongside an official reference', () => {
  const html = renderToStaticMarkup(
    <ModelGroupPrice
      item={{
        key: 'input',
        label: '输入',
        value: '$0.0000',
        suffix: '/M',
      }}
      pricing={{ unitPricesUSD: { input: 0 } }}
      model={{ quota_type: 0, official_pricing: { currency: 'USD' } }}
      officialTier={{ unit: 'million_tokens', input: 2 }}
      data={{
        t: (s) => s,
        currency: 'USD',
        tokenUnit: 'M',
        siteDisplayType: 'USD',
        displayPrice: { toAmount: (v) => v },
      }}
    />,
  );
  assert.ok(html.includes('<strong>$0</strong>'));
  assert.ok(!html.includes('免费'));
});

test('video output compares the same resolution per second in the selected group', () => {
  const tiers = [
    { label: '2K 视频', unit: 'second', input: 0.97, output: 0.8 },
    { label: '768P 视频', unit: 'second', input: 0.97, output: 0.5 },
    { label: '768P 视频', unit: 'image', price: 3 },
    { label: '768P 输入视频', unit: 'second', input: 5 },
  ];
  const render = (resolution, amount, official = tiers) =>
    renderToStaticMarkup(
      <ModelGroupPrice
        item={{
          key: 'video-resolution-0',
          resolution,
          label: resolution,
          value: '本站价',
          suffix: ' / 秒',
        }}
        pricing={{ unitPricesUSD: { 'video-resolution-0': amount } }}
        model={{
          billing_mode: 'tiered_expr',
          official_pricing: { currency: 'CNY', tiers: official },
        }}
        data={{
          t: (text, values) =>
            text.replace('{{percent}}', values?.percent ?? ''),
          currency: 'CNY',
          displayPrice: { toAmount: (value) => value * 0.2 },
          tokenUnit: 'K',
        }}
      />,
    );
  const lower = render('768P', 2);
  assert.ok(lower.includes('<del aria-label="官方参考价">¥0.50</del>'));
  assert.ok(lower.includes('<strong>¥0.4</strong>'));
  assert.ok(lower.includes('较官方低 20%'));
  assert.ok(render('2K', 4).includes('与官方持平'));
  assert.ok(
    render('2K', 2, [{ unit: 'second', label: '2K', price: 0.8 }]).includes(
      '较官方低 50%',
    ),
  );
  for (const unavailable of [
    render('480P', 1),
    render('768P', 1, [...tiers, tiers[1]]),
    render('768P', 1, [{ label: '768P 视频', unit: 'second', input: 0.9 }]),
    render('768P', 1, [{ label: '768P 6s', unit: 'request', price: 6 }]),
  ]) {
    assert.ok(unavailable.includes('本站价'));
    assert.ok(!unavailable.includes('model-group-discount'));
    assert.ok(unavailable.includes('aria-label="官方参考价:'));
  }
});

test('image token components compare by direction, unit and flat pricing condition', () => {
  const tiers = [
    { unit: 'million_tokens', label: '文本输入', input: 15 },
    {
      unit: 'million_image_tokens',
      label: '图片输入与输出',
      input: 10,
      output: 25,
    },
    { unit: 'image', label: '图片输入与输出', input: 3, output: 7 },
  ];
  const render = (
    key,
    usd,
    tokenUnit = 'M',
    refs = tiers,
    flatTokenTier = true,
  ) =>
    renderToStaticMarkup(
      <ModelGroupPrice
        item={{ key, label: key, value: '本站价', suffix: tokenUnit }}
        pricing={{ flatTokenTier, unitPricesUSD: { [key]: usd } }}
        model={{
          billing_mode: 'tiered_expr',
          official_pricing: { currency: 'CNY', tiers: refs },
        }}
        officialTier={tiers[0]}
        data={{
          currency: 'CNY',
          tokenUnit,
          displayPrice: { toAmount: (v) => v * 0.2 },
          t: (s, values) => s.replace('{{percent}}', values?.percent ?? ''),
        }}
      />,
    );
  for (const [unit, divisor] of [
    ['M', 1],
    ['K', 1000],
  ]) {
    for (const [key, source] of [
      ['tiered-p', 15],
      ['tiered-img', 10],
      ['tiered-img_o', 25],
    ]) {
      const html = render(key, (source * 4) / divisor, unit);
      assert.ok(html.includes('较官方低 20%'), html);
      assert.ok(
        html.includes('<strong>¥' + (source * 0.8) / divisor + '</strong>'),
        html,
      );
    }
  }
  for (const html of [
    render('tiered-img_o', 100, 'M', [...tiers, tiers[1]]),
    render('tiered-img', 40, 'M', tiers, false),
    render('tiered-img', 40, 'M', [tiers[0], tiers[2]]),
  ]) {
    assert.ok(
      html.includes('本站价') && !html.includes('model-group-discount'),
      html,
    );
  }
});
