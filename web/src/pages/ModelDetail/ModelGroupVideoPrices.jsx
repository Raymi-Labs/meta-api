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

import React from 'react';
import {
  officialCurrencyRate,
  officialVideoResolution,
} from '../../helpers/modelGroupDiscount';
import { formatOfficialPrice } from '../../helpers/modelOfficialPricing';
import ModelGroupPrice from './ModelGroupPrice';

// An input-video second refers to the selected output resolution. An image is
// charged once per billable input, regardless of the output resolution.
function h3GroupVideoRows(items, official, t) {
  const tiers = official.tiers;
  const resolutions = new Set(items.map((item) => item.resolution));
  for (const tier of tiers) {
    const resolution = officialVideoResolution(tier);
    if (/^\d+(?:P|K)$/.test(resolution)) resolutions.add(resolution);
  }
  const prices = [];
  for (const resolution of resolutions) {
    const matches = tiers.filter(
      (tier) => officialVideoResolution(tier) === resolution,
    );
    const tier = matches.length === 1 ? matches[0] : undefined;
    const outputs = items.filter((item) => item.resolution === resolution);
    for (const item of outputs.length ? outputs : [null]) {
      prices.push({
        key: item?.key ?? resolution + '-output',
        item,
        label: t('输出视频'),
        detail: [resolution, item?.duration].filter(Boolean).join(' · '),
        reference: tier?.output ?? tier?.price,
        unit: t('秒'),
      });
    }
    prices.push({
      key: resolution + '-input',
      label: t('输入视频'),
      detail: resolution,
      reference: tier?.input,
      unit: t('秒'),
    });
  }
  const images = tiers.filter(
    (tier) =>
      tier.unit === 'image' &&
      tier.input != null &&
      /^(?:超出免费额度的输入图片|输入图片|图片输入|(?:input image|image input)(?: beyond first \d+ free images)?)$/i.test(
        (tier.label || '').trim(),
      ),
  );
  const image = images.length === 1 ? images[0] : undefined;
  const terms = [image?.label, official?.notes].filter(Boolean).join(' ');
  const freeImages =
    terms.match(/前\s*(\d+)\s*张(?:输入|参考)?(?:图片)?免费/)?.[1] ??
    terms.match(/first\s+(\d+)\s+(?:free images|image inputs are free)/i)?.[1];
  if (image)
    prices.push({
      label: t('输入图片'),
      detail:
        freeImages != null
          ? t('每次任务前 {{n}} 张免费', { n: freeImages })
          : /超出|beyond/i.test(image.label)
            ? t('超出免费额度后')
            : '',

      reference: image.input,
      unit: t('张'),
      key: 'input-image',
    });
  return prices;
}

export default function ModelGroupVideoPrices({ items, pricing, model, data }) {
  const { t } = data;
  const official = model.official_pricing;
  const prices = h3GroupVideoRows(items, official, t);
  const rate = officialCurrencyRate(
    official.currency,
    data.currency,
    data.officialExchangeRate?.quote,
  );
  const currency = rate == null ? official.currency : data.currency;
  if (!prices.length) return null;
  return (
    <table className='model-h3-group-prices'>
      <thead>
        <tr>
          <th scope='col'>{t('计费项目')}</th>
          <th scope='col'>{t('官方参考价')}</th>
          <th scope='col'>{t('本站价格')}</th>
        </tr>
      </thead>
      <tbody>
        {prices.map(({ key, label, detail, reference, unit, item }) => (
          <tr key={key}>
            <th scope='row'>
              {label}
              {detail && <small>{detail}</small>}
            </th>
            <td>
              {reference == null ? (
                '—'
              ) : (
                <>
                  {formatOfficialPrice(reference * (rate ?? 1), currency, 6)}{' '}
                  <small>/ {unit}</small>
                </>
              )}
            </td>
            <td>
              {item ? (
                <ModelGroupPrice
                  item={item}
                  pricing={pricing}
                  model={model}
                  data={data}
                  hideLabel
                  showReference={false}
                />
              ) : (
                <small>{t('本站暂无此项报价')}</small>
              )}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
