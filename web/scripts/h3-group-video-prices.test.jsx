/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

import assert from 'node:assert/strict';
import { test } from 'bun:test';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import ModelGroupVideoPrices from '../src/pages/ModelDetail/ModelGroupVideoPrices';

const translate = (key, vars = {}) =>
  key.replace(/{{(\w+)}}/g, (_, name) => vars[name]);
const currentDate = new Date().toISOString().slice(0, 10);
const tiers = [
  { unit: 'second', label: '768P · video', input: 0.97, output: 0.5 },
  { unit: 'second', label: '480P 视频', input: 0.37, output: 0.33 },
  { unit: 'image', label: '超出免费额度的输入图片', input: 0.5 },
];
function render({
  currency = 'CNY',
  inputPrices,
  refs = tiers,
  quote,
  items = [
    {
      key: 'video-resolution-0',
      resolution: '768P',
      duration: '5–15 秒',
      value: '¥0.4000',
      suffix: ' / 秒',
    },
  ],
} = {}) {
  const model = {
    model_name: 'MiniMax-H3-Max',
    h3_input_prices: inputPrices,
    official_pricing: {
      currency: 'CNY',
      tiers: refs,
      notes: '每次任务前 2 张输入图片免费。',
    },
  };
  const data = {
    currency,
    tokenUnit: 'K',
    siteDisplayType: 'USD',
    t: translate,
    displayPrice: { toAmount: (v) => v },
    officialExchangeRate: { quote },
  };
  const html = renderToStaticMarkup(
    <ModelGroupVideoPrices
      model={model}
      items={items}
      data={data}
      pricing={{
        effectiveBillingRatio: 0.8,
        unitPricesUSD: { 'video-resolution-0': 0.4 },
      }}
    />,
  );
  return (html.match(/<tr>.*?<\/tr>/g) || []).map((row) =>
    row.replace(/<[^>]+>/g, ''),
  );
}

test('the group card separates video directions, unavailable resolutions and excess image inputs', () => {
  const rows = render();
  assert.equal(rows.length, 6);
  assert.match(rows[1], /输出视频768P.*¥0.5.*¥0.4.*较官方低 20%/);
  assert.match(rows[2], /输入视频768P¥0.97 \/ 秒本站暂无此项报价/);
  assert.match(rows[3], /输出视频480P¥0.33 \/ 秒本站暂无此项报价/);
  assert.match(rows[4], /输入视频480P¥0.37 \/ 秒本站暂无此项报价/);
  assert.match(
    rows[5],
    /输入图片每次任务前 2 张免费¥0.5 \/ 张本站暂无此项报价/,
  );
});
test('currency changes use reference FX or retain the original currency when a quote is missing', () => {
  const refs = [{ unit: 'second', label: '768P 视频', input: 0, output: 0.5 }];
  assert.match(
    render({
      refs,
      currency: 'USD',
      quote: { usd_cny: 5, date: currentDate },
    })[1],
    /\$0.1 \/ 秒/,
  );
  assert.match(render({ refs, currency: 'USD' })[1], /¥0.5 \/ 秒/);
  assert.match(
    render({
      refs,
      currency: 'USD',
      quote: { usd_cny: 5, date: currentDate },
    })[2],
    /\$0 \/ 秒本站暂无此项报价/,
  );
});
test('ambiguous or qualified references do not turn into unconditional prices or discounts', () => {
  const refs = [
    tiers[0],
    { ...tiers[0], input: 99 },
    { unit: 'second', label: '768P input video in US', input: 55 },
    { ...tiers[2], label: 'Input image for 2K only', input: 22 },
  ];
  const rows = render({ refs });
  assert.equal(rows.length, 3);
  assert.match(rows[1], /—¥0.4000/);
  assert.ok(
    rows.every(
      (row) =>
        !row.includes('55') && !row.includes('22') && !row.includes('较官方低'),
    ),
  );
});

test('configured input quotes use their own rates, free allowance and one group multiplier', () => {
  const rows = render({
    inputPrices: {
      video_usd_per_second: { '768P': 0.97, '480P': 0 },
      image_usd_per_image: 0.5,
      free_images_per_task: 2,
    },
  });
  assert.match(rows[2], /¥0.97 \/ 秒¥0.776 \/ 秒较官方低 20%/);
  assert.match(rows[4], /¥0.37 \/ 秒¥0 \/ 秒较官方低 100%/);
  assert.match(rows[5], /¥0.5 \/ 张¥0.4 \/ 张较官方低 20%每次任务前 2 张免费/);
});
